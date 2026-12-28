# ADR-0029: Tortoise as a Store

- **Status**: Accepted
- **Date**: 2026-12-28

## Context

[Tortoise](https://github.com/vss96/tortoise-datastore) is a key-value store for AI agents. Making a branch of all its data is cheap, and a branch can be changed and searched by itself, then merged or dropped. It speaks the Redis protocol, with transactions (`WATCH`, `MULTI`, `EXEC`) and the commands of Redis's vector sets. People who run Punk Records should be able to use it instead of PostgreSQL.

It has no release yet. Vector search is in a pull request, and its commands may still change.

## Decision

1. **`PUNK_STORAGE=tortoise` with `TORTOISE_URL`** selects it. `TORTOISE_URL` alone is enough. If `DATABASE_URL` is set too, `punkd` asks for `PUNK_STORAGE` instead of guessing. PostgreSQL stays the recommended store.
2. **The store uses `go-redis` in RESP2**, with its automatic retries off. They would repeat a write that got no answer but may have been saved, and a transaction on a new connection that watches nothing. The store itself repeats only what Tortoise refused as `BUSY`, and transactions that lost to another writer.
3. **Each scope and embedding model has its own vector set**, so a search only compares vectors it could return. Only active and proposed facts are in it. Facts marked as scope-wide are also in a second, smaller set, because most searches ask for those as well ([ADR-0025](0025-places-for-scope-wide-facts.md)).
4. **A search reads all its scopes in one read-only `MULTI`**, which Tortoise answers from one moment. It then reads the facts it found. One that was retired in between is returned as the search saw it, so a result never holds a fact with its replacement.
5. **Lists are entries next to the facts**, sorted by age, and changed in the same transaction as the fact.
6. **History is read one version at a time.** A replaced fact never changes again, so only the end of the chain can, and the result is still one state ([ADR-0028](0028-fact-history.md)).
7. **`punk/format` holds the version of the layout.** `punkd` refuses to start on another one. There are no migrations yet.

## Measurements

Facts with random vectors of 768 numbers in one team, with Tortoise, `punkd`'s store, and the caller on one machine with 4 vCPUs. Times are medians, without the time to embed. "Search" includes the search for scope-wide facts, and there were none.

| Facts in the team | Search | Duplicate check | Store a fact |
| --- | --- | --- | --- |
| 2,500 | 4.0 ms | 2.1 ms | 1.5 ms |
| 10,000 | 8.1 ms | 6.1 ms | 1.5 ms |

In another test, six writers replaced facts while Tortoise was killed five times. After each restart, the last fact that each writer was told was stored was there, and lists and searches agreed. `punkd`'s store reconnected by itself.

## Rationale & Trade-offs

- **Pros**: All searches are exact, whatever the size of a scope. Branches come for free: the user in `TORTOISE_URL` names one.
- **Cons / Trade-offs**:
  - Search time grows with the size of a scope, and vectors that are searched take up Tortoise's memory.
  - Lists of more than 1,000 entries are read in pages, each from its own moment. A fact replaced between two pages can be missing along with its replacement.
  - Retired facts lose their vectors. No search returns them, and `punk reembed` skips them.
  - A search returns at most 1,000 facts of a scope. The API allows 100.
  - Merging a branch works key by key. If both sides changed the same fact, Tortoise reports a conflict. If each side added the same fact, both stay, as nothing checks for duplicates in a merge.

## Alternatives Considered

- **One vector set for all facts, with filters for company, scope, and model**: fewer sets, but every search compares every company's vectors.
- **Fact content in the vectors' attributes**: one request less per search, but the content then takes up memory next to the vectors.
- **`KV.UPDATE` instead of `MULTI`**: one step instead of three, but it can't change vector sets.
- **Copying facts from PostgreSQL**: not needed yet.

## References

- [`internal/store/tortoise/layout.go`](../../internal/store/tortoise/layout.go)
- [ADR-0011: Exact Dedup Search and a Guarded HNSW Path](0011-exact-dedup-and-guarded-hnsw-cascade-search.md)
- [ADR-0012: Deepened Store, Embedder, and HTTP Client Seams](0012-deepened-store-and-embedder-seams.md)
