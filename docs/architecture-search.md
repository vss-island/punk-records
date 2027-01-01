# Search and ranking engine

A naive vector database search breaks down quickly inside an organization. If your company holds 50,000 general facts and your team holds 50, a single global nearest-neighbor query will happily fill the top 10 slots with company-wide matches—crowding out your team's exact configuration limit before scope weights even get a chance to run.

Punk Records solves this with a **weighted upward cascade** built around per-scope candidate retrieval, a runtime-guarded HNSW/exact switch, dedicated slots for general rules, and asynchronous usage tracking.

![Weighted upward cascade and guarded HNSW search pipeline](diagrams/search-pipeline.excalidraw)

## Per-scope top-K retrieval (`UNION ALL`)

When `SearchFacts` runs in [`internal/service/service.go`](../internal/service/service.go), it resolves the caller's matrix path (`team`, its parent `unit`, `function`, and `company`—or a subset if `team_only` or `scopes` is set), embeds the query with `embedder.TaskQuery`, and builds one SQL query in [`internal/store/postgres/postgres.go`](../internal/store/postgres/postgres.go) (`searchSQL`).

Instead of ranking all scopes together, each active scope gets its own branch joined via `UNION ALL`:

- Every branch asks for `PerScopeLimit = 2 × limit` candidates from its own scope.
- Only active, unexpired rows matching the active embedder's `embedding_model` and `embedding_dim` are considered.
- Optional `tags` filters are pushed inside each branch via `f.tags @> $tags` so they match `idx_facts_tags_gin`.

Because `LIMIT` executes *inside* each scope branch before weighting and merging, a massive company or function corpus can never starve a small team of candidates.

## Ranking formula and weight math

After the branches merge, PostgreSQL filters out weak matches using raw cosine similarity (`similarity >= min_similarity`, default `0.20`), then computes:

$$
\text{final\_score} = \text{similarity} \times w_{\text{scope}} \times w_{\text{verification}}
$$

Default weights are chosen so that closer scopes win ties, while much stronger matches from wider scopes still rise to the top:

| Scope / State | Default weight | Rationale |
| --- | --- | --- |
| `team` | `1.00` | Closest context to the caller's work |
| `unit` | `0.90` | Shared across sibling teams |
| `function` | `0.85` | Cross-cutting discipline guidance |
| `company` | `0.78` | Org-wide policies and shared resources |
| Verified fact | `1.00` | Checked and confirmed by a person or agent |
| Unverified fact | `0.95` | Gentle nudge down without dropping the fact |

> [!TIP]
> **Why `0.95` for unverified facts?** That step is deliberately smaller than *every* gap between adjacent scope weights:
>
> - $0.95 \times 1.00 = 0.95 > 0.90$ (unverified `team` still beats verified `unit`)
> - $0.95 \times 0.90 = 0.855 > 0.85$ (unverified `unit` still beats verified `function`)
> - $0.95 \times 0.85 = 0.8075 > 0.78$ (unverified `function` still beats verified `company`)
>
> Verification settles close calls without ever reordering scopes for equally relevant facts ([ADR-0017](adr/0017-fact-sources-and-verification.md)). And because `min_similarity` applies to raw cosine similarity *before* weights, an unverified fact is never hidden solely for being unverified.

## Guarded HNSW vs. exact search

Approximate nearest-neighbor indexes like HNSW are fast on large corpora, but they have a well-known failure mode: **duplicate-vector islands**. When many facts share identical or near-identical embeddings, HNSW's graph can fracture into components that a traversal cannot escape, causing a query to return fewer rows than requested even when thousands of matches exist ([ADR-0011](adr/0011-exact-dedup-and-guarded-hnsw-cascade-search.md)).

To get both accuracy on normal scopes and speed on huge ones, each scope branch in `searchSQL` decides its execution path at runtime:

1. **Small scopes run exact search.** A lightweight `size_i` CTE counts matching facts capped at `PUNK_EXACT_SEARCH_MAX_FACTS + 1` (default `2,500 + 1`). If a scope has at most `2,500` matching facts, it evaluates exact cosine distance over a `MATERIALIZED` CTE (which prevents PostgreSQL from substituting HNSW).
2. **Large scopes try HNSW with a safety net.** When a scope exceeds `2,500` matching facts, `ann_i` queries the partial HNSW index for `PerScopeLimit` rows. If HNSW returns fewer than `PerScopeLimit` rows—a sure sign it got trapped in an island—a one-time SQL `CASE` filter automatically falls back to the exact `MATERIALIZED` CTE.
3. **Deduplication never trusts HNSW.** Write-time duplicate checks (`store.SimilarInScopeQuery`) set `Exact: true`, guaranteeing deterministic duplicate detection regardless of scope size.

## Four PostgreSQL & `pgvector` tuning decisions

Out of the box, PostgreSQL and `pgvector` make defaults that fight filtered multi-tenant vector search. `punkd` applies four targeted adjustments so plans stay fast and predictable:

