# Data model and storage backends

Punk Records enforces its most important invariants twice: once in Go's type system so invalid states cannot be constructed, and again inside the storage layer so bugs or concurrent writers cannot corrupt tenant isolation or scope rules.

![Matrix org schema, composite company isolation, and storage backends](diagrams/schema-and-stores.excalidraw)

## Parse at the edge, trust inside (`internal/domain`)

Rather than scattering nil checks and string comparisons across services and SQL builders, [`internal/domain/`](../internal/domain/) models invariants as opaque validated values ([ADR-0008](adr/0008-typed-domain-values.md)):

- **`domain.Scope`**: represents the single place a fact lives. It can only be created by `TeamScope`, `UnitScope`, `FunctionScope`, `CompanyScope`, or `ScopeFromColumns`, making mismatched `(scope_type, id)` pairs impossible to represent.
- **`domain.Embedding`**: built exclusively through `NewEmbedding`, which rejects empty vectors, dimension mismatches, `NaN`/`Inf` values, and zero-L2-norm vectors (preventing `NaN` cosine distances in `pgvector`). Two embeddings are `Comparable` only when both `Model()` and `Dim()` match.
- **`domain.NewFact` vs `domain.Fact`**: separate write and read models. Only writes carry a vector; reads, listings, and API responses never haul megabytes of floats around unnecessarily.
- **`domain.Confidence`**: parsed into `(0, 1]` with unset `0` mapped to `1`.

## PostgreSQL schema and composite tenant isolation

The primary store uses PostgreSQL with `pgvector`, evolving through embedded SQL files in [`migrations/`](../migrations/) ([ADR-0001](adr/0001-matrix-org-hierarchy-and-scope-isolation.md)):

| Table | Purpose | Key constraints |
| --- | --- | --- |
| `companies` | Top-level tenant | `slug UNIQUE` |
| `units` | Groups of teams inside a company | `UNIQUE (company_id, slug)`, `UNIQUE (company_id, id)` |
| `teams` | Working teams under one unit | Composite FK `(company_id, unit_id) → units(company_id, id)` |
| `functions` | Cross-cutting disciplines | `UNIQUE (company_id, slug)`, `UNIQUE (company_id, id)` |
| `facts` | Knowledge items + unconstrained `embedding vector` | Composite FKs to `teams`/`units`/`functions`, `chk_fact_scope_columns`, `toast_tuple_target = 8160` |
| `fact_uses` | Last UTC day each fact placed in top 3 | Separate table (`fact_id PK`) to avoid HNSW write amplification |
| `api_keys` | Named access keys | Stores only 32-byte SHA-256 `secret_hash`; revoked rows kept for audit |
| `invites` | One-time key creation links | Stores only SHA-256 `code_hash`; 3-day expiry; `member`/`maintainer` only |
| `schema_migrations` | Applied migration versions | SHA-256 checksum verified on every startup |

Two layers protect tenant boundaries:

1. **Composite foreign keys** ensure a `team` can never point at another company's `unit`, and a `fact` can never point at another company's `team`, `unit`, or `function`.
2. **Store-level `company_id` predicates** on every lookup, archive, verify, summary update, and supersede by ID ([ADR-0010](adr/0010-company-scoped-fact-access-and-team-default-listing.md)). A fact belonging to another company returns `ErrNotFound` (`404`), never `403`, so callers cannot probe IDs across companies.

`chk_fact_scope_columns` enforces strict single-scope exclusivity right in PostgreSQL:

- `team` → only `team_id` is non-null
- `unit` → only `unit_id` is non-null
- `function` → only `function_id` is non-null
- `company` → `team_id`, `unit_id`, and `function_id` are all null

::: details Partial index suite on `facts`

Because retired and expired rows accumulate over time, nearly every index on `facts` is partial:

- **Per-scope active B-trees**: `idx_facts_active_team`, `idx_facts_active_unit`, `idx_facts_active_function`, `idx_facts_active_company` (all `WHERE status = 'active' AND scope_type = ...`).
- **Tag filtering**: `idx_facts_tags_gin` (`GIN (tags) WHERE status = 'active'`).
- **Expiry & review**: `idx_facts_expires_at` (`WHERE status = 'active' AND expires_at IS NOT NULL`) and `idx_facts_proposed` (`WHERE status = 'proposed'`).
- **General rules**: `idx_facts_scope_wide` (`WHERE status = 'active' AND scope_wide`).
- **FK maintenance**: `idx_facts_superseded_by` and `idx_facts_supersedes_fact_id` so `ON DELETE SET NULL` never scans the whole table.
- **Vector search**: dynamic partial expression HNSW index `idx_facts_embedding_hnsw_<dim>` created at startup for `1 <= dim <= 2000`.

