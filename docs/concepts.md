# Concepts

A **fact** is one self-contained piece of knowledge, such as "Checkout service requires pgxpool max 20 connections per pod". Agents store facts as they learn them, and later sessions find them by meaning. This page explains who sees which facts, and how they are ranked.

## Org hierarchy

A **company** contains **units**, and each **team** belongs to one unit. A **function** (engineering, product, ops) cuts across units. An agent always acts *as* someone in this hierarchy: its **caller context** names a company and usually a team and function.

![Matrix organization hierarchy and weighted upward search cascade](diagrams/matrix-hierarchy.excalidraw)

## Scopes

Every fact lives in exactly one scope: one team, one unit, one function, or the whole company. The scope decides whose searches return it by default:

| Stored in | Returned by default to |
| --- | --- |
| `team` checkout | callers acting as checkout. Sibling teams such as refunds don't get it in their searches. |
| `unit` payments | every team in payments |
| `function` engineering | every caller whose context names engineering |
| `company` | everyone in the company |

> [!NOTE]
> Scopes organise retrieval; they are not access control. Any caller can name any team (for example by passing `team: "checkout"`) and read its facts. See [Who can do what](run-punkd.md#who-can-do-what).

## Ranking

A search looks at every scope on the caller's path (their team, its unit, their function, the company) and ranks results by:

$$
\text{score} = \text{similarity} \times w_{\text{scope}} \times w_{\text{verification}}
$$

Default scope weights are team `1.00`, unit `0.90`, function `0.85`, company `0.78`. So when two facts are equally relevant, the closer one wins, but a company fact that matches much better still beats a weak team match:

| Fact (both verified) | Similarity | Weight | Score |
| --- | --- | --- | --- |
| team: "checkout uses blue buttons on receipts" | 0.30 | 1.00 | 0.30 |
| company: "postmortem template lives in Notion" | 0.95 | 0.78 | **0.74** |

The verification weight is `1.00` for a fact someone has [verified](#sources-and-verification), and `0.95` for one nobody has.

> [!TIP]
> The `0.95` unverified weight is smaller than any step between default scope weights ($0.95 \times 1.00 > 0.90$, $0.95 \times 0.90 > 0.85$, $0.95 \times 0.85 > 0.78$), so it settles close calls without putting a unit fact above an equally similar team fact. It never drops a fact for being unverified: `min_similarity` applies to the similarity alone. See [Search and ranking](architecture-search.md) for the deep dive.

When the results fill the limit, every second place goes to facts [marked as general](guide.md#mark-general-facts) while there are any, whatever their score. Otherwise, in a team with thousands of facts, those about single services hide the general rules.

## Sources and verification

A fact can cite up to 10 **sources**, the evidence it is based on: a file in a Git repository at a given commit, or a URL. They are optional, and fixed once the fact is stored.

Every fact starts **unverified**, with or without sources. An agent or person who checks one and finds it still holds can **verify** it, which records who checked, when, and optionally the commits they checked. `punk verify` helps by comparing each cited file with your local clone.

Sources and verifications are claims by whoever wrote them. `punkd` never opens a source or checks a verification. See [Cite and verify](guide.md#cite-and-verify).

## Fact lifecycle

A unit, function, or company fact stored with a [member key](run-punkd.md#who-can-do-what) starts as **proposed**, and becomes `active` when a maintainer [approves it](run-punkd.md#review-wider-facts). Any other fact is `active` at once.

Facts are `active` until they are **superseded** by a newer fact, **archived**, or pass their **expiry** (`ttl_hours`). Only active, unexpired facts show up in searches and listings; the others stay in the store, and reading a fact by its ID shows every version of it.

`punkd` also records the last day each fact was **used**, which means that it was among the first three results of a search. It doesn't record who searched, or for what. [`punk attention`](cli.md#attention) uses it to list facts to verify or archive.

For the full write pipeline, deduplication thresholds, atomic supersede rules, and `punk pull` sync hashing, see [Fact lifecycle and sync](architecture-lifecycle.md).

## Embeddings

Each fact is stored with the embedding model that indexed it. Searches only compare facts embedded by the model `punkd` is running now, so switching models hides older facts until they are re-stored.

See [Embedding providers](embeddings.md) for how to choose one.
