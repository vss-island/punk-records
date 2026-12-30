# ADR-0029: A Store on the Redis Protocol

- **Status**: Accepted
- **Date**: 2026-12-28

## Context

People who run Punk Records should be able to choose a store other than PostgreSQL. Several servers speak the Redis protocol, RESP. Two of them have the same commands for sets of vectors with attributes, and the same transactions (`WATCH`, `MULTI`, `EXEC`):

- **Redis**, since version 8.
- **[Tortoise](https://github.com/vss-island/tortoise-datastore)**, a data store for AI agents with cheap branches. It has no release yet, and its vector search is in a pull request that may still change.

## Decision

1. **`PUNK_STORAGE=resp` with `RESP_URL`** selects the store, named after the protocol and not after a server. `RESP_URL` alone is enough. If `DATABASE_URL` is set too, `punkd` asks for `PUNK_STORAGE` instead of guessing. PostgreSQL stays the recommended store.
2. **`punkd` tries out the server when it starts**, instead of asking for its name or version. It refuses one that lacks a command or option that the store needs.
3. **Lists are the only thing that is done in two ways.** Facts are listed by age, and organizations by slug. Tortoise reads keys in order with `KV.SCAN`, and has no sorted sets. Redis has sorted sets, and can't read keys in order. [`lists.go`](../../internal/store/resp/lists.go) has both, and `punkd` uses sorted sets if there is no `KV.SCAN`. A list changes in the same transaction as the fact. A list is read only as far as needed. Tortoise looks up a tag by itself (`WHERE`), while with Redis `punkd` goes through up to 1,000 entries at a time.
4. **Each scope and embedding model has its own vector set**, so a search only compares vectors it could return. Only active and proposed facts are in it. Facts marked as scope-wide are also in a second, smaller set, because most searches ask for those as well ([ADR-0025](0025-places-for-scope-wide-facts.md)).
5. **All searches are exact** ([ADR-0011](0011-exact-dedup-and-guarded-hnsw-cascade-search.md)). By default, Redis rounds vectors to 8 bits per number and searches an approximate index, so the store passes `NOQUANT` and `TRUTH`. Tortoise always searches this way, and accepts both.
6. **A search reads all its scopes in one read-only `MULTI`**, which the server answers from one moment. It then reads the facts it found. One that was retired in between is returned as the search saw it, so a result never holds a fact with its replacement.
7. **`go-redis` runs in RESP2 with its automatic retries off.** They would repeat a write that got no answer but may have been saved, and a transaction on a new connection that watches nothing. The store itself repeats only what the server refused as `BUSY` or `LOADING`, and transactions that lost to another writer.
8. **History is read one version at a time.** A replaced fact never changes again, so only the end of the chain can, and the result is still one state ([ADR-0028](0028-fact-history.md)).
9. **`punk/format` holds the version of the layout.** `punkd` refuses to start on another one. There are no migrations yet.

The servers also differ in details that the tests found:

- Redis doesn't remove the backslashes from quoted text in filters, so tags are stored for filters in a form without special characters.
- `EPSILON`, a limit to the distance, means twice as much in Redis 8.12 as in 8.2. The store leaves out facts that aren't similar enough by itself.
- Redis returns any of several equally similar vectors, and Tortoise the first by name. A search reads 50 more than it needs, and keeps the newest.

## Measurements

Facts with random vectors of 768 numbers in one team, with the server, `punkd`'s store, and the caller on one machine with 4 vCPUs. Times are medians, without the time to embed. "Search" includes the search for scope-wide facts, and there were none.

| Server | Facts in the team | Search | Duplicate check | Store a fact |
| --- | --- | --- | --- | --- |
| Redis 8.12.2 | 2,500 | 4.7 ms | 5.2 ms | 2.3 ms |
| Redis 8.12.2 | 10,000 | 22.6 ms | 20.0 ms | 4.3 ms |
| Tortoise | 2,500 | 5.7 ms | 3.4 ms | 1.9 ms |
| Tortoise | 10,000 | 10.1 ms | 7.1 ms | 1.6 ms |

In another test, six writers replaced facts while Tortoise was killed five times. After each restart, the last fact that each writer was told was stored was there, and lists and searches agreed. `punkd`'s store reconnected by itself. This wasn't tried with Redis, where it depends on the settings for persistence.

## Rationale & Trade-offs

- **Pros**: All searches are exact, whatever the size of a scope. People who already run Redis don't need another database. With Tortoise, the user in `RESP_URL` names a branch.
- **Cons / Trade-offs**:
  - Search time grows with the size of a scope. Redis does nothing else during a search in a transaction, which is every one except those of a single vector set, such as duplicate checks.
  - Redis builds its approximate index even though no search uses it, so storing a fact takes longer as the scope grows.
  - Redis Cluster doesn't work, as a transaction changes keys in several of its slots.
  - Lists of more than 1,000 entries, and shorter ones in which more than 50 facts have expired, are read in pages, each from its own moment. A fact replaced between two pages can be missing along with its replacement.
  - Retired facts lose their vectors. No search returns them, and `punk reembed` skips them.
  - A search returns at most 1,000 facts of a scope. The API allows 100.
  - Merging a Tortoise branch works key by key. If both sides changed the same fact, Tortoise reports a conflict. If each side added the same fact, both stay, as nothing checks for duplicates in a merge.

## Alternatives Considered

- **A store for Tortoise only**: this came first, but nearly all of it worked on Redis too.
- **Lists as sets of vectors, read with `VRANGE`**: the same on both servers, but it misuses vectors, needs one more request to read each entry, and Redis only has `VRANGE` since 8.4.
- **One vector set for all facts, with filters for company, scope, and model**: fewer sets, but every search compares every company's vectors.
- **Fact content in the vectors' attributes**: one request less per search, but the content then takes up memory next to the vectors.
- **Redis's own search engine (`FT.SEARCH`)**: Tortoise doesn't have it.

## References

- [`internal/store/resp/layout.go`](../../internal/store/resp/layout.go)
- [ADR-0012: Deepened Store, Embedder, and HTTP Client Seams](0012-deepened-store-and-embedder-seams.md)