:::

## Bootstrap startup and advisory-locked migrations

When `punkd` starts against PostgreSQL, it intentionally opens a **plain `pgx.Connect` connection first** before creating its `pgxpool.Pool` ([`internal/store/postgres/postgres.go`](../internal/store/postgres/postgres.go)):

1. `pgxvec.RegisterTypes` asks PostgreSQL for the OID of the `vector` type as soon as a pooled connection opens. On a fresh database, `CREATE EXTENSION IF NOT EXISTS vector` inside [`001_init.sql`](../migrations/001_init.sql) hasn't run yet—so registering types first would fail.
2. `RunMigrations` in [`internal/store/postgres/migrate.go`](../internal/store/postgres/migrate.go) acquires a **session advisory lock** (`pg_advisory_lock` with a 30-second timeout) so multiple replicas starting together serialize schema changes cleanly.
3. Each embedded `.sql` file's SHA-256 checksum is verified against `schema_migrations`. Editing an already-applied migration fails fast at startup rather than drifting silently.
4. Migrations run inside transactions by default (unless the first non-blank line is `-- no-transaction`).
5. `EnsureVectorIndex` reuses the same advisory lock because concurrent `CREATE INDEX IF NOT EXISTS` statements on the same name can otherwise fail with duplicate-key errors in `pg_class`.

> [!IMPORTANT]
> Because migrations and HNSW index creation rely on a session-level advisory lock, point `DATABASE_URL` at a **direct or session-pooled** PostgreSQL connection—not a transaction-pooled PgBouncer endpoint.

## Experimental RESP store (`internal/store/resp`)

The exact same `store.Store` interface also runs on servers speaking the Redis protocol (RESP) with vector sets—tested on **Redis 8.2+** and **[Tortoise](https://github.com/vss-island/tortoise-datastore)** ([ADR-0029](adr/0029-resp-store.md)). Support is experimental; use PostgreSQL for data you cannot lose.

[`internal/store/resp/layout.go`](../internal/store/resp/layout.go) defines the flat keyspace (all prefixed with `punk/`):

- **Records**: `punk/fact/<company>/<fact>`, `punk/used/<company>/<fact>`, `punk/api-key/<name>`, `punk/invite/<invite>`, plus SHA-256 reverse lookup keys.
- **Ordered lists** (kept in step inside optimistic `WATCH`/`MULTI` transactions):
  - `punk/list/<company>/<scope>/<status>/<newest-first>`
  - `punk/live/<company>/<oldest-first>` (active + proposed)
  - `punk/proposed/<company>/<oldest-first>`
  - Server-specific list commands are isolated in [`internal/store/resp/lists.go`](../internal/store/resp/lists.go)—the only part that differs between Redis and Tortoise.
- **Dual vector sets** per `(company, scope, dim, model)`:
  - `punk/all/<company>/<scope>/<dim>/<model>` holds every live fact in that scope.
  - `punk/wide/<company>/<scope>/<dim>/<model>` holds a second copy of facts marked `scope_wide: true`, making general-rule lookups fast.
  - Each vector carries JSON attributes (`status`, `tags`, `expires`, `verified`) for exact filtered searches.

On **Tortoise**, the URL user selects a branch (`redis://try-1:token@localhost:8089`, defaulting to `main`). Because Tortoise branches are cheap, agents can work on an isolated copy of the entire knowledge base and merge or discard it afterwards. On non-`main` branches, `punkd` intentionally skips writing `fact_uses` so usage timestamps never create spurious merge conflicts.

## In-memory store and contract parity

When neither `DATABASE_URL` nor `RESP_URL` is set, `punkd` falls back to [`internal/store/memory/`](../internal/store/memory/), a thread-safe in-memory store for unit tests and zero-setup trials.

Every storage backend—`memory`, `postgres`, and `resp`—must pass the **exact same contract suite** in [`internal/store/storetest/`](../internal/store/storetest/), which covers:

- Deterministic ordering (`created_at DESC, id ASC`) and identical default limits
- Tenant isolation and single-scope exclusivity
- Concurrent supersede semantics and linear history chains
- A stateful model-based property test powered by `rapid` ([ADR-0009](adr/0009-layered-testing-with-property-based-tests.md), [ADR-0012](adr/0012-deepened-store-and-embedder-seams.md))

## Next steps

- [Search and ranking](architecture-search.md) — per-scope top-K queries and guarded HNSW execution
- [Fact lifecycle and sync](architecture-lifecycle.md) — write validation, dedup, and scope versioning
- [Security and transports](architecture-security.md) — API keys, RBAC, invites, and MCP boundaries
