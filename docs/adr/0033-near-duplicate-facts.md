# ADR-0033: Near-Duplicate Facts

- **Status**: Accepted (amends [ADR-0032](0032-facts-that-need-attention.md))
- **Date**: 2026-12-30

## Context

Storing a fact checks for a near-duplicate, but at a similarity of 0.92, and `dedup_mode: allow` skips the check. So a scope still collects facts that say the same in other words, and an agent may find the outdated one. [ADR-0032](0032-facts-that-need-attention.md) made a list of facts that need attention. These belong in it.

## Decision

1. **A fourth reason, `duplicate`**, lists active facts that are at least 0.90 similar to an older active fact in the same scope, the most similar first. Each is shown with the one older fact it resembles most. A caller can choose another similarity.
2. **A pair is left out once both facts were verified after the newer one was stored.** Someone has then looked at both and wants to keep them.
3. **They are looked for on request**, and nothing is stored.
4. **`Store.SimilarOlder` compares facts that are already stored**, always exactly: with one query in PostgreSQL, and with one search for each fact in Redis and Tortoise.
5. **Large scopes are compared in parts.** One request compares up to 1,000 facts with all older ones, and fewer in scopes of more than 4,000 facts. The answer then has a `next` to go on from, and `punk` puts the parts together. That place is the time and ID of a fact, so facts that are stored or archived in between don't shift it.

## Measurements

With `embeddinggemma`, the default Ollama model, on 14 reworded pairs of the [retrieval test set](0018-retrieval-test-set.md) and an invented team of 1,000 facts, many of them about similar services:

| Similarity | Reworded duplicates found, of 14 | Facts flagged, of 1,000 |
| --- | --- | --- |
| 0.92 | 3 | 53 |
| **0.90** | 6 | 73 |
| 0.88 | 10 | 121 |
| 0.85 | 12 | 211 |

Comparing all of 2,500 facts with random 768-number vectors, in three requests, on one machine with 4 vCPUs:

| Store | All facts | Slowest request |
| --- | --- | --- |
| PostgreSQL 17 | 3.0 s | 1.2 s |
| Redis 8.2.0 | 8.6 s | 3.6 s |
| Tortoise | 5.3 s | 2.1 s |

## Rationale & Trade-offs

- **Pros**: Of a group of similar facts, all but the oldest are listed, once each, so the total says how many are too many. Nothing has to be kept up to date when facts change or are embedded again.
- **Cons / Trade-offs**:
  - At 0.90, more than half of the reworded duplicates are missed. A lower value would bury the rest in facts that only look alike.
  - The time grows with the square of the number of facts. By the figures above, 10,000 would take one to two and a half minutes, and 40,000 from a quarter of an hour to more than half an hour. One request stays at a few seconds.
  - Facts in different scopes aren't compared.
  - A pair is judged by the 20 most similar older facts. If someone kept all of those, further ones aren't shown.

## Alternatives Considered

- **Store the pairs when a fact is stored**: makes every store slower and has to be kept in step with archiving, replacing, and re-embedding, for a list that is read once in a while.
- **Use the HNSW index**: faster in large scopes, but it misses the facts this is about: identical vectors split its graph ([ADR-0011](0011-exact-dedup-and-guarded-hnsw-cascade-search.md)).
- **A command that merges two facts**: `punk store --supersedes` and `punk archive` do that already.

## References

- [`internal/service/attention.go`](../../internal/service/attention.go), [`internal/store/postgres/similar.go`](../../internal/store/postgres/similar.go), [`internal/store/resp/similar.go`](../../internal/store/resp/similar.go)
