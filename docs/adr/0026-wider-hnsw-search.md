# ADR-0026: Wider HNSW Search in Large Scopes

- **Status**: Accepted (amends [ADR-0011](0011-exact-dedup-and-guarded-hnsw-cascade-search.md), [ADR-0022](0022-planner-cost-for-the-hnsw-index.md))
- **Date**: 2026-12-27

## Context

A scope with more than 2,500 facts is searched through the HNSW index. pgvector then keeps 40 candidates while it walks the index (`hnsw.ef_search`), its default. ADR-0022 measured that with random vectors and said real embeddings may differ. They do: with `embeddinggemma`, a team loses answers as soon as it passes 2,500 facts. At 2,530 facts, one search had the right fact in its top five for 53 of 79 test questions, against 66 with an exact search.

## Decision

Each pooled connection sets `hnsw.ef_search` to 400 if `pg_settings` says it is still the default. A server, role, database, or `DATABASE_URL` that sets a value, even 40, keeps it, as with `random_page_cost`.

`PUNK_EXACT_SEARCH_MAX_FACTS` stays 2,500.

## Measurements

The [retrieval test set](0018-retrieval-test-set.md) among 52,629 invented facts, 10,000 of them in one team and 40,000 in another, with `embeddinggemma` vectors. `punkd` ran on 4 vCPUs with `pgvector/pgvector:pg17`. "Same as exact" is the share of the exact search's results that were returned. Times are medians for a whole request, without the time to embed the query.

| `hnsw.ef_search` | 10,000 facts: right fact in top five (of 33) | Same as exact | Time | 40,000 facts: right fact in top five (of 46) | Same as exact | Time |
| --- | --- | --- | --- | --- | --- | --- |
| 40 | 19 | 78% | 14 ms | 29 | 77% | 14 ms |
| 100 | 22 | 88% | 15 ms | 31 | 84% | 15 ms |
| 200 | 22 | 92% | 19 ms | 32 | 91% | 19 ms |
| **400** | 23 | 95% | 23 ms | 34 | 95% | 22 ms |
| 800 | 24 | 95% | 31 ms | 34 | 96% | 28 ms |
| Exact search | 26 | | 34 ms | 35 | | 195 ms |

With 8 callers at once, 400 answered about 150 searches per second and 40 about 260, with the load generator on the same machine.

## Rationale & Trade-offs

- **Pros**: Large teams get back most of the answers the index lost, with no setup and no rebuilt index.
- **Cons / Trade-offs**:
  - Searches of large scopes take about 9 ms longer, and a server at its limit answers about 40% fewer of them. A separate test with random vectors in a 40,000-fact team, without the HTTP server, went from 567 to 135 searches per second. An operator who needs the throughput can set a lower value.
  - Some answers are still lost. Raising `PUNK_EXACT_SEARCH_MAX_FACTS` to 10,000 avoids that for teams up to that size, at about 34 ms a search.
  - The facts are invented and many share a sentence pattern, which is hard on the index. Real facts may lose less.

## Alternatives Considered

- **800**: about 6 to 8 ms more for one more answer.
- **Raise the exact limit instead**: right for teams just above 2,500 facts, but does nothing for larger ones, and its cost grows with the team.
- **Rebuild the index with a larger `m` or `ef_construction`**: could improve recall for the same search time, but every existing index would have to be rebuilt. Not measured.

## References

- [`internal/store/postgres/postgres.go`](../../internal/store/postgres/postgres.go) (`New`)
- [`internal/store/postgres/postgres_integration_test.go`](../../internal/store/postgres/postgres_integration_test.go) (`TestConnectionSettings`)
