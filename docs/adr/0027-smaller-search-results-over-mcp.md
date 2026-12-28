# ADR-0027: Smaller Search Results over MCP

- **Status**: Accepted (amends [ADR-0016](0016-provenance-in-mcp-result-text.md))
- **Date**: 2026-12-28

## Context

An MCP search returns text and structured output. ADR-0016 cut long content in the text and kept the structured output complete, on the understanding that many clients show the model only the text. Some do the opposite. A [survey of client source code](https://olaservo-sandyland.static.hf.space/mcp/structured-content/client-survey.md) from June 2026 found that Codex and VS Code with Copilot Chat give the model the structured output and drop the text, while Gemini CLI does the reverse. For the first two, the limit in the text saves nothing.

Two things make that output large: the content of long facts, and fields an agent has no use for in a search, such as the embedding model and four organization IDs. Facts are usually short (87 characters on average in the [retrieval test set](0018-retrieval-test-set.md)), so the second matters more in most searches.

## Decision

1. **The structured output of `search_facts` has the first 500 characters of each fact**, the same limit as the text. `content_truncated: true` marks a fact that has more.
2. **It has only the fields an agent needs to pick and judge a fact**: ID, scope, content, tags, author, key, agent, confidence, `scope_wide`, creation, expiry, sources, last verification and its commits, and the scores. The summary, metadata, status (always active in a search), session, embedding model and dimension, update time, review, verifier, the ID of the fact it replaced, and organization IDs are left out.
3. **`get_fact` returns everything**, and so do `list_facts`, `store_fact`, and REST search, which programs use.
4. **`limit` stays the only size setting.** It bounds the number of results, and the cut bounds the content of each one.

## Measurements

Bytes of structured JSON for ten results, each with a tag, an author, an agent, a session, and one source:

| Content of each fact | Before | After | Saved |
| --- | --- | --- | --- |
| Ten facts of the test set | 8,730 | 5,870 | 33% |
| 500 characters | 12,694 | 9,834 | 23% |
| 2,000 characters | 27,694 | 10,084 | 64% |
| 4,000 characters | 47,694 | 10,084 | 79% |

## Rationale & Trade-offs

- **Pros**:
  - Every search costs less in clients that pass on the structured output, and one long fact can't crowd out the rest of an agent's context.
  - Both halves of a search result now cut content at the same place.
- **Cons / Trade-offs**:
  - Reading a long fact in full takes a second call in every client.
  - An MCP client that reads a removed field from a search has to call `get_fact`, or use REST.
  - It is not a hard limit: tags and names have no maximum length, so unusual facts can still be large.
  - Clients that show the text see no change.

## Alternatives Considered

- **Cut only the content**: keeps every field, but saves nothing on facts under 500 characters, which are most of them.
- **A token or character budget for the whole result**, as in Hindsight's `max_tokens`: gives a firm limit, but has to drop results to meet it, and the right fact is not always first. Tokens also differ between models. `limit` already lets an agent ask for less.
- **Leave out the structured output**: the smallest result, but clients that validate results against the tool's output schema need it.
- **Shrink `list_facts` in the same way**: the same saving is possible there. Left out because this change is about searches.

## References

- [`internal/mcpserver/server.go`](../../internal/mcpserver/server.go) (`searchFactDTO`), [`internal/mcpserver/format.go`](../../internal/mcpserver/format.go) (`cutContent`)
