# Run punkd

`punkd` is one daemon: the REST API, the Streamable HTTP MCP endpoint at `/mcp`, and the embedding calls.

## Try it locally

With zero setup (in-memory store, `localhash`, data lost on restart):

```bash
EMBEDDING_PROVIDER=localhash go run ./cmd/punkd
```

With real semantic search (PostgreSQL + `pgvector` + Ollama + `punkd`, no external API keys):

```bash
docker compose --profile ollama up -d
```

This runs the latest released image. Add `--build` to run your checkout instead. Compose then keeps using that build, until `docker compose pull` fetches the release again, even if `PUNK_IMAGE` names a version. To keep the two apart, give your build its own name: `PUNK_IMAGE=punk-records:dev docker compose --profile ollama up -d --build`.

Compose publishes `punkd`, PostgreSQL, and Ollama on `127.0.0.1` only. To let other machines reach `punkd`, set `PUNK_API_KEY` and `PUNK_BIND=0.0.0.0`.

## Run it for a team

Use PostgreSQL + pgvector and a real [embedding provider](embeddings.md):

```bash
docker compose up -d postgres
```

Generate the API key first and keep it. It opens everything, so keep it for running the server, and [give each team its own key](#give-each-team-a-key).

```bash
export PUNK_API_KEY="$(openssl rand -hex 32)"
```

```bash
DATABASE_URL="postgres://punkrecords:punkrecords@localhost:5432/punkrecords?sslmode=disable" \
EMBEDDING_PROVIDER=openai OPENAI_API_KEY=sk-... \
go run ./cmd/punkd
```

Then [model your org](model-your-org.md) and [connect agents](connect-agents.md).

To keep the facts in Redis or Tortoise instead, see [Use Redis or Tortoise instead of PostgreSQL](#use-redis-or-tortoise-instead-of-postgresql).

On Kubernetes, use [the Helm chart](kubernetes.md) instead. To put `punkd` online without paying, see [Host it for free](free-hosting.md).

## Use Redis or Tortoise instead of PostgreSQL

`punkd` can keep its facts in a server that speaks the Redis protocol (RESP) and has Redis's [vector sets](https://redis.io/docs/latest/develop/data-types/vector-sets/). Support for this is experimental: use PostgreSQL for facts you can't lose. It is tested on:

- **Redis** 8.2.0 and 8.12.2. Versions before 8.2 lack options that the search needs.
- **[Tortoise](https://github.com/vss-island/tortoise-datastore)**, which has cheap branches: you can let agents work on a copy of all facts, and merge or drop it afterwards. It has no release yet, so you have to build it yourself, and it may still change. `punkd` needs a version that has [searches for tags in lists](https://github.com/vss-island/tortoise-datastore/pull/61), and doesn't start with an older one.

Another server works if it has the same commands, which `punkd` checks when it starts.

Run Redis so that it writes each change to disk, and point `punkd` at it:

```bash
docker run -d --name punk-redis -p 127.0.0.1:6379:6379 -v punk-redis:/data \
  redis:8.12.2 redis-server --appendonly yes --appendfsync always

RESP_URL="redis://localhost:6379" \
EMBEDDING_PROVIDER=ollama \
go run ./cmd/punkd
```

The URL can have a user, a password, and a database, as in `redis://user:password@localhost:6379/0`. With TLS, it starts with `rediss://`.

- **Persistence**: without `--appendonly yes`, a crash of Redis loses what was stored since its last snapshot. With it, but without `--appendfsync always`, it can lose about the last second.
- **Eviction**: leave Redis's `maxmemory-policy` at `noeviction`. Any other one can delete facts.
- **Redis Cluster** doesn't work, as one change writes keys that a cluster keeps in different places.
- **Search** is always exact, and takes time in proportion to the size of a scope. In [a test](adr/0029-resp-store.md#measurements) with 10,000 facts in one team, it took about 23 ms with Redis and 10 ms with Tortoise. Redis runs most of `punkd`'s searches one at a time, and nothing else meanwhile, so give `punkd` its own Redis.
- **Memory**: a vector takes 4 bytes per dimension, so 100,000 facts with 768 dimensions take at least 300 MB, and facts marked as general count twice. Redis keeps these and everything else in memory.
- **Size**: a fact can take up to 1.9 MB, with everything stored about it.
- **Moving facts**: `punkd` doesn't copy facts from one store to another. `punk export` and `punk import` do, but only active facts, and as new ones: they get new IDs and dates, and lose their history and verifications.
- **Backups** are up to you, as with PostgreSQL.

For Tortoise, use its port for Redis clients, 8089 by default. The user in the URL is the branch to work on, and the password is a token that can write: `redis://try-1:tortoise_...@localhost:8089`. Both are optional. Without a user, the branch is `main`. If a token is limited to another branch, name that branch in the URL too: `punkd` records the last day each fact was used on `main` only, as those dates would get in the way of a merge.

## Upgrade

Upgrade `punkd` before `punk` and `punk-mcp`. It rejects request fields it doesn't know, so a newer client can fail against an older `punkd`. `punk doctor` warns when `punkd` and `punk` are different releases. Migrations run when it starts.

With Docker Compose, get the latest release with `docker compose pull`, then run your `docker compose up` command again. Set `PUNK_IMAGE` to stay on one version, such as `ghcr.io/vss-island/punk-records:0.10.0`.

### Speed up older facts

v0.3.0 and earlier stored facts in a layout that is slower to search. Newer versions store new facts so that duplicate checks, and searches of teams with up to 2,500 facts, take about half the time. Older facts keep working as they are. To convert them too, run this once in the database, after the upgrade:

```sql
VACUUM FULL facts;
```

Nothing can read or store facts while it runs, and it needs free disk space for a second copy of the table and its indexes. In a test with 64,000 facts it took 35 to 41 seconds.

If you change the embedding model, you don't need this: [`punk reembed`](cli.md#reembed) stores each fact it embeds again in the new layout.

## Security

### Who can do what

`PUNK_API_KEY` opens everything: whoever holds it can act as any caller, in any company. Named keys open less. Each has a role, and a member or maintainer key belongs to one team:

| | Member | Maintainer | Admin, or `PUNK_API_KEY` |
| --- | --- | --- | --- |
| Read every team's facts in the company | Yes | Yes | Yes |
| Add, supersede, or archive the key's own team's facts, or add a missing summary to them | Yes | Yes | Yes |
| Add or supersede unit, function, and company facts | [Proposes it](#review-wider-facts) | Yes | Yes |
| Archive those, add a missing summary to them, and review proposed ones | No | Yes | Yes |
| Change another team's facts | No | No | Yes |
| Verify facts | Own team's and wider ones | Own team's and wider ones | Yes |
| Change the org, manage keys, reach other companies | No | No | Yes |

Everyone in a company can read all of it, so keep confidential information out of facts. A fact records the name of the key it was written with, next to the user and agent the caller claimed to be.

### Give each team a key

With `PUNK_API_KEY` set to `punkd`'s own key:

```bash
punk keys create checkout-agents --company acme --team checkout
punk keys create checkout-lead --company acme --team checkout --role maintainer
```

Or do it in a browser, and [let people generate their own key](#invite-people-from-a-web-page).

Each command prints a secret once. Use it as `PUNK_API_KEY` for [that team's agents](connect-agents.md), or as `Authorization: Bearer <secret>`. The database keeps only a hash of it.

- Give agents member keys. `punkd` can't tell a person from an agent with the same key, so a maintainer key in an agent's settings lets the agent change what every team relies on.
- `punk keys revoke <name>` cuts a key off from its next request. Its name can't be used again, because facts refer to it.
- `punkd` won't start without `PUNK_API_KEY` while its database has keys in use, since it would then let anyone in. It checks this only at startup, so before you create the first key, make sure every `punkd` that shares the database has `PUNK_API_KEY` set.
- `punkd` won't start with one of these secrets as its own `PUNK_API_KEY` either, since that would give a team's agents full access.

### Invite people from a web page

Open `/keys` on your `punkd`, such as `https://punk.example.com/keys`, and enter `PUNK_API_KEY` or an admin key. There you can:

- **Create an invite link** for a key name, a team, and a role. Send it to one person. They open it, select **Generate my key**, and get the key with what to paste into Claude.
- **Generate a key yourself**, as `punk keys create` does.
- Cancel invites and revoke keys.

To keep `PUNK_API_KEY` out of the browser, create an admin key for this page with `punk keys create <name> --role admin`. You can revoke that one without changing `punkd`'s own.

- **An invite works once, within 3 days**, and never creates an admin key. Opening the link doesn't use it up, so link previews in a chat are harmless.
- **Whoever has the link can use it**, so send it privately. If someone finds that theirs was already used, revoke the key and invite them again under another name.
- **If the connection breaks while a key is generated**, the invite can be used up without anyone seeing the key. Revoke it and invite again, too. Reload `/keys` first: if the invite is still open there, its link still works.
- **Revoking an admin key doesn't cancel its invites.** If one leaks, check the open invites and the keys on this page as well.
- The page keeps the key you enter only until you reload or close it. Use it over `https://`.
- It is off while `PUNK_API_KEY` isn't set.

Each person can use their own key in Claude Code, and in the Claude app if their account has **Request headers**, a beta. On a Team or Enterprise plan of Claude, an Owner enters one key for the whole organization, so everyone's facts show that key's name.

### Browse facts in a web page

Open `/facts` on your `punkd`, and enter any key of your company. The page draws its facts as a tree: company, unit or function, team, and then topic, which is the first tag of a fact. If there is only one unit or team, the tree starts there. It changes nothing.

[Try it with a copy of our own facts](https://vsslog.dev/punk-records/demo/), without a key or a server.

![The facts of a company as a tree, with one of them open beside it](facts.png)

- Click a branch to open or close it, and a fact to read it. The tree shows the summary of each fact, or the start of its first sentence if it has none. Point at a fact for the first 8 characters of its ID.
- Beside a closed branch, each dot is a fact, filled if it is verified, and a dotted amber ring if it expires within 14 days. A phone shows only their number.
- **Columns** shows the same facts as lists, from scope to topic to fact, with the open fact beside them. The browser remembers which view you chose.
- An open fact shows its text, tags, and sources. In the tree, **Read more** has the rest of a long fact, and **Metadata & history** its full ID and what it replaced.
- A fact can use a little Markdown: `code`, **bold**, lists, and code blocks. Web addresses become links.
- **Branch by Repository** groups facts by the repository of the first file among their sources instead.
- **Show** keeps only facts that are verified, not verified, about to expire within 14 days, or that replaced an older one. A choice that no fact matches is left out.
- **Find a fact** matches words in the summary, content, and tags, and the start of an ID (at least 4 characters), not meaning as an agent's search does.
- An admin key and `PUNK_API_KEY` show every company, one at a time.
- Tick **Keep me signed in for a week** to open the page without the key for that long. That sign-in only reads facts. It ends early when you select **Sign out**, or when the key is revoked or `PUNK_API_KEY` changes. Don't use it in a browser you share. It needs `https://`, except on `localhost`.
- Otherwise the page keeps the key only until you reload or close it. Without `PUNK_API_KEY` on `punkd`, it asks for none.

### Review wider facts

A unit, function, or company fact reaches other teams' agents, so one stored with a member key waits until someone with a maintainer or admin key approves it. Until then, searches and listings leave it out.

```bash
punk review list                # what waits, oldest first, and what each would replace
punk review approve <fact-id>   # publish it, and retire the fact it replaces
punk review reject <fact-id>    # archive it
```

- Nobody is notified, so look at the list regularly. A fact nobody reviews is one nobody finds.
- Any maintainer in the company can review any of its proposed facts. The fact records which key decided, and when.
- Agents can't approve facts over MCP. Keep maintainer keys out of their settings, since an agent with a shell and such a key could run `punk review`.

### Use TLS beyond localhost

> [!WARNING]
> `punkd` serves plain HTTP. Anywhere other than your own machine, put it behind a TLS-terminating reverse proxy and give clients the `https://` address, so API keys are never sent in the clear.

Set `PUNK_API_KEY` as well. Without it, `/mcp` answers `403 Forbidden: invalid Host header` to requests that a proxy on the same machine passes on with a public `Host`. That keeps a web page from using `/mcp` on your laptop through a DNS name of its own. The REST API has no such check, so only a key protects it.

## Configuration

<div class="filterable" data-label="Filter environment variables">

| Variable | Default | Purpose |
| --- | --- | --- |
| `PUNK_ADDR` | `:8080` if `PUNK_API_KEY` is set, else `127.0.0.1:8080` | Listen address. An explicit value always wins; `punkd` logs a warning at startup if it is not a loopback address and there is no API key. The Docker image sets it to `:8080`. |
| `PUNK_STORAGE` | `postgres` if `DATABASE_URL` is set, `resp` if `RESP_URL` is, else `memory` | Where facts are stored: `postgres`, `resp` ([Redis or Tortoise](#use-redis-or-tortoise-instead-of-postgresql), experimental), or `memory`, which loses them on restart. Needed if both URLs are set. |
| `DATABASE_URL` | unset | PostgreSQL URL. |
| `RESP_URL` | unset | URL of a server that speaks the Redis protocol, such as `redis://localhost:6379`. |
| `PUNK_EXACT_SEARCH_MAX_FACTS` | `2500` | PostgreSQL only. Searches rank a scope with at most this many matching facts by exact distance, and larger scopes through the HNSW index, which can miss a few of the best facts. Raise it to search larger scopes exactly: 10,000 facts took about 34 ms in a test, against 23 through the index. Duplicate checks are always exact. |
| `PUNK_API_KEY` | unset | When set, every `/api/v1/*` and `/mcp` request needs `Authorization: Bearer <key>`, with this key or [one you created](#give-each-team-a-key). Only the two calls that take an [invite](api.md#invites) code, and signing out of `/facts`, need no key. Unset means no authentication, so `punkd` then listens only on loopback by default. Set it anywhere other than your laptop. |
| `EMBEDDING_PROVIDER` | `localhash` | `localhash` (tests and demos only), `openai`, `gemini`, or `ollama`. |
| `EMBEDDING_MODEL`, `EMBEDDING_DIMENSIONS` | per provider | Override the model and vector size. Changing either hides facts stored under the old ones until you run [`punk reembed`](cli.md#reembed). |
| `OPENAI_API_KEY`, `GEMINI_API_KEY` | unset | Provider credentials. |
| `OPENAI_BASE_URL`, `GEMINI_BASE_URL`, `OLLAMA_URL` | the provider's public endpoint; `http://localhost:11434` for Ollama | Provider endpoints, for proxies or self-hosted models. |
| `OLLAMA_TASK_PROMPTS` | `true` | Ollama only. Adds the query and document prompts that models such as `nomic-embed-text` were trained with, and stores facts under `<model>+prompts-v1`. Set `false` to keep facts stored by an earlier release searchable and deduplicated. See [Ollama task prompts](embeddings.md#ollama-task-prompts). |
| `PUNK_COMPANY`, `PUNK_TEAM`, `PUNK_UNIT`, `PUNK_FUNCTION`, `PUNK_USER`, `PUNK_SESSION_ID`, `PUNK_AGENT` | unset | Default caller context for `/mcp` sessions. `X-Punk-*` headers override it. REST calls ignore it. |

</div>

On start with PostgreSQL, `punkd` runs its migrations and creates the vector index for the configured dimension. It stops cleanly on `SIGINT` or `SIGTERM`.
