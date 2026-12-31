# ADR-0037: Give a Fact Its Missing Summary

- **Status**: Accepted (amends [ADR-0036](0036-titles-for-facts.md))
- **Date**: 2026-12-31

## Context

New facts get a short title as their `summary` ([ADR-0036](0036-titles-for-facts.md)), but most older ones have none, so `/facts` shows the cut-off start of a sentence for them. The only way to add one was to store the fact again as a replacement. That gives it a new ID and date, drops its verification, and marks it as correcting an older fact, which it doesn't.

## Decision

1. **`POST /api/v1/facts/{id}/summary` and the MCP tool `set_summary` add a summary to an active fact that has none.** Nothing else about the fact changes.
2. **It works once.** A fact with a summary is a conflict, so nobody can quietly reword what others rely on. The content still can't be edited.
3. **Whoever may archive the fact may do it.** The check for secrets applies, and over MCP the length limit of `store_fact`. A proposed fact gets none until it is approved, so a maintainer reviews what they see.
4. **The fact records when its summary was added, and with which key**, as it does for a review. Otherwise readers would take the title for its author's words.

![A long fact at /facts after it got a summary](0037-added-summary.png)

![The details of a fact, with who added its title](0037-who-added-it.png)

## Rationale & Trade-offs

- **Pros**: IDs, dates, and verifications survive. The content alone is embedded, so search is unaffected.
- **Cons / Trade-offs**:
  - One more tool for each agent to read about.
  - A poor title can only be corrected by replacing the fact.

## Alternatives Considered

- **Replacing the facts**: see the context.
- **A setting of `verify_fact`**: it would claim a check that nobody made.
- **Letting anyone edit summaries**: needs a history of its own to stay trustworthy.

## References

- [`internal/service/service.go`](../../internal/service/service.go), [`internal/store/store.go`](../../internal/store/store.go), [`internal/mcpserver/server.go`](../../internal/mcpserver/server.go)
