# Architecture

Punk Records is a shared knowledge daemon (`punkd`) backed by PostgreSQL + `pgvector`, paired with a thin stdio MCP adapter (`punk-mcp`) and an operator CLI (`punk`). Everything runs out of one Go codebase with clear seams between domain rules, business logic, transports, embeddings, and storage.

![Punk Records component topology](diagrams/system-topology.excalidraw)

*Click any box in the diagram above to jump straight to its deep dive.*

## Design philosophy

Four choices shape the rest of the codebase:

- **One daemon, thin clients.** `punkd` owns storage, embeddings, migrations, authentication, and RBAC. Both `punk-mcp` and `punk` are stateless HTTP clients that hold no database or embedding credentials.
- **Parse at the edge, trust inside.** Core invariants—single-scope facts, finite non-zero vectors, valid confidences, and role-scoped principals—are enforced by Go types in [`internal/domain/`](../internal/domain/) before business logic or SQL ever sees them ([ADR-0008](adr/0008-typed-domain-values.md)).
- **Org-aware vector retrieval.** Searches pull candidates from each scope on the caller's path independently, guard HNSW against duplicate-vector islands, and reserve slots for general rules so large teams never drown out important guidance.
- **Interchangeable stores.** Business logic talks exclusively to `store.Store`. PostgreSQL + `pgvector`, the experimental RESP store (Redis 8.2+ / Tortoise), and the in-memory store all pass the same contract suite and property tests in [`internal/store/storetest/`](../internal/store/storetest/).

## Deep dives

::: cards

- [Search and ranking](architecture-search.md) Per-scope `UNION ALL`, the ranking math, guarded HNSW vs. exact search, `scope_wide` slots, and async usage tracking.
- [Fact lifecycle and sync](architecture-lifecycle.md) Pre-embed secret scanning, exact dedup, review proposals, immutable supersede chains, `punk attention`, and `punk pull`.
- [Data model and storage](architecture-storage.md) Domain types, composite tenant isolation, advisory-locked migrations, inline embeddings, and the RESP store layout.
- [Security and transports](architecture-security.md) Constant-time auth, `Service.As` capability scoping, dual MCP transports, one-time invites, and prompt-injection hardening.

:::

## Component map

| Layer | Package | Responsibility |
| --- | --- | --- |
| Daemon entrypoint | [`cmd/punkd/main.go`](../cmd/punkd/main.go) | Loads config, initializes embedder and store, mounts REST, `/mcp`, and embedded browser pages, handles graceful shutdown. |
| Stdio MCP adapter | [`cmd/punk-mcp/main.go`](../cmd/punk-mcp/main.go) | Lightweight local bridge forwarding MCP tool calls over HTTP to `punkd`; logs strictly to `stderr`. |
| Operator CLI | [`cmd/punk/main.go`](../cmd/punk/main.go), [`internal/cli/`](../internal/cli/cli.go) | Org sync, key management, review queue, terminal search/store/verify, `pull`, `attention`, `import`/`export`, and `reembed`. |
| HTTP & Web UI | [`internal/api/`](../internal/api/) | Bearer auth middleware, `X-Punk-*` context extraction, JSON error mapping, typed HTTP `Client`, and `/facts`, `/keys`, `/join`. |
| MCP server | [`internal/mcpserver/`](../internal/mcpserver/server.go) | Exposes 8 tools over a shared `Backend` interface, quotes untrusted text, bounds output size, and binds `/mcp` sessions. |
| Core service | [`internal/service/`](../internal/service/service.go) | Validation, `Service.As` RBAC, secret rejection, exact dedup, weighted cascade orchestration, `keepPlaces`, and `useNotes`. |
| Domain model | [`internal/domain/`](../internal/domain/) | Pure validated values (`Scope`, `Embedding`, `Confidence`), lifecycle states, secret rules, history trimming, and scope hashing. |
| Embedder port | [`internal/embedder/`](../internal/embedder/) | `Embedder` interface returning validated `domain.Embedding` for OpenAI, Gemini, Ollama, and `localhash`. |
| Storage port | [`internal/store/`](../internal/store/store.go) | `Store` interface implemented by [`postgres/`](../internal/store/postgres/), [`resp/`](../internal/store/resp/), and [`memory/`](../internal/store/memory/). |
| Schema migrations | [`migrations/`](../migrations/) | Embedded SQL migrations (`001_init.sql` onwards) applied in lexical order under a session advisory lock. |

## End-to-end request flows

Every write and search follows a predictable path through the daemon:

- **Storing a fact (`store_fact` / `POST /api/v1/facts`)**: `internal/api` authenticates the bearer token into a `domain.Principal` and calls `svc.As(p).StoreFact`. The service validates input and rejects secrets *before* calling the embedder, resolves org slugs, runs an exact same-scope duplicate scan, routes member writes for wider scopes to `proposed`, and commits inside a transaction with `SELECT ... FOR UPDATE` on any superseded fact. See [Fact lifecycle and sync](architecture-lifecycle.md).
- **Searching facts (`search_facts` / `POST /api/v1/facts/search`)**: The service resolves the caller's matrix path, embeds the query with `TaskQuery`, and executes a `REPEATABLE READ` per-scope `UNION ALL` search that chooses exact distance or guarded HNSW per scope. If results fill `limit`, a second query interleaves `scope_wide` rules into every second slot. Finally, the top 3 results are queued in memory for the once-a-minute flush to `fact_uses`. See [Search and ranking](architecture-search.md).

## Startup and graceful shutdown

[`cmd/punkd/main.go`](../cmd/punkd/main.go) follows a careful boot sequence so fresh databases and rolling restarts behave cleanly:

1. **Validate auth invariants**: refuses to start unauthenticated if named API keys exist in the store, or if `PUNK_API_KEY` matches a named key's SHA-256 hash. Defaults bind address to `127.0.0.1:8080` when no key is set.
2. **Select storage backend**: uses `postgres` if `DATABASE_URL` is set, `resp` if `RESP_URL` is set, or falls back to `memory` (unless `PUNK_STORAGE` selects one explicitly).
3. **Bootstrap PostgreSQL schema**: opens a plain `pgx.Connect` first to run advisory-locked embedded migrations (creating `EXTENSION vector`) before opening the `pgxpool.Pool` with `pgxvec.RegisterTypes`, session planner tuning, and `EnsureVectorIndex`.
4. **Serve & flush on exit**: runs the `useNotes` background flusher every minute. On `SIGINT` or `SIGTERM`, drains in-flight HTTP requests and performs one final flush of recorded fact uses before closing the store.

## Next steps

If you are deploying or testing Punk Records rather than exploring its internals, see [Run punkd](run-punkd.md), [Run on Kubernetes](kubernetes.md), [Host it for free](free-hosting.md), and [Testing](testing.md).
