# ADR-0030: Smaller Fact Lists over MCP

- **Status**: Accepted (amends [ADR-0027](0027-smaller-search-results-over-mcp.md))
- **Date**: 2026-12-30

## Context

ADR-0027 made the structured output of `search_facts` small, because some clients give the model that output instead of the text. It left `list_facts` complete, since that change was about searches. The same clients pay more for a list than for a search: it returns 50 facts by default and up to 200, where a search returns 10 by default.

## Decision

1. **The structured output of `list_facts` has the same form for each fact as `search_facts`**: the first 500 characters of the content, marked `content_truncated: true` if there is more, and only the fields an agent needs to pick and judge a fact. ADR-0027 lists them.
2. **The status is left out here too.** `list_facts` returns only active facts.
3. **`get_fact`, `store_fact`, `verify_fact`, and REST stay complete**, so `punk list` and `punk export` do too.

## Measurements

Bytes of structured JSON for a list of 50 made-up facts, each with a tag, an author, an agent, a session, and one source:

| Content of each fact | Before | After | Saved |
| --- | --- | --- | --- |
| 87 characters, the average in the [retrieval test set](0018-retrieval-test-set.md) | 36,463 | 22,516 | 38% |
| 500 characters | 57,110 | 43,166 | 24% |
| 2,000 characters | 132,112 | 44,418 | 66% |
| 4,000 characters | 232,109 | 44,417 | 81% |

## Rationale & Trade-offs

- **Pros**:
  - Listing a scope costs an agent less, and a few long facts can't fill its context.
  - An agent sees the same fields for a fact however it found it.
- **Cons / Trade-offs**:
  - Reading several long facts in full takes one `get_fact` call each.
  - An MCP client that reads a removed field from a list has to call `get_fact`, or use REST.
  - Clients that show the text see no change, since it was already cut.

## Alternatives Considered

- **A lower default `limit`**: saves more, but hides facts from an agent that expects the whole list. An agent can already ask for fewer.
- **An option to get full content**: one more argument for every agent to read about, when `get_fact` and REST already return everything.

## References

- [`internal/mcpserver/server.go`](../../internal/mcpserver/server.go) (`briefFactDTO`), [`internal/mcpserver/format.go`](../../internal/mcpserver/format.go) (`cutContent`)
