# Fact lifecycle, deduplication, and sync

Facts in Punk Records are **immutable in text**. Rather than silently overwriting what an agent learned last month, every correction adds a new fact linked to the old one. That keeps history auditable, prevents concurrent writers from trampling each other, and lets local copies detect changes cheaply with scope hashes.

![Fact write pipeline, state transitions, and immutable supersede chain](diagrams/fact-lifecycle.excalidraw)

## The write pipeline (`StoreFact`)

Every write—whether from REST, `punk store`, `punk import`, or MCP `store_fact`—flows through `Service.StoreFact` in [`internal/service/service.go`](../internal/service/service.go). The order of steps is deliberate:

::: steps

1. **Parse, validate, and reject secrets** ([ADR-0015](adr/0015-reject-secrets-on-store.md)).
   `parseStoreFact` checks field lengths, `confidence`, `ttl_hours`, `dedup_mode`, and `sources`, then runs `RejectSecrets` across `content`, `summary`, `tags`, `sources`, and recursive `metadata` keys and string values. Any recognisable credential or URL password returns `400 Bad Request` **before any text leaves `punkd` for an embedding provider or database**. Errors name the field and secret kind, never the secret value.

2. **Confine caller context and resolve org slugs.**
   `Principal.Confine` pins member and maintainer keys to their own company and default team, then `Store.ResolveContext` maps slugs to IDs (auto-deriving a team's parent unit and rejecting mismatches with `400`).

3. **Embed `content` only.**
   The embedder runs with `embedder.TaskDocument` on the fact's `content`. The optional `summary` is used as a short human title on `/facts` and is **not** embedded ([ADR-0036](adr/0036-titles-for-facts.md)).

4. **Check for exact near-duplicates in the same scope.**
   `store.SimilarInScopeQuery` runs an exact cosine scan (`Exact: true`, bypassing HNSW) against active facts in the target scope. Matches at similarity `>= 0.90` are returned in `similar_existing`. When no explicit `supersedes_fact_id` is passed and the top match reaches `DedupThreshold = 0.92`:
   - `allow` (default) stores the new fact anyway and reports the matches.
   - `skip` returns the existing fact with `deduplicated: true` without writing.
   - `supersede` replaces the closest match atomically—and inherits `scope_wide` from it, since the caller never saw the auto-picked fact.

5. **Apply the role and review gate.**
   Member keys writing to `unit`, `function`, or `company` cannot publish immediately; they store `status = 'proposed'` instead. Before inserting a proposal, `punkd` checks up to 20 waiting proposals in the same scope (`SimilarProposalsQuery`, `>= 0.92`) targeting the same `supersedes_fact_id`. If one already exists, it is returned with `deduplicated: true` regardless of `dedup_mode`.

6. **Commit atomically.**
   `InsertFact` or `ProposeFact` writes the new row inside a transaction, locking any superseded target row with `SELECT ... FOR UPDATE`.

:::

## States, transactional superseding, and history

A fact has four stored statuses (`proposed`, `active`, `superseded`, `archived`) plus soft TTL expiration (`expires_at <= now()`). Only **active, unexpired** facts appear in searches and listings ([ADR-0006](adr/0006-fact-lifecycle-dedup-supersede-and-ttl.md)).

| State | Visible in search? | Can transition to | Notes |
| --- | --- | --- | --- |
| `proposed` | No | `active` (approve), `archived` (reject) | Created by member keys for `unit`, `function`, or `company` |
| `active` | Yes (until expired) | `superseded`, `archived`, or soft `expired` | Only state eligible for `verify_fact` and `set_summary` |
| `superseded` | No | *(terminal)* | Points to its single replacement via `superseded_by` |
| `archived` | No | *(terminal)* | Retired without a replacement |

### Linear, race-free supersede chains

When a new fact supersedes an existing one—either directly at write time or when a maintainer approves a proposal—PostgreSQL locks the prior row with `SELECT ... FOR UPDATE` inside the insert transaction (`lockSupersedable` in [`internal/store/postgres/postgres.go`](../internal/store/postgres/postgres.go)):

- **Same-scope rule** ([ADR-0014](adr/0014-supersede-only-within-the-same-scope.md)): the old fact must live in the exact same scope (`team`, `unit`, `function`, or `company` and same entity ID), else `400`. That prevents a team correction from silently hiding a unit or company rule.
- **No forks or double-retires**: if two writers try to supersede the same fact concurrently, the second waits on the row lock, sees `status = 'superseded'`, and returns `409 Conflict` without storing anything. Archiving an already-superseded fact also returns `409`, preserving the chain.

Because every fact replaces at most one prior fact and is replaced by at most one newer fact, history is always a clean linear chain. When you fetch a fact by ID (`GET /api/v1/facts/{id}` or MCP `get_fact`), `GetFactWithHistory` walks the chain in one snapshot and `Fact.SetHistory` in [`internal/domain/history.go`](../internal/domain/history.go) keeps up to **50 versions** (centered near the requested fact, always keeping the current version) with each version's content capped at **500 characters** ([ADR-0028](adr/0028-fact-history.md)).

### Verification and one-time summaries

- **`VerifyFact`** ([ADR-0017](adr/0017-fact-sources-and-verification.md)): records an explicit claim that a fact still holds. It requires an active, unexpired fact (`409` otherwise), merges `last_verified_commits` with any previously verified repos, and leaves `updated_at` untouched. `punkd` never fetches URLs or clones Git repos.
- **`SetSummary`** ([ADR-0037](adr/0037-set-a-missing-summary.md)): lets you backfill a short title on an older fact stored without one. It works exactly once (`409` if a summary already exists or the fact is retired/expired), runs `RejectSecrets`, records `summary_added_at` and `summary_added_by_key`, and preserves the fact's ID, verification, and `updated_at`.

## Batch imports and re-embedding

- **Batch writes (`POST /api/v1/facts/batch`)** ([ADR-0023](adr/0023-batches-and-reembedding.md)): accepts 1 to 100 facts in [`internal/service/bulk.go`](../internal/service/bulk.go). It runs `prepareFact` (validation, secret checks, and RBAC) sequentially, embeds texts **concurrently** according to the embedder's `Concurrency()` with rate-limit retries, and then stores results **strictly in input order** so each fact deduplicates against facts earlier in the same batch. If item `k` fails, items `0..k-1` remain stored and the response returns `failed: {index: k, status, error}`.
- **Re-embedding (`POST /api/v1/reembed` / `punk reembed`)** ([ADR-0023](adr/0023-batches-and-reembedding.md)): restricted to `admin` keys and `PUNK_API_KEY`. It calls `Store.SetEmbedding` on up to 100 active or proposed unexpired facts per request that were indexed under another model or dimension. IDs, history, verifications, and `updated_at` stay completely intact.

## Maintenance radar (`punk attention`)

`Service.Attention` in [`internal/service/attention.go`](../internal/service/attention.go) inspects one scope and reports facts that need human eyes—without ever auto-archiving anything ([ADR-0032](adr/0032-facts-that-need-attention.md), [ADR-0033](adr/0033-near-duplicate-facts.md)):

| Reason | Trigger | Ordering |
| --- | --- | --- |
| `unverified` | Recorded in `fact_uses` within the last 30 days and never verified | Most recently used first |
| `unused` | Not stored, approved, used, or verified in the last 90 days (empty until 90 days after `uses_recorded_since`) | Unused longest first |
| `expiring` | Expires within 14 days (only for facts created with TTL ≥ 30 days) | Expiring soonest first |
| `duplicate` | Similarity `>= 0.90` (configurable) to an older active fact in the scope, unless both were verified after the newer one was stored | Most similar first |

Because near-duplicate detection compares pairs across a scope on demand, `punkd` bounds each request (`maxCompared = 1000`, `maxComparisons = 4,000,000`) and returns a `next` cursor when a large scope needs multiple passes. `punk attention` automatically follows `after`/`next` until every pair has been checked.

## Scope versioning and incremental sync (`punk pull`)

Polling and re-downloading an entire company's facts on every session wastes bandwidth and database time. [`internal/domain/versions.go`](../internal/domain/versions.go) gives every scope a deterministic content fingerprint ([ADR-0039](adr/0039-detect-changed-facts.md)):

- For each scope, `VersionsOf` sorts current (active, unexpired) facts by ID and hashes `(fact_id, summary_added_at_unix_micro)` with SHA-256 into a short scope `version`.
- It then hashes all `(scope_type, scope_slug, scope_version)` tuples together into one company-wide `version`, which `GET /api/v1/facts/versions` also exposes as an HTTP `ETag` supporting `If-None-Match` → `304 Not Modified`.
- Because verifications, `fact_uses`, and re-embeds do **not** alter a fact's text, they leave the version unchanged.

> [!NOTE]
> **Order matters:** `punk pull` reads `GET /api/v1/facts/versions` *before* fetching changed scopes. If a fact changes between the two calls, the stored version is guaranteed to look stale on the very next check rather than silently missing the edit.

When you want to check specific fact IDs you already hold, `POST /api/v1/facts/check` accepts up to **500 IDs** in [`internal/service/versions.go`](../internal/service/versions.go). It fetches `Lifecycles` in rounds—following `superseded_by` links to the end of each chain while guarding against cycles—and reports each ID as `current`, `proposed`, `superseded` (with `replaced_by`), `archived`, `expired`, or `missing`.

## Next steps

- [Search and ranking](architecture-search.md) — how active facts are retrieved and scored
- [Data model and storage](architecture-storage.md) — schema constraints, migrations, and interchangeable stores
- [Security and transports](architecture-security.md) — keys, principals, review rules, and MCP safety
