# ADR-0028: History with a Fact Read by ID

- **Status**: Accepted (amends [ADR-0016](0016-provenance-in-mcp-result-text.md))
- **Date**: 2026-12-28

## Context

A replaced fact is kept, and names its replacement in `superseded_by`. That link could only be followed forward, one `get_fact` call at a time. From the current fact, nothing led back to what it had replaced, so nobody could see that a limit used to be different, when it changed, or who changed it.

## Decision

1. **Reading a fact by ID also returns its history**: every fact in its chain of replacements, oldest first, itself included. This applies to `get_fact`, `GET /api/v1/facts/{id}`, and `punk get`. A fact that neither replaced another nor was replaced has none.
2. **A version is short**: ID, status, content, dates, and author. Its ID leads to the rest. Content over 500 characters is cut and marked `content_truncated`, in structured output too.
3. **At most 50 versions are returned.** A longer history keeps the current version and those nearest to the fact, and `history_omitted` counts the rest, which came before the first one listed or between the last two. Reading a version at the edge shows the ones around it.
4. **Only real replacements count.** A proposed fact joins the chain when it is approved, and a rejected one never does.
5. **No schema change.** The store walks `superseded_by` both ways in one snapshot, using the index from migration 002, so facts replaced before this release have a history too.

## Rationale & Trade-offs

- **Pros**: One call answers "what was this before, and who changed it". Searches and listings don't grow.
- **Cons / Trade-offs**:
  - `get_fact` returns more text for a replaced fact, up to 50 versions of 500 characters. Without the limits, a long chain could pass the 4 MB that the REST client reads, and the fact itself could no longer be fetched.
  - `created_at` is when a version was stored. One that waited for review took effect later, at its `reviewed_at`, which only the full fact shows.

## Alternatives Considered

- **A separate `/history` endpoint and tool**: keeps `get_fact` as it was, but agents would need to know about it and make a second call, and a new `punk-mcp` would fail against an older `punkd`.
- **Returning full facts**: repeats sources, metadata, and verification for every version, which few readers need.
- **Searching as of a past date**: needs the time each version stopped being current, and changes to search. Left for later.

## References

- [`internal/domain/history.go`](../../internal/domain/history.go)
- [ADR-0006: Fact Lifecycle](0006-fact-lifecycle-dedup-supersede-and-ttl.md)
- [ADR-0021: Team Keys and Fact Review](0021-team-keys-and-fact-review.md)
