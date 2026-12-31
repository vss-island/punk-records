# ADR-0035: A Page That Shows Facts as a Tree

- **Status**: Accepted (amends [ADR-0034](0034-invites-and-key-pages.md))
- **Date**: 2026-12-31

## Context

Facts can be searched and listed, but only by an agent or in a terminal, and one scope at a time. Nobody can see at a glance what a company has stored and where.

## Decision

1. **`punkd` serves a third page, `/facts`**, which draws the facts of a company as a tree and shows one of them in full. It only reads. Any key opens it, since everyone in a company may read all its facts ([ADR-0021](0021-team-keys-and-fact-review.md)).
2. **The branches are the company, its units and functions, their teams, and then the first tag of each fact.** A topic with more than 24 facts branches again by the second tag, unless that would make only one branch. The other choice is the repository of the first file among a fact's sources. Nothing new is stored for this.
3. **`GET /api/v1/facts/tree` returns the organization and a short form of every active fact in one answer**: up to 200 characters of content, and what the page groups and filters by. The page reads a fact by ID when someone opens it.
4. **Search in the page matches words, on the server**, in the whole content and the tags. It isn't the search that agents use, because a tree has to show every match rather than the best ones.
5. **The page follows the rules of the pages for keys**: the key stays in its memory, it runs only `punkd`'s own files, and text from the API is never put into HTML. Unlike those, it works without `PUNK_API_KEY`, and then asks for no key.
6. **All pages use the lagoon colors and the fonts of the docs site.** The two fonts are served by `punkd`, so no page loads anything from elsewhere.

## Rationale & Trade-offs

- **Pros**: No new dependency, build step, setting, or table, and it works with every store.
- **Cons / Trade-offs**:
  - A fact is in one place only, so its topic depends on which tag its author wrote first. Its other tags are found by search.
  - One request reads every active and superseded fact of the company, with up to two queries for each scope. 3,000 active and 500 superseded facts in 40 teams made an answer of 1.1 MB, in 160 ms with PostgreSQL and 130 ms with Redis on the same machine. That includes about 90 ms of processor time in `punkd`, so a server with a tenth of a processor needs about a second, and a database elsewhere adds up to two round trips for each scope. A search costs the same. A company with tens of thousands of facts will want a tree that loads branch by branch.
  - A fact isn't marked as replacing an older one if that one has expired since.
  - The fonts add 90 KB to `punkd`.

## Alternatives Considered

- **Every tag as a branch**: shows a fact several times, and the counts no longer add up.
- **The existing listing, page by page**: at least one request for each scope, with whole facts.
- **Counts first, and facts when a branch opens**: less to load, but filters and search would each need the server to count again. Worth it once a tree is too large for one answer.
- **Archiving and verifying from the page**: left for later. Verifying means checking the sources, which a page can't do.

## References

- [`internal/api/web/facts.js`](../../internal/api/web/facts.js), [`internal/service/tree.go`](../../internal/service/tree.go), [`internal/domain/tree.go`](../../internal/domain/tree.go)
