# CLI reference

`punk` manages your org and works with facts from a terminal or CI. It talks to `punkd` over HTTP.

[Install it](install.md) with Homebrew or `curl`.

| Command | What it does |
| --- | --- |
| [`punk doctor`](#doctor) | Check the connection, API key, org context, and embeddings |
| [`punk init`](#init) | Print MCP config for a client |
| [`punk org apply`, `punk org show`](#org) | Create or inspect the org hierarchy |
| [`punk keys`](#keys) | Create, list, and revoke API keys |
| [`punk review`](#review) | List, approve, and reject facts that wait for review |
| [`punk search`](#search) | Search facts |
| [`punk store`](#store) | Store a fact |
| [`punk list`](#list-and-archive) | List the active facts in one scope |
| [`punk attention`](#attention) | List facts to verify, replace, or archive |
| [`punk get`](#get) | Show one fact |
| [`punk archive`](#list-and-archive) | Archive a fact |
| [`punk verify`](#verify) | Compare a fact's sources with your clone, and record that it still holds |
| [`punk pull`](#pull) | Keep a local copy of the facts, and see what changed |
| [`punk import`, `punk export`](#import-and-export) | Load or save facts in bulk |
| [`punk reembed`](#reembed) | Make facts searchable again after changing the embedding model |
| `punk version` | Print the version |

`punk <command> --help` lists every flag. A command exits with `0` on success, `1` on an error, and `2` for an unknown command.

## Connection and context

Every command except `version` accepts these flags. Each falls back to an environment variable:

| Flag | Variable | Meaning |
| --- | --- | --- |
| `--url` | `PUNK_URL` | `punkd` address (default `http://localhost:8080`) |
| `--api-key` | `PUNK_API_KEY` | API key, if `punkd` requires one. Prefer the variable: flags end up in shell history. |
| `--company` | `PUNK_COMPANY` | Company slug |
| `--team` | `PUNK_TEAM` | Team slug |
| `--unit` | `PUNK_UNIT` | Unit slug. Not needed with a team, which implies it. |
| `--function` | `PUNK_FUNCTION` | Function slug |
| `--user`, `--agent`, `--session-id` | `PUNK_USER`, `PUNK_AGENT`, `PUNK_SESSION_ID` | Who is recorded as the author, or as the verifier |

If `--company` names a different company, the team, unit, and function from your environment are ignored.

## doctor

```bash
punk doctor
```

```text
[OK]   healthz        http://localhost:8080/healthz reachable
[OK]   readyz         storage backend ready
[OK]   version        punkd v0.4.0, punk v0.4.0
[OK]   org            company=acme (2 units, 3 teams, 2 functions)
[OK]   team           checkout (unit=payments)
[OK]   function       engineering
[OK]   search         embedding provider answers
```

The `version` line is a `[WARN]` if `punkd` and `punk` are different releases. The last line runs a small search, which embeds a few words with your provider. A failed check prints a hint, and the command exits with `1`.

## init

```bash
punk init --client claude
```

`--client` is `claude`, `cursor` (default), `vscode`, `codex`, `http`, or `json`. `--name` changes the server name (default `punk-records`), and `--command` the path to `punk-mcp`.

The API key is left as a placeholder unless you pass `--include-api-key`. Don't commit output that contains the key.

## org

```bash
punk org apply -f org.yaml --dry-run   # validate only
punk org apply -f org.yaml
punk org show --format yaml            # text (default), yaml, or json
```

`-f -` reads the manifest from stdin. See [Model your org](model-your-org.md) for the format.

## keys

You can also do this [in a browser](run-punkd.md#invite-people-from-a-web-page), and invite people to generate their own key.

```bash
punk keys create checkout-agents --team checkout                       # a member key
punk keys create checkout-lead --team checkout --role maintainer
punk keys create ops --role admin                                      # no company or team
punk keys list
punk keys revoke checkout-agents
```

These need `punkd`'s own `PUNK_API_KEY` or an admin key. `create` prints the secret alone on stdout, once, so you can pipe it into a secret store. A name is up to 63 lowercase letters, digits, `.`, `_`, or `-`, and is never free again, even after `revoke`. `--json` works with all three. [Who can do what](run-punkd.md#who-can-do-what) explains the roles.

## review

```bash
punk review list
punk review approve <fact-id>
punk review reject <fact-id>
```

`list` shows the unit, function, and company facts that member keys proposed, across the company, with everything an agent could read in them, and the text of any fact each would replace. It takes `--limit` (default 50) and `--offset`. `approve` and `reject` need a maintainer or admin key. All three take `--json`. See [Review wider facts](run-punkd.md#review-wider-facts).

## search

```bash
punk search "how do we rotate the payments certificate" --tags tls --limit 5
```

| Flag | Meaning |
| --- | --- |
| `--team-only` | Search only your team's facts |
| `--scopes` | Search only these scopes, for example `unit,company` |
| `--tags` | Only facts with all of these tags |
| `--min-similarity` | Drop weaker matches, from 0 to 1 |
| `--limit` | Maximum results (default 10) |
| `--json` | Print JSON |

## store

```bash
punk store "Payments certificates rotate on the first Monday of each quarter" --scope unit --tags tls
```

| Flag | Meaning |
| --- | --- |
| `--scope` | `team` (default), `unit`, `function`, or `company` |
| `--summary` | A title of a few words, shown and searched at `/facts`; `punk search` and agents' searches don't look at it |
| `--tags` | Words to filter by |
| `--source` | Evidence for the fact: a URL, or `host/repo:path@commit` with a full commit ID and no `https://`. Repeat it for up to 10. |
| `--confidence` | How sure you are, above 0 and up to 1 (default 1) |
| `--scope-wide` | The fact answers general questions about its scope; see [Mark general facts](guide.md#mark-general-facts) |
| `--ttl-hours` | Expire the fact after this many hours |
| `--dedup` | When a near-duplicate exists: `allow` (default), `skip`, or `supersede` |
| `--supersedes` | ID of the fact this one replaces, in the same scope |
| `--json` | Print JSON |

[Using the tools well](guide.md) covers what makes a good fact and which scope to pick.

## get

```bash
punk get 3e0d5cc6-ffa9-44b1-a109-8de882c59f96
```

This shows one fact of your company, whatever its status, with its sources. If it replaced another fact or was replaced, it also lists every version, oldest first, so you can see what changed, when, and by whom. `--json` prints every field.

## list and archive

```bash
punk list --scope unit --tag deploy
punk archive 3e0d5cc6-ffa9-44b1-a109-8de882c59f96
```

`list` shows one scope at a time (your team by default), newest first. Page through it with `--limit` (default 50) and `--offset`.

## attention

```bash
punk attention                                   # your team
punk attention --scope company --reason unused
```

This lists the facts of one scope (your team by default) that someone should look at, by reason:

| Reason | Which facts | First |
| --- | --- | --- |
| `unverified` | [Used](concepts.md#fact-lifecycle) in the last 30 days, and never verified | Last used most recently |
| `unused` | Not stored, [approved](#review), used, or verified in the last 90 days | Unused for longest |
| `expiring` | Expire within 14 days, though stored to last 30 days or more | Expire soonest |
| `duplicate` | At least 0.90 similar to an older active fact in the scope | Most similar |

`--limit` (default 10, at most 200) is the number of facts shown for each reason, and `--json` prints every field. It changes nothing. What to do about a fact is up to you: [`punk verify`](#verify), [`punk archive`](#list-and-archive), or [`punk store --supersedes`](#store).

Each near-duplicate is shown with the older fact it resembles most. If you want to keep both, verify both, and the pair leaves the list: the fact is then shown with the next older one it resembles, if any. `--min-similarity` changes the 0.90: a lower value finds more reworded duplicates, and also more facts that are merely about similar things. The right value depends on your embedding model.

Near-duplicates are looked for each time you ask, by comparing every fact of the scope with all others. That took 3 to 9 seconds for 2,500 facts, depending on the store, and takes 16 times as long for 10,000. Name another `--reason` to skip it.

`punkd` records uses since v0.6.0, so it lists no fact as unused until 90 days after that upgrade. On a Tortoise branch other than `main` it records none, so there `unused` always stays empty.

## verify

```bash
punk verify 3e0d5cc6-ffa9-44b1-a109-8de882c59f96             # report only
punk verify 3e0d5cc6-ffa9-44b1-a109-8de882c59f96 --confirm   # you checked it, and it still holds
```

This compares each file the fact cites with your clone of its repository, at the last verified commit, or the cited one if the fact was never verified. [Cite and verify](guide.md#cite-and-verify) explains each result.

| Flag | Meaning |
| --- | --- |
| `--confirm` | Record the verification, with the commits it compared. Refused if a cited file is missing. |
| `--repo-dir` | Another clone to look in, besides the current directory. Repeat it for more. |
| `--ref` | What to compare with (default: the remote's default branch, as you last fetched it) |
| `--json` | Print JSON |

It never fetches, so run `git fetch` first if your clone is old. Differences alone don't make the command fail: it exits with `0` even if a file changed or is missing, unless `--confirm` is refused.

## pull

```bash
punk pull           # copy your company's facts to punk-facts.jsonl, or update that copy
punk pull --check   # only report what changed since then
```

The copy has the active facts of every scope of your company, one per line, with their IDs. The first line says which facts it has. Run `punk pull` again to update it: `punk` asks `punkd` whether anything changed, and reads only the scopes in which something did. Then it lists what changed:

```text
Updated punk-facts.jsonl: 212 fact(s) of acme
Replaced: 1
- [team:checkout] Checkout's Postgres pool limit
   id=3e0d5cc6-ffa9-44b1-a109-8de882c59f96
   now: Checkout's new Postgres pool limit
   id=8574beca-6677-4d15-9267-03dd8dce3cfa
Archived: 1
- [unit:payments] Friday deploy freeze
   id=b352dd15-8efd-40dc-9f7a-c33a7fdcfe48
```

Facts are listed as replaced, archived, expired, no longer on this server, added, or given a title, with up to 20 of each kind.

| Flag | Meaning |
| --- | --- |
| `--file` | Where the copy is (default `punk-facts.jsonl`). A file that isn't such a copy, or has another company's facts, is never overwritten. |
| `--check` | Change nothing, and exit with `1` if the copy is out of date. It also exits with `1` if the check itself fails. |

- **Check when you need the copy**, such as at the start of a session, not every few minutes. Each check queries the database, so frequent ones keep a [free database](free-hosting.md) awake and use up its hours.
- The copy has no verifications, since verifying a fact doesn't change it. `punk get` shows them.
- A copy is only as fresh as the last pull. Agents should still search the server before a change.
- Keep the file out of Git, unless everyone who can read the repository may read your facts.
- `punk import` doesn't take this file. Use [`punk export`](#import-and-export) for backups, or to move facts to another server.

`punk pull` needs `punkd` v0.10.0 or later.

## import and export

```bash
punk export --all-scopes --output backup.jsonl
punk import -f backup.jsonl --dry-run   # validate only
punk import -f backup.jsonl
```

`export` writes the active facts of one scope (your team, or `--scope`), or of the whole company with `--all-scopes`. `import` reads JSONL, JSON, or YAML, from a file or from stdin with `-f -`.

You can export while others store and archive facts. `export` reads a scope of 200 facts or more until two listings in a row are the same, so that a change to one fact can't cost the file another. The file has the facts of each scope that were current at one moment during the export; it can lack later changes. If the facts of a scope keep changing, it stops with an error, and a file named with `--output` stays as it was. Run it again then.

With a member key, unit, function, and company facts wait for [review](#review); the summary counts them separately.

Near-duplicates are skipped by default, so importing a file twice is safe. Change that with `--dedup allow` or `--dedup supersede`. If an import with `--dedup allow` is cut off, some facts of its last batch may already be stored, so running it again can duplicate them.

Facts are sent in batches and stored in the order of the file, and the import stops at the first one `punkd` refuses, such as another team's fact with a member key. The error gives its position; the facts before it stay stored.

One fact per line looks like this:

```json
{"scope_type":"unit","scope_slug":"payments","content":"Payments services freeze production deploys during Friday peak hours (16:00-20:00 UTC)","tags":["deploy","payments"]}
```

### Which company an import writes to

Each fact in the file can name its own company, in `company` or, for company scope, in `scope_slug`. If you set a company with `--company` or `PUNK_COMPANY` and any fact names a different one, `punk import` rejects the whole file and stores nothing. Pass `--allow-cross-company` if the file is meant to span companies. With no company set, each fact goes to the company it names, so set one before importing a file you didn't write. `--dry-run` runs the same check, and both summaries list the target companies.

### Sources are kept, verifications are not

`export` and `import` carry each fact's sources. They don't carry verifications, so every imported fact starts unverified.

### Provenance comes from the file

`created_by`, `source_agent`, and `source_session_id` in the file are stored as written, and your own `PUNK_USER`, `PUNK_AGENT`, and `PUNK_SESSION_ID` only fill gaps. They record what the file claims, not who ran the import.

## reembed

```bash
punk reembed --dry-run   # count the facts that need it
punk reembed
```

Searches match only facts embedded with the model `punkd` uses now. After you change it, this embeds the older facts again. Each keeps its ID, history, and verification. It covers your company, or every company if none is set, and needs `punkd`'s own `PUNK_API_KEY` or an admin key.

Searches find more facts as it goes. You can stop it and run it again: it continues where it left off. If the provider refuses a fact, it stops there, and `punkd`'s log names the fact. `--json` prints totals.

## Output safety

In its text output and errors, `punk` shows control, bidi, and invisible characters as escapes such as `\x1b` or `\n`, so stored text can't control your terminal. `--json`, `org show --format yaml|json`, and `export` keep the stored text unchanged. Take care when printing those straight to a terminal.
