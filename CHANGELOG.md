# Changelog

Each release has a section here, headed by its tag. [The release workflow](https://github.com/vss-island/punk-records/blob/main/.github/workflows/release-binaries.yml) copies that section into the GitHub Release, so links must be absolute.

## v0.11.0

There is no v0.10.1; its fix is in this release.

### Added

- **See facts at `/facts` in columns.** Choose **Columns** beside **Tree** to go from scope to topic to fact, and read the fact beside them. The page remembers the view in the browser. In both views, the arrow keys go from fact to fact, and `/` goes to the search.
- **Stay signed in to `/facts` for a week.** Tick **Keep me signed in for a week** when you enter your key. The sign-in only reads facts, and ends when you sign out, when the key is revoked, or when `PUNK_API_KEY` changes. `/keys` still asks for the key each time. See [ADR-0040](https://github.com/vss-island/punk-records/blob/main/docs/adr/0040-stay-signed-in-to-facts.md).
- **Password managers can fill in the key** at `/facts` and `/keys`.
- **A public demo of the facts page**, with a copy of the facts that our own agents stored: [vsslog.dev/punk-records/demo](https://vsslog.dev/punk-records/demo/).

### Changed

- **The tree at `/facts` shows more at a glance.** Point at a dot beside a closed branch to see which fact it is, and click it to open the fact. A bar on each branch shows how much of it is verified, a fact that expires within 14 days has an amber ring, and words you search for are marked. **Expand all** and **Collapse all** open and close every branch. An open fact shows its tags and sources right away, and its panel can be made wider.

### Fixed

- **`punk export` no longer loses facts when others change while it runs.** In a scope of 200 facts or more, a fact that was archived or replaced during the export could cost the file another fact, or the replacement. `punk export` now reads such a scope until two listings in a row are the same, and fails if the facts keep changing. The file has the facts that were current at one moment during the export; it can lack later changes. If you made a backup of a large scope while facts were being archived or replaced, make a new one. See [the CLI reference](https://vss-island.github.io/punk-records/cli#import-and-export).

### Upgrading from v0.10.0

- The database doesn't change. Staying signed in needs `https://`, except on `localhost`.

## v0.10.0

### Added

- **Keep a local copy of your facts, and see what changed since.** `punk pull` copies the active facts of your company to a file. Run it again, and it reads only the scopes in which something changed, and lists the facts that were replaced, archived, expired, added, or given a title. `punk pull --check` only reports, and exits with `1` if the copy is out of date. See [the CLI reference](https://vss-island.github.io/punk-records/cli#pull) and [ADR-0039](https://github.com/vss-island/punk-records/blob/main/docs/adr/0039-detect-changed-facts.md).
- **Two REST calls for clients with a copy of their own.** `GET /api/v1/facts/versions` returns a version for each scope and one for the whole company, which is also an `ETag`. `POST /api/v1/facts/check` says which of up to 500 facts are still current, and what replaced the others.

### Upgrading from v0.9.0

- `punk pull` needs both `punk` and `punkd` from this release. The database doesn't change.

## v0.9.1

### Changed

- **The tree at `/facts` is easier to follow.** It starts at the first place where there is something to choose, so a company with one team opens on its topics. A branch stays where it is when you open it, and what is in it goes down beside it. Each closed branch has a dot for each of its facts, filled if the fact is verified, and a topic with one fact shows it right away. The lines are thin, and an ID shows only when you point at a fact or open it. **Esc** closes an open fact. See [ADR-0038](https://github.com/vss-island/punk-records/blob/main/docs/adr/0038-calmer-facts-tree.md).

## v0.9.0

There is no v0.8.1; its changes are in this release.

### Added

- **Facts stored without a summary can get one**, with the MCP tool `set_summary` or `POST /api/v1/facts/{id}/summary`. The fact keeps its ID, its date, and its verification, and shows when the summary was added and with which key. A summary that is already there can't be changed. See [ADR-0037](https://github.com/vss-island/punk-records/blob/main/docs/adr/0037-set-a-missing-summary.md).

### Changed

- **Agents must give each new fact a short title.** The MCP tool `store_fact` now requires `summary`, and asks for at most eight words. A blank one, or one over 100 characters, is refused. REST and `punk store` still take facts without one.
- **`/facts` shows much less at once.** Each fact in the tree is one line: its summary and a short ID. An open fact starts with its summary and first sentence, and the rest is behind **Show more** and **Details**, where a button copies the full ID. Filters that no fact matches are left out. A fact without a summary shows the start of its first sentence.
- **The summary is no longer part of what is embedded**, so the same fact under another title is still found to be a duplicate. Agents' searches match the content only. See [ADR-0036](https://github.com/vss-island/punk-records/blob/main/docs/adr/0036-titles-for-facts.md).
- **Find a fact at `/facts` by its summary or the start of its ID** too. `GET /api/v1/facts/tree` returns the `summary`.
- **Facts are easier to read at `/facts`.** An open fact leads with its first sentence, and each other sentence has a line of its own, in smaller text. Paths, names from code, commands in backticks, lists, and web addresses are laid out as such. The tree shows only the first sentence of a fact, without what is in parentheses.

### Fixed

- **A fact clicked twice at `/facts` stays open.** If only the first of the two requests failed, the fact closed with an error.

### Upgrading from v0.8.0

- **Anything that calls the MCP tool `store_fact` must now send `summary`**, or the call fails with an error that names the field. Agents read this from the tool's description, so reconnect sessions that were open during the upgrade. Add it yourself where a script, or a prompt you wrote, spells out the call. REST, `punk store`, and `punk import` need no change.
- **Upgrade `punkd` before `punk-mcp`.** An older `punkd` has no address for `set_summary`, so the tool fails there.
- `punkd` adds two columns to the `facts` table when it starts. Redis and Tortoise need no change.
- Facts already stored keep their embedding, so one stored with a summary may still be missed as a duplicate of the same text without it. `punk reembed` doesn't change that, since it only covers facts of another model.

## v0.8.0

### Added

- **See your facts as a tree in a web page.** Open `/facts` on your `punkd` with any key. Facts branch by unit, team, and topic, which is their first tag, or by repository. You can filter them, find words, and read each one with its sources and what it replaced. The page only reads. It gets its data from the new `GET /api/v1/facts/tree`. See [Browse facts in a web page](https://vss-island.github.io/punk-records/run-punkd#browse-facts-in-a-web-page) and [ADR-0035](https://github.com/vss-island/punk-records/blob/main/docs/adr/0035-facts-tree-page.md).

### Changed

- The pages at `/keys` and `/join` have the colors and fonts of the docs site.

## v0.7.0

### Added

- **Invite people from a web page.** Open `/keys` on your `punkd` with an admin key, and create a link that works once, within 3 days. Whoever opens it generates their own API key, for the name, team, and role you chose, and sees what to paste into Claude. You can also create and revoke keys there. `punk keys` works as before. Upgrading adds a table for invites, and both pages are off if `PUNK_API_KEY` isn't set. See [Invite people from a web page](https://vss-island.github.io/punk-records/run-punkd#invite-people-from-a-web-page) and [ADR-0034](https://github.com/vss-island/punk-records/blob/main/docs/adr/0034-invites-and-key-pages.md).

## v0.6.0

### Added

- **`punk attention` lists facts that someone should look at**: those that searches returned in the last 30 days but nobody ever verified, those that nobody stored, used, or verified in the last 90 days, those that expire within 14 days, and those at least 0.90 similar to an older fact. It shows one scope at a time, your team by default, and changes nothing. REST has it as `GET /api/v1/facts/attention`. Unused facts can't show up until 90 days after you upgrade `punkd`. See [Keep facts current](https://vss-island.github.io/punk-records/guide#keep-facts-current), [ADR-0032](https://github.com/vss-island/punk-records/blob/main/docs/adr/0032-facts-that-need-attention.md), and [ADR-0033](https://github.com/vss-island/punk-records/blob/main/docs/adr/0033-near-duplicate-facts.md).

- **`punkd` records the last day each fact was used**, meaning that it was among the first three results of a search. `punk attention` needs it, and nothing is known about the time before the upgrade. It stores a date per fact, and not who searched or for what. In a test, searches took no longer. See [ADR-0031](https://github.com/vss-island/punk-records/blob/main/docs/adr/0031-last-use-of-facts.md).

- **A guide and a Render Blueprint to host `punkd` for free**, with the database on Neon and embeddings from Gemini. See [Host it for free](https://vss-island.github.io/punk-records/free-hosting).

- **Install `punk` and `punk-mcp` with one command**, through Homebrew or `curl`, without cloning the repository. See [Install the tools](https://vss-island.github.io/punk-records/install).

### Changed

- **Listing facts over MCP costs agents fewer tokens.** The structured output of `list_facts` now shows each fact the way `search_facts` has since v0.5.0: the first 500 characters, marked `content_truncated` when there is more, without the summary, metadata, status, session, embedding, update time, review, verifier, the ID of the fact it replaced, and internal organization IDs. `get_fact` still returns all of it. A list of 50 typical short facts takes 38% less space, and one of 50 facts of 4,000 characters takes 81% less. REST, `punk list`, and `punk export` are unchanged. A program that reads those fields from `list_facts` should call `get_fact` or use REST. See [ADR-0030](https://github.com/vss-island/punk-records/blob/main/docs/adr/0030-smaller-fact-lists-over-mcp.md).

- **`punk` and `punk-mcp` wait up to 90 seconds for `punkd`, not 30.** A free host such as Render takes about a minute to wake a server that nobody used for a while, so the first call after a pause used to fail. Codex stops a call after 60 seconds, so if your server sleeps, add `tool_timeout_sec = 120` to its settings, as `punk init --client codex` now does.

- **Lists are faster with Redis or Tortoise as the store.** `punkd` reads only as many entries as it needs instead of 1,000, and Tortoise looks for a tag by itself. In a test, listing 50 facts took about half as long, and 50 facts with a tag about a quarter with Tortoise. With Redis, lists by tag take as long as before. If you use Tortoise, build a current version first: `punkd` doesn't start with one from before [this change](https://github.com/vss-island/tortoise-datastore/pull/61).

### Fixed

- **`/mcp` works behind a reverse proxy that connects over loopback**, such as Render's, or nginx or Caddy on the same machine. `punkd` answered every such request with `403 Forbidden: invalid Host header`, even with a valid key, so claude.ai and other clients couldn't connect. It now accepts any `Host` when `PUNK_API_KEY` is set. Without a key `/mcp` still refuses, so that a web page can't use it on your laptop through a DNS name of its own.

## v0.5.0

### Added

- **See how a fact changed.** `get_fact`, `punk get`, and `GET /api/v1/facts/{id}` now show a fact's history: every version from the oldest to the current one, with what each said, when, and by whom. Before, a replaced fact only named its replacement, and nothing led back to what a fact had replaced. Facts replaced before this release have a history too. Upgrade `punkd` to get it; an older `punk` or `punk-mcp` just doesn't show it. [ADR-0028](https://github.com/vss-island/punk-records/blob/main/docs/adr/0028-fact-history.md) has the details.

- **Choose Redis or Tortoise as the store (experimental).** `punkd` can now keep facts in a server that speaks the Redis protocol and has vector sets, instead of PostgreSQL: set `RESP_URL`, or `resp` in the Helm chart. It is tested on Redis 8.2.0 and 8.12.2, and on [Tortoise](https://github.com/vss-island/tortoise-datastore), which has no release yet. Use PostgreSQL for facts you can't lose. Nothing changes if you don't set it. See [Use Redis or Tortoise instead of PostgreSQL](https://vss-island.github.io/punk-records/run-punkd#use-redis-or-tortoise-instead-of-postgresql).

### Changed

- **Searches over MCP cost agents fewer tokens.** Some clients, such as Codex and VS Code, give the model a search's structured output, which held every fact in full. It now has the first 500 characters of a fact, marked `content_truncated` when there is more, and leaves out the summary, metadata, status, session, embedding, update time, review, verifier, the ID of the fact it replaced, and internal organization IDs. `get_fact` still returns all of it. Ten typical short facts take a third less space, and ten facts of 4,000 characters take 79% less. REST and `punk search` are unchanged. A program that reads those fields from `search_facts` should call `get_fact` or use REST. See [ADR-0027](https://github.com/vss-island/punk-records/blob/main/docs/adr/0027-smaller-search-results-over-mcp.md).
- **The project moved from `vss96` to `vss-island`.** Binaries still come from the [releases page](https://github.com/vss-island/punk-records/releases), but the Go module, the container image, and the Helm chart have new addresses. The old ones stop at v0.4.0, so `latest` there won't bring you this release. See the upgrade steps below.

### Upgrading from v0.4.0

- **Go**: run `go install github.com/vss-island/punk-records/cmd/punk@latest`, and the same for `punk-mcp` and `punkd`. The new path has no working version before v0.5.0.
- **Image**: use `ghcr.io/vss-island/punk-records`. With Docker Compose, update your checkout before you run `docker compose pull`, and change `PUNK_IMAGE` if you set it.
- **Helm**: run `helm upgrade` with `oci://ghcr.io/vss-island/charts/punk-records`. If your values set `image.repository` to the old address, change it too.

## v0.4.0

### Added

- **`punk reembed`** makes facts searchable again after you change the embedding model. They keep their IDs, history, and verifications. [ADR-0023](https://github.com/vss-island/punk-records/blob/main/docs/adr/0023-batches-and-reembedding.md) has the details.
- **A Helm chart** to run `punkd` on Kubernetes, with your own PostgreSQL or one it starts for you: `oci://ghcr.io/vss96/charts/punk-records`. See [Run punkd on Kubernetes](https://vss-island.github.io/punk-records/kubernetes).
- **`punk get <fact-id>`** shows one fact, with its status, sources, and replacement.
- **General rules are easier to find in large teams.** In a team with thousands of facts, those about single services used to hide the general ones. Agents can now mark a fact as `scope_wide` when it answers general questions about its team, unit, function, or company, and when a search's results fill its limit, every second result is a marked fact while there are any. In a test with 2,500 facts in one team, one search had the right fact in its top five for 52 of 53 questions instead of 41. Existing facts are not marked, so their searches stay as they are. Upgrade `punkd` before `punk` and `punk-mcp`: an older `punkd` rejects marked facts, an older `punk import` rejects files that contain them, and an older `punk export` leaves the marks out without a warning. See [Mark general facts](https://vss-island.github.io/punk-records/guide#mark-general-facts) and [ADR-0025](https://github.com/vss-island/punk-records/blob/main/docs/adr/0025-places-for-scope-wide-facts.md).
- **`punk doctor` checks search**, so it now fails when the embedding provider is down. Before, every line said `[OK]` while nothing could be stored or found. It also warns when `punkd` and `punk` are different releases, using the new `GET /api/v1/version`.

### Changed

- **Faster imports with hosted embedding providers.** In a test with a simulated provider that takes 150 ms per request, importing 320 facts took 9 seconds instead of 64. With Ollama on a CPU, expect little change. The new `punk import` needs a `punkd` of this release, so upgrade `punkd` first.
- **Faster searches of large scopes.** In a test with 10,000 facts in one team, a search took 7 ms in PostgreSQL instead of 61 ms. Teams with up to 2,500 facts get exact results. `punkd` now sets PostgreSQL's `random_page_cost` to 1.1 on its own connections, unless you set it yourself. [ADR-0022](https://github.com/vss-island/punk-records/blob/main/docs/adr/0022-planner-cost-for-the-hnsw-index.md) has the measurements.
- **Searches of large teams miss fewer facts.** Teams with more than 2,500 facts are searched through an approximate index. In a test with 40,000 facts in one team, it now returns 95% of what an exact search would, instead of 77%, and a search takes 22 ms instead of 14. A busy server answers fewer such searches: 40% fewer in that test, and up to 75% fewer in another. `punkd` sets pgvector's `hnsw.ef_search` to 400 on its own connections, unless you set it yourself, so set a lower value if throughput matters more. [ADR-0026](https://github.com/vss-island/punk-records/blob/main/docs/adr/0026-wider-hnsw-search.md) has the measurements.
- **Faster duplicate checks.** Storing a fact looks for near-duplicates in its scope first. That now takes about half the time, as do searches of teams with up to 2,500 facts, and a server with several callers at once can do four to five times as many in teams of 1,000 to 10,000. It applies to facts stored from now on. To convert older ones, see [Speed up older facts](https://vss-island.github.io/punk-records/run-punkd#speed-up-older-facts). [ADR-0024](https://github.com/vss-island/punk-records/blob/main/docs/adr/0024-embeddings-in-the-row.md) has the measurements.
- **Docker Compose runs the released image** instead of compiling `punkd`. To run your checkout, add `--build`. To upgrade, run `docker compose pull` first.
- **A failing embedding provider is `503`**, with a message that says so, instead of `500 internal server error`. The details stay in `punkd`'s log, for MCP over HTTP too. Those tool errors used to show the provider's address.
- **Imports wait out a provider's rate limit**, trying each embedding request up to three more times.

### Fixed

- **`punk` reports a flag that is missing its value.** `punk store "Pool size is 20" --summary` used to store the fact with the summary `--`, and `--company` or `--team` at the end was misread the same way.

## v0.3.0

### Added

- **Keys for each team.** `punk keys create checkout-agents --team checkout` makes a key that can read all of the company's facts and change only that team's. A maintainer key can also change unit, function, and company facts, which reach every team they apply to, and an admin key can do everything. Facts record the name of the key they were written with. See [Give each team a key](https://vss-island.github.io/punk-records/run-punkd#give-each-team-a-key) and [ADR-0021](https://github.com/vss-island/punk-records/blob/v0.3.0/docs/adr/0021-team-keys-and-fact-review.md).
- **Review for wider facts.** A unit, function, or company fact stored with a member key is only proposed: searches leave it out until someone with a maintainer key approves it with `punk review`. See [Review wider facts](https://vss-island.github.io/punk-records/run-punkd#review-wider-facts).
- Facts that contain a Punk Records key are rejected, like those with other credentials.

### Changed

- Over HTTP, an MCP session only accepts the key that opened it.

### Upgrading from v0.2.x

Nothing changes until you create a key: `PUNK_API_KEY` still opens everything, and a `punkd` without it still runs without authentication. After you create one, `punkd` needs `PUNK_API_KEY` to start. It must be a key of its own, not one from `punk keys create`. Existing facts stay active.

## v0.2.1

### Changed

- **Agents are asked to search before any change, even of a single value**, and to search again in other words if nothing fits. The instructions `punkd` and `punk-mcp` send used to ask only before a "non-trivial task". In a small test, agents then missed a recorded rule in 3 of 12 small requests that broke one, and in none with the new wording. If you copied the [suggested instructions](https://vss-island.github.io/punk-records/guide#suggested-agent-instructions) into your `CLAUDE.md` or `AGENTS.md`, copy them again. [ADR-0020](https://github.com/vss-island/punk-records/blob/v0.2.1/docs/adr/0020-search-before-every-change.md) has the details.

## v0.2.0

### Changed

- **Ollama's default model is now `embeddinggemma`** instead of `nomic-embed-text`. On the project's own test set, the right fact comes first for 86% of queries instead of 68%, at the same speed on CPU and with the same vector size. If you use Ollama without naming a model, read the upgrade step below. [ADR-0019](https://github.com/vss-island/punk-records/blob/v0.2.0/docs/adr/0019-embeddinggemma-as-default-ollama-model.md) has the comparison.
  - It is a 621 MB download instead of 274 MB, and needs Ollama 0.11.10 or newer.
  - It is under the [Gemma Terms of Use](https://ai.google.dev/gemma/terms), not an open source license.
  - It recognizes fewer reworded duplicates at the current threshold: 21% of test pairs, against 57%.

### Added

- **`make eval`**, for contributors, scores search quality with any supported embedding model on a fixed set of facts and queries. See [Scoring search quality](https://github.com/vss-island/punk-records/blob/v0.2.0/docs/testing.md#scoring-search-quality).

### Upgrading from v0.1.0

**If you use Ollama without naming a model, set `EMBEDDING_MODEL=nomic-embed-text`** (`OLLAMA_EMBED_MODEL` with Docker Compose) before you start the new `punkd`. Otherwise it uses `embeddinggemma`, and the facts you already stored don't appear in searches or duplicate checks. They are not deleted: naming the old model brings them back. OpenAI, Gemini, and Ollama setups that name a model need no change.

## v0.1.0

The first tagged release of Punk Records, a shared, searchable memory for agent sessions, scoped to your company, units, teams, and functions.

### What's in it

- **`punkd`**, the server: REST and MCP over HTTP, on PostgreSQL with `pgvector`, or in memory for a trial.
- **`punk-mcp`**, a stdio MCP server that forwards to `punkd`, and **`punk`**, a CLI for org setup, search, import and export, and diagnostics.
- **Search** across team, unit, function, and company, ranked by similarity and scope.
- **Fact history**: duplicate detection, superseding, expiry, sources, and verification. Facts that contain secrets are rejected.
- **Embeddings** from OpenAI, Gemini, or a local Ollama.

### Install

- **Binaries** for Linux, macOS, and Windows are attached to the [GitHub Release](https://github.com/vss-island/punk-records/releases/tag/v0.1.0), with `checksums.txt`.
- **Image**: `ghcr.io/vss96/punk-records:0.1.0`, for `linux/amd64` and `linux/arm64`. The image tag has no `v`.
- **Go**: `go install github.com/vss96/punk-records/cmd/punk@v0.1.0`, and the same for `punk-mcp` and `punkd`.

The [documentation](https://vss-island.github.io/punk-records/) covers setup.

### Upgrading from an earlier build

This applies if you already run Punk Records from a source checkout.

1. **Back up the database.** `punkd` applies pending migrations when it starts, and there are no down migrations. Migration `002` adds an index, and `003` adds five columns to `facts` for sources and verification. Existing facts are kept, and start with no sources and unverified. Migrations and the vector index have 20 seconds in total, after which `punkd` exits with an error.
2. **If you use Ollama, decide on `OLLAMA_TASK_PROMPTS` before you start the new `punkd`.** Models such as `nomic-embed-text` (the default) now get the prompts they were trained with, and their facts are stored under a new model name, such as `nomic-embed-text+prompts-v1`. Facts stored without prompts no longer appear in searches or duplicate checks, though they are still listed. Set `OLLAMA_TASK_PROMPTS=false` to keep using them. `all-minilm`, `bge-m3`, and other models without prompts are not affected. See [ADR-0013](https://github.com/vss-island/punk-records/blob/v0.1.0/docs/adr/0013-ollama-task-prompts-and-prompted-model-labels.md).
3. **Upgrade `punkd` before `punk-mcp` and `punk`.** An older `punkd` rejects a fact with `sources` (`400`) and doesn't have the verify endpoint (`404`).
4. **Check that clients can still reach `punkd`.** Without `PUNK_API_KEY`, it now listens on `127.0.0.1` unless `PUNK_ADDR` says otherwise. Docker Compose publishes its ports on `127.0.0.1` too; to open `punkd` to other machines, set `PUNK_API_KEY` and `PUNK_BIND=0.0.0.0`.