1. **Unconstrained column with per-dimension partial indexes** ([ADR-0003](adr/0003-pgvector-unconstrained-column-and-partial-hnsw-index.md)). The `facts.embedding` column has no fixed dimension, so deployments can switch embedding models without rewriting the table schema. On startup, `EnsureVectorIndex` creates a partial expression HNSW index (`idx_facts_embedding_hnsw_<dim>`) for the active dimension when `1 <= dim <= 2000`.
2. **Literal inlined predicates** ([ADR-0007](adr/0007-pgvector-hnsw-iterative-scan-and-literal-dim-predicate.md)). Both `f.status = 'active'` and `f.embedding_dim = <D>` are inlined as SQL literals rather than bound `$N` parameters. That lets PostgreSQL prove the query matches the partial HNSW index predicate even after switching to a generic cached plan.
3. **Connection-level planner and scan tuning** ([ADR-0007](adr/0007-pgvector-hnsw-iterative-scan-and-literal-dim-predicate.md), [ADR-0022](adr/0022-planner-cost-for-the-hnsw-index.md), [ADR-0026](adr/0026-wider-hnsw-search.md)). Every pooled connection configures `hnsw.iterative_scan`, `random_page_cost`, and `hnsw.ef_search` on connect—while preserving any explicit server or `DATABASE_URL` override.
4. **Inline embeddings in the heap row** ([ADR-0024](adr/0024-embeddings-in-the-row.md)). By default PostgreSQL moves columns larger than ~2 kB out of line into TOAST, forcing exact scans to do a separate lookup per vector. Migration [`006_inline_embeddings.sql`](../migrations/006_inline_embeddings.sql) sets `toast_tuple_target = 8160`, keeping vectors up to about 1,900 dimensions inside the main row and making exact searches and dedup 2–3× faster.

::: details Exact `AfterConnect` settings in `internal/store/postgres/postgres.go`

- **`hnsw.iterative_scan = 'relaxed_order'`** (only when `pgvector >= 0.8.0`): keeps scanning the HNSW graph when `WHERE` filters reject close neighbors, preventing broader scopes from starving narrower ones. Older `pgvector` logs a startup warning and runs without it.
- **`random_page_cost = 1.1`** (applied only if `pg_settings.source = 'default'`): PostgreSQL's default `4` assumes spinning disks and makes the planner sequentially sort ~10,000-row scopes instead of using the HNSW index.
- **`hnsw.ef_search = 400`** (applied only if `pg_settings.source = 'default'`): raises `pgvector`'s default `40` so large scopes miss far fewer top matches. Note that `SELECT '[1]'::vector` runs first so `pgvector` loads into the session and populates `pg_settings`.

:::

## Reserving slots for general rules (`scope_wide`)

In a team with thousands of narrow facts about individual services, a broad question like *"how do we configure timeouts?"* can be buried by hyper-specific matches. Marking a rule with `scope_wide: true` solves this without artificially inflating its similarity score ([ADR-0025](adr/0025-places-for-scope-wide-facts.md)).

`Store.SearchWithScopeWide` wraps retrieval in a `REPEATABLE READ` read-only transaction so both queries observe one consistent snapshot:

1. Run the normal weighted cascade query.
2. **Only if the results fill `limit`**, run a second query restricted to `f.scope_wide` (served by the partial index `idx_facts_scope_wide`).
3. `keepPlaces` in [`internal/service/service.go`](../internal/service/service.go) merges the two sorted lists so the overall #1 match always stays first, while **every second slot (positions 2, 4, 6, …)** goes to the highest-scoring unplaced `scope_wide` fact while any remain.

If a query returns fewer than `limit` matches, nothing is interleaved—every result appears strictly in score order.

## Non-blocking usage tracking (`useNotes` → `fact_uses`)

`punk attention` needs to know which facts are actively returned to agents and which have gone cold—without slowing down searches or bloating the HNSW index ([ADR-0031](adr/0031-last-use-of-facts.md)).

Updating a column on the `facts` table on every search would create a new row version and trigger updates across **every index on `facts`, including HNSW**. Instead:

- After each search where `limit > 1` (so `punk doctor`'s 1-result health check never marks facts as used), `useNotes` in [`internal/service/uses.go`](../internal/service/uses.go) records the **top 3 results** in an in-memory map keyed by `(company_id, fact_id)` and UTC date.
- Entries already saved today are skipped immediately.
- A background loop flushes pending dates **once a minute**—and once more during graceful shutdown—into the separate `fact_uses(fact_id, last_used)` table ([`008_fact_uses.sql`](../migrations/008_fact_uses.sql)).

Searches never block on a database write and never fail if a flush fails; unsaved dates stay in memory for the next cycle.

## Measuring and tuning retrieval

Embedding models differ meaningfully in recall, prompt requirements, and speed. See [Embedding providers](embeddings.md) for Ollama task prompt labels (`<model>+prompts-v1`, [ADR-0013](adr/0013-ollama-task-prompts-and-prompted-model-labels.md)) and CPU latency benchmarks. To score search quality with your own model against the fixed evaluation set, see `make eval` in [Testing](testing.md) and [ADR-0018](adr/0018-retrieval-test-set.md).

## Next steps

- [Fact lifecycle and sync](architecture-lifecycle.md) — secret scanning, exact dedup, supersede chains, and `punk pull`
- [Data model and storage](architecture-storage.md) — schema isolation, migrations, and the RESP backend
- [Security and transports](architecture-security.md) — authentication, RBAC, and MCP session binding
