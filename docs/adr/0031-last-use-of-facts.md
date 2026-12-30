# ADR-0031: The Last Day a Fact Was Used

- **Status**: Accepted
- **Date**: 2026-12-30

## Context

As a team grows, so do the facts that nobody needs any more, that nobody ever checked, or that say the same thing twice. A list of those would let someone verify, merge, or archive them. Most of what it needs is stored already, but not which facts searches still return: a fact that nobody has needed for months looks like one that agents rely on every day.

Recording that means a write for something that so far only reads, and searches should not get slower or start to fail because of it.

## Decision

1. **`punkd` records the last day each fact was used**, as a date in UTC. It records no count, and not who searched or for what. There is no setting for it.
2. **A fact is used when it is among the first three results of a search.** Three leave room for the best match, the best fact marked as scope-wide ([ADR-0025](0025-places-for-scope-wide-facts.md)), and one more. Reading a fact by ID doesn't count, since checking an unused fact would then mark it used. Neither do listings and duplicate checks, nor a search for a single result, because `punk doctor` makes one.
3. **Searches only note uses in memory.** `punkd` stores the notes once a minute in one batch, each fact at most once a day. It also stores them as soon as it is told to stop, since open MCP streams can delay the shutdown until something kills it, and once more at the end. If that fails, it keeps them for the next time.
4. **PostgreSQL keeps the dates in a table of their own**, `fact_uses` (migration 008). A later date replaces an earlier one, so several `punkd` can share it.
5. **The RESP store keeps one key per fact**, `punk/used/<company>/<fact>`. The format of the layout stays the same, since an older `punkd` ignores these keys.
6. **On a Tortoise branch other than `main`, nothing is recorded.** Tortoise merges key by key, and two different dates for one fact would make every such merge a conflict.
7. **The store also knows since when it records uses**, so that a fact isn't taken for unused only because nobody was counting. On a Tortoise branch that is always now.

## Measurements

On one machine with 4 vCPUs, PostgreSQL 17, and 2,500 facts with random 768-number vectors in one scope, without the time to embed. Runs took 3 to 4 seconds each, and most were done twice, so differences under about 10% are noise. The batches ran every second here, 60 times as often as `punkd` does it.

| Where uses are written | Median search, one caller | Searches per second, eight callers |
| --- | --- | --- |
| Nowhere | 6.9–7.2 ms | 471–475 |
| Own table, in batches | 6.8–7.8 ms | 426–438 |
| Own table, in each search | 7.6–8.4 ms | 424–439 |
| A column of `facts`, in each search | 13.0 ms | 277 |

One batch of 2,500 facts took 22 to 24 ms to the separate table, and 2 seconds to a column of `facts`, which also grew that table from 20 to 40 MB. In Redis 8.2.0, writing 2,500 keys took 6 ms.

How many results should count? On the [retrieval test set](0018-retrieval-test-set.md) with `embeddinggemma`, 89 searches over 125 facts. No question is about 54 of those facts:

| Results that count | Right fact among them, of 79 | Facts marked used | Of the 54 that no question is about |
| --- | --- | --- | --- |
| 1 | 68 | 71 | 7 |
| 2 | 78 | 90 | 19 |
| **3** | 78 | 96 | 25 |
| 5 | 78 | 104 | 33 |
| 10 | 79 | 112 | 41 |

## Rationale & Trade-offs

- **Pros**: Searches take no longer and can't fail because of a record of use. Every store does the same, except on Tortoise branches.
- **Cons / Trade-offs**:
  - A crash loses up to a minute of uses.
  - "Used" means shown near the top, not relied on. A fact that often ranks high for the wrong questions never looks unused.
  - `punkd` can't tell that a Tortoise token without a user in `RESP_URL` is limited to a branch, so it records uses there. Name the branch in the URL.
  - Uses are not exported, as verifications aren't.

## Alternatives Considered

- **A column of `facts`**: simplest to read, but an update there usually adds to every index, HNSW included, which nearly doubled the time of a search.
- **Write in each search**: hardly slower on one machine, but it costs a round trip to a remote database, and a failed or slow write would hold up the search.
- **Count uses**: could sort facts by how much they are used, but needs exact adding across several `punkd` and a write for each use instead of one a day.
- **Count facts that agents open with `get_fact`**: a clearer sign, but search results show short facts in full, so agents rarely open one.

## References

- [`internal/service/uses.go`](../../internal/service/uses.go), [`migrations/008_fact_uses.sql`](../../migrations/008_fact_uses.sql), [`internal/store/resp/uses.go`](../../internal/store/resp/uses.go)
