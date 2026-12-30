# ADR-0032: Facts That Need Attention

- **Status**: Accepted
- **Date**: 2026-12-30

## Context

Facts go stale quietly. Nobody sees which ones agents rely on without anyone having checked them, which ones nobody needs any more, or which ones are about to disappear. Since [ADR-0031](0031-last-use-of-facts.md), `punkd` knows the last day each fact was used, so it can tell.

## Decision

1. **`punk attention` and `GET /api/v1/facts/attention` list the active facts of one scope that someone should look at**, grouped by reason. The scope is chosen as for `punk list`.
2. **There are three reasons**, and a fact can have more than one:

   | Reason | Which facts | Order |
   | --- | --- | --- |
   | `unverified` | Used in the last 30 days, and never verified | Last used most recently |
   | `unused` | Not stored, approved, used, or verified in the last 90 days | Unused for longest |
   | `expiring` | Expire within 14 days, and were stored to last at least 30 days | Expire soonest |

3. **No fact counts as unused until uses have been recorded for 90 days.** The answer says since when they are recorded.
4. **It only lists.** Nothing is archived, and nobody is notified. People act with the commands that exist: verify, archive, or store a replacement.
5. **Anyone in the company may read it**, as with any listing ([ADR-0021](0021-team-keys-and-fact-review.md)). Who may verify or archive a fact doesn't change. Proposed facts aren't in it, since `punk review` lists them.
6. **The days are fixed**, and the same for every scope.
7. **The service works out the list from all active facts of the scope**, in the same code for every store.

## Rationale & Trade-offs

- **Pros**: Each reason leads to something to do, and the first facts listed are those where doing it matters most. The rules live in one function, without a query for each store.
- **Cons / Trade-offs**:
  - A request reads every fact of the scope. With 2,500 short facts, that took about 25 ms on PostgreSQL 17 and 30 ms on Redis 8.2.0, on the machine of ADR-0031.
  - Rules for rare events look unused. Verifying one takes it off the list for 90 days.
  - On a Tortoise branch other than `main` no use is recorded, so nothing there shows up as unused. Facts that were used on `main` before the branch was made can still show up as unverified.

## Alternatives Considered

- **Archive unused facts automatically**: loses the rare but important ones, without anyone deciding so.
- **An MCP tool**: every agent would pay tokens for its description in each session, for something done once in a while. Agents with a shell can run `punk`.
- **List every unverified fact**: most facts were never verified, so the list would be as long as `punk list`.
- **Settings for the days**: nobody has asked for others yet, and they can be added without breaking anything.

## References

- [`internal/domain/attention.go`](../../internal/domain/attention.go), [`internal/service/attention.go`](../../internal/service/attention.go)
