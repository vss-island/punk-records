# ADR-0038: A Calmer Tree of Facts

- **Status**: Accepted (amends [ADR-0035](0035-facts-tree-page.md) and [ADR-0036](0036-titles-for-facts.md))
- **Date**: 2026-12-31

## Context

With 55 facts in one team, the `/facts` page ([ADR-0035](0035-facts-tree-page.md)) opened on three boxes in a row, company, unit, and team, that all said "55 facts". The topics came one click later. Each branch was drawn beside the middle of what was in it, so it moved away when someone clicked it, and thick lines drew more attention than the facts.

## Decision

1. **The tree starts at the first branch with something to choose.** Scopes above it that hold only one other scope are named in small text in that branch.
2. **What is in a branch starts beside it and goes down.** A branch stays where it is when it opens or closes, and what moves slides to its new place, unless the system asks for less motion.
3. **A closed branch has a dot for each of its facts**, at most 40, filled if the fact is verified. This replaces the thickness of the lines. A topic with only one fact is open from the start.
4. **The first 8 characters of an ID show when someone points at a fact**, no longer on every line. An open fact always shows them.
5. **A phone keeps the list with steps**, with numbers instead of dots.

![The first view, with closed topics](0038-first-view.png)

![The same open fact before and after](0038-before-after.png)

![The tree on a phone](0038-phone.png)

## Rationale & Trade-offs

- **Pros**: The first view says what the facts are about, and shows at a glance where most are and which are verified. Nothing changes in the API.
- **Cons / Trade-offs**:
  - Columns have no headings any more. A unit, team, or function says what it is below its name.
  - A long topic that is open pushes the next ones far down.
  - In a narrow window, a tree with units, teams, and second tags has to be scrolled sideways.

## Alternatives Considered

- **Opening every topic at first**: too much to read at once with 55 facts.
- **A plain list with steps on every screen**: simpler, but a tree beside its facts shows more at a glance on a wide screen.

## References

- [`internal/api/web/facts.js`](../../internal/api/web/facts.js), [`internal/api/web/facts.css`](../../internal/api/web/facts.css)
