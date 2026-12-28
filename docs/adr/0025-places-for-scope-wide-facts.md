# ADR-0025: Places in Search for Scope-Wide Facts

- **Status**: Accepted (amends [ADR-0002](0002-weighted-upward-cascade-per-scope-retrieval.md))
- **Date**: 2026-12-27

## Context

In a team with thousands of facts, those about single services hide the team's general rules. "How long do we keep logs" returns ten services' debug logs, because each is worded more like the question than "Checkout keeps its application logs for 90 days" is. With about 2,500 facts in the team, one search had the right fact in its top five for 41 of 53 questions. Agents recover by searching again, which costs time and tokens.

Changes to ranking alone were tried first, on the [retrieval test set](0018-retrieval-test-set.md) inside three crowds of about 2,500 invented facts per team. Crowd 1 repeats sentence templates, crowd 2 varies its wording, and crowd 3 is crowd 2 with the team's name in half the facts. Right fact in the top five, of 53, with `embeddinggemma`:

| Change | Crowd 1 | Crowd 2 | Crowd 3 |
| --- | --- | --- | --- |
| None | 41 | 43 | 42 |
| Spread out similar results (MMR) | 48 | 42 | |
| Add keyword matching (BM25) | 38 | 38 | |
| Mix the team's name into the query | 47 | 45 | 39 |
| Rerank with a small model (MiniLM) | 33 | 36 | 35 |

None helped on every crowd. The text doesn't reliably say whether a fact is general, but whoever stores it knows.

## Decision

1. **A fact can be marked `scope_wide`** when it is stored: it answers general questions about its scope, not only about one service in it. It is a boolean, false by default, in REST, MCP, `punk store --scope-wide`, and import and export. Migration `007_scope_wide.sql` adds the column.
2. **A search that fills its limit gives every second place to marked facts.** The best match stays first. The second, fourth, and so on go to the best marked facts not placed yet, as long as there are any above the similarity floor. The scores don't change, so results are no longer always in `final_score` order.
3. **A second store query finds the marked facts**, with the same scopes, weights, and floor. It is skipped when the first returns fewer facts than the limit, since those are all the matches. Both run in one read-only `REPEATABLE READ` transaction, so a search never returns a fact together with its replacement.
4. **Unmarked facts are searched as before.** To mark an existing fact, store it again with `scope_wide` and `supersedes_fact_id`. A replacement keeps the mark only if `dedup_mode: supersede` picked the old fact, since that caller never saw it.

## Measurements

**Do agents mark facts correctly?** Sonnet agents got the parameter's description and batches of about 90 facts, and were asked which they would mark. 675 were invented facts about single services. The other 120 are the test set's, each marked by two agents.

| | Marked |
| --- | --- |
| Facts about single services | 0 of 675 |
| Company and function facts of the test set | 98 of 98 |
| Unit facts of the test set | 32 of 36 |
| Team facts of the test set | 82 of 106 |

The team facts left out are mostly error codes, feature flags, and past incidents, which searches find by name. A first wording, "holds for everything in its scope", marked only 24 of 53 team facts, so the description asks which questions the fact answers.

**Does search improve with those marks?** Right fact in the top five, of 53. Both sets of marks gave the same numbers:

| | Crowd 1 | Crowd 2 | Crowd 3 |
| --- | --- | --- | --- |
| Without marks | 41 | 43 | 42 |
| With the agents' marks | 52 | 51 | 51 |
| And 1% of service facts marked by mistake | 49.8 | 48.2 | 48.5 |

The first place never changed, and 300 questions about one named service kept their fact first. On the small test set nothing changed.

`punkd` on PostgreSQL gave the same 41 and 52 for crowd 1 with exact search. A search took 13 ms instead of 11. With the default settings, a team of this size (2,530 facts) is just past the 2,500 up to which searches are exact, and the approximate index returned the right fact for only 33 without marks and 51 with them. That loss is a separate problem, not addressed here.

## Rationale & Trade-offs

- **Pros**:
  - One search finds almost every general rule in a crowded team. This was measured with `embeddinggemma` only. With any model, a marked fact below the similarity floor is still left out.
  - It can't hide the best match, and changes nothing until facts are marked.
- **Cons / Trade-offs**:
  - **It depends on agents marking facts.** Wrong marks wear the gain down: in a simulation with 10% of service facts marked, it was nearly gone.
  - Up to half of the places go to general facts, also when the question is about one service. Its second-best matches move down.
  - Facts stored earlier are not marked.
  - The crowds are invented and name their services clearly. Real facts may be harder to judge, and agents marked them in batches rather than while working.

## Alternatives Considered

- **Mark facts about one service instead**: existing facts would all count as general, and with 90% of service facts marked the right fact was in the top five for only 42 to 44 of 53.
- **A higher weight for marked facts**: would need tuning for each model, and could push the best match off the first place.
- **A large reranking model**: `bge-reranker-v2-m3` took over 9 seconds per search on two CPU cores, so it was not scored.
- **A new scope below the team for services**: a larger change to the hierarchy, and every fact would need the right one.

## References

- [`internal/service/service.go`](../../internal/service/service.go) (`SearchFacts`, `keepPlaces`), [`migrations/007_scope_wide.sql`](../../migrations/007_scope_wide.sql)
