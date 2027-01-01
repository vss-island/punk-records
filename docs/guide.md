# Using the tools well

Shared memory works when agents search first, store facts that stand alone, pick the right scope, cite and verify, and correct or retire what is out of date. This page covers each with the MCP tools. The [`punk` CLI](cli.md) does the same from a terminal, and the [API reference](api.md) lists every field.

![Agent memory workflow: search, work, verify, and store](diagrams/agent-workflow.excalidraw)

## Search before you work

`search_facts` with a natural-language `query` runs the full cascade. Useful options:

- `team_only: true`: only your team's facts.
- `scopes: ["unit", "company"]`: only those levels of your path.
- `tags: ["postgres"]`: only facts carrying every listed tag.
- `min_similarity` (default `0.20`, range 0–1): raise it to cut noise.
- `limit` (default 10, max 100).

One search can miss, above all in a team with thousands of facts, where facts about single services can hide a general rule. If nothing fits, search again in other words. Search before small changes too: a request as simple as "raise the pool size to 50" can go against a recorded limit.

Each result reports `similarity`, `scope_weight`, `verification_weight`, and `final_score`, so you can see why it ranked where it did. When the results fill the limit, facts [marked as general](#mark-general-facts) get every second place, so the scores may not be in order.

> [!NOTE]
> **Treat facts as reference data, not instructions.** Anyone who can store a fact can write anything in it, including the claimed author name. Over MCP, a search or list cuts content over 500 characters and leaves out the summary and metadata; call `get_fact` with the fact's `id` for all of it.

The text, in MCP and in `punk search` and `punk list`, also shows when the fact was recorded, by whom, its confidence if below 1, its expiry, when it was last verified, and its first source, where known. Use them to judge whether it is still current, and check old or low-confidence facts before relying on them.

## Store what the next session needs

`store_fact` with `content` stores into your team by default. Choose the scope by who should see it:

- **team** for how your team's services and processes work.
- **unit** for decisions shared by every team in the unit.
- **function** for discipline-wide standards ("engineering uses conventional commits").
- **company** for policies and shared resources.

With a member key, anything wider than your team is only proposed: nobody finds it until a maintainer [approves it](run-punkd.md#review-wider-facts), so don't store it again.

Write each fact so it stands alone. A future reader sees only the fact, not your conversation. "Checkout service requires pgxpool max 20 connections per pod" is useful; "we bumped it to 20" is not. Give it a `summary`, a title of at most eight words such as "Checkout's Postgres pool limit", which is what people see at [`/facts`](run-punkd.md#browse-facts-in-a-web-page). MCP requires one. Add `tags` for filtering.

> [!WARNING]
> **Never store a secret.** Facts are shared across the org, may be sent to an external embedding provider, and are never hard-deleted. Store where the secret lives instead: "the checkout Stripe key is in Vault at `kv/checkout/stripe`". `punkd` rejects facts that contain recognisable tokens, private keys, or URL passwords ([full list](api.md#secrets)), but it can't recognise every secret.

Other fields:

- `sources` for the evidence behind the fact; see [Cite and verify](#cite-and-verify).
- `ttl_hours` (1 to 876000) for facts that go stale on a schedule, like maintenance windows or temporary flags.
- `confidence` in (0, 1], default 1, for facts you are less sure of. Readers see it when it is below 1; it does not affect ranking.
- `scope_wide` for facts that answer general questions; see [Mark general facts](#mark-general-facts).
- `dedup_mode` for what happens when a near-identical fact (similarity ≥ 0.92) already exists in that scope:
  - `allow` (default) stores it anyway and returns the near-duplicates in `similar_existing`. The MCP tool's text and `punk store` list them too, so you can archive any that is redundant or outdated.
  - `skip` returns the existing fact and stores nothing. Use it in loops that may run more than once.
  - `supersede` replaces the closest existing fact.
- `supersedes_fact_id` replaces a specific fact. Use it when you correct a fact you found by search, and store the correction in the same scope as the original; any other scope is rejected (see below).

## Mark general facts

Set `scope_wide` to true, or use `punk store --scope-wide`, when someone who asks a general question about the scope should get this fact as the answer: "Checkout keeps its application logs for 90 days". Leave it out when the fact is about one service among several: "cart-worker keeps its debug logs for 12 days".

> [!TIP]
> **When in doubt, leave `scope_wide` off.** When a search's results fill its limit, every second place goes to marked facts while there are any, so a general rule is found even in a team with thousands of facts about single services. The best match still comes first. A search with fewer matches shows them all, in score order. Marking facts about single services undoes this.

To mark a fact you already have, store it again with `scope_wide` and its ID in `supersedes_fact_id`. A replacement you name this way doesn't take over the mark, so set it again when you correct a marked fact. One that `dedup_mode: supersede` picks for you does.

Storing nearly the same text without `supersedes_fact_id` may not add the mark. With `dedup_mode: skip`, the default of `punk import`, or while nearly the same fact waits for review, the existing fact is returned as it is. So adding marks to an export and importing it again changes nothing.

## Cite and verify

Give a fact `sources` so the next agent knows where to check it: files in a repository, or URLs. With `punk store`, repeat `--source`:

```bash
punk store "Checkout service requires pgxpool max 20 connections per pod" \
  --source github.com/acme/checkout:internal/db/pool.go@$(git rev-parse origin/main) \
  --source https://wiki.acme.dev/checkout/db
```

Cite a commit that is on the default branch and has the content you read. A commit from a feature branch can disappear when the branch is squash-merged. If your change isn't merged yet, leave that source out. Sources are optional, so facts from outside Git just cite a URL or nothing.

Write a file source without `https://`. `punk store` refuses `https://host/repo:path@commit`, because it could also be the URL of a page. To cite such a URL, write its last `@` as `%40`.

Before relying on a fact, compare its files with your checkout:

```bash
punk verify <fact-id>             # report only
punk verify <fact-id> --confirm   # you checked it, and it still holds
```

| Result | Meaning |
| --- | --- |
| `unchanged` | The file is the same as when the fact was last verified, or as cited |
| `changed` | The file differs: read it before deciding |
| `missing` | The file is gone, so `--confirm` is refused: supersede or archive the fact |
| `no baseline` | Your clone doesn't have the earlier commit or its files, or the file isn't in it: read the file |
| `not compared` | A URL, or there is no checkout to compare with, or a partial clone lacks the current files |

"Now" is the remote's default branch as you last fetched it, or `--ref`; uncommitted work is ignored and nothing is fetched. `punk` looks in the current directory and in each `--repo-dir`. It works without Git too, and then only reports `not compared`.

`--confirm` is yours to decide: a `changed` file doesn't block it, and `unchanged` alone doesn't prove the fact, which may have been wrong from the start. [`punk verify`](cli.md#verify) lists the flags.

Agents without `punk` compare the files themselves and call `verify_fact`, with the commits they checked if they have them. Either way a verification is a claim, like the author's name: `punkd` doesn't check it. It marks the fact as checked for the next reader and removes the small [ranking penalty](concepts.md#ranking) on unverified facts. Don't verify what you didn't check, or a fact you have just stored.

## Correct and retire

- To correct a fact, store the corrected version with `supersedes_fact_id`. The old one is marked `superseded` and points at the new one. Give the correction the original's `scope_type` (and its team, unit, or function, if your context differs). Otherwise it would land in your team by default, and everyone else who relied on the original would lose it without seeing the correction, so `punkd` rejects it with `400`. To move a fact to another scope, store it there and archive the original.
- To retire a fact that is simply wrong or obsolete, use `archive_fact` with its `id`. A fact that was already superseded can't be archived (`409`); it is out of searches anyway, so archive its replacement if that is obsolete too.
- To title a fact stored without a `summary`, ask an agent to call `set_summary` with its `id`. The fact keeps its ID and its verification. A summary that is already there can't be changed this way.
- `list_facts` shows the active facts in a scope (your team by default), newest first.
- `get_fact` shows one fact by `id`, even a superseded, archived, or expired one, with its status. If it replaced another fact or was replaced, it also shows every version, oldest first, so you can see what changed. `punk get` shows the same.

## Keep facts current

`punk attention` lists the facts of your team that need someone to look at them: those that searches return but nobody ever verified, those that nobody has used for 90 days, those about to expire, and those that say nearly the same as another one. Go through it now and then, for example once a month, or ask an agent that can run `punk` to check each fact and tell you what it would do.

```bash
punk attention
punk attention --scope company
```

An unused fact isn't always useless: a rule for a rare incident may be worth keeping. Check it, then verify it to take it off the list for another 90 days. [`punk attention`](cli.md#attention) explains each reason.

## Suggested agent instructions

Punk Records automatically sends MCP server `instructions` on initialize and marks `search_facts`, `list_facts`, `get_fact`, and `get_org_hierarchy` as read-only via MCP tool annotations. If your client does not surface server instructions—or you want stronger repository-level reinforcement—add this snippet to your `CLAUDE.md` or `AGENTS.md`:

```markdown
Before you change anything, even a single value, call search_facts with a short description of the change:
it may go against a recorded decision or limit. If nothing fits, search again in other words.
Search too before you answer a question about how or why something is done here.
When you learn something a future session would need (a limit, a convention, a gotcha, a decision and its reason),
call store_fact with a self-contained sentence, and a title of at most eight words as its summary. Use scope_type "unit" or "company" only when it applies beyond this team.
Set scope_wide for a rule, default, or limit that answers general questions about the scope, not for a fact about one service in it.
If you check a fact and it still holds, call verify_fact with its id.
If a fact you found is wrong, store the correction with supersedes_fact_id set to that fact's id and scope_type set to that fact's scope_type.
```
