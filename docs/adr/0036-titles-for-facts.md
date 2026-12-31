# ADR-0036: A Title for Every New Fact

- **Status**: Accepted (amends [ADR-0035](0035-facts-tree-page.md))
- **Date**: 2026-12-31

## Context

The `/facts` page ([ADR-0035](0035-facts-tree-page.md)) labeled each fact with its first sentence, and showed all of an open fact at once. That was too much to read at a glance: agents write long first sentences, so most labels were two cut-off lines. A fact can have a `summary`, but it was optional, and most facts had none.

## Decision

1. **The MCP tool `store_fact` requires `summary`**, described as a title of at most eight words. The server instructions ask for it too. The length is not enforced.
2. **REST, `punk store`, and imports still take facts without a summary**, so scripts and exports keep working.
3. **The tree shows one line for each fact**: its summary, or the start of its first sentence if it has none, and the first 8 characters of its ID, if the window is wide enough for both. `GET /api/v1/facts/tree` returns the summary, and its `q` matches the summary and ID too.
4. **An open fact starts with its summary and first sentence.** The rest of the text, and everything about the fact, are folded away. Whether it is verified always shows.

![An open fact with everything unfolded](0036-open-fact.png)

![The tree on a phone](0036-phone.png)

## Rationale & Trade-offs

- **Pros**: Labels short enough to scan, with nothing new to store.
- **Cons / Trade-offs**:
  - A client that calls `store_fact` without `summary` gets an error that names the field.
  - The summary is embedded together with the content, so titles change search and near-duplicate scores a little. This wasn't measured.
  - Facts stored before this keep their long labels.

## Alternatives Considered

- **Only asking for a summary**: agents already could give one, and most didn't.
- **Making a title from the content**: cutting a sentence short often drops what the fact is about, and `punkd` has no language model to write one.

## References

- [`internal/mcpserver/server.go`](../../internal/mcpserver/server.go), [`internal/domain/tree.go`](../../internal/domain/tree.go), [`internal/api/web/facts.js`](../../internal/api/web/facts.js)
