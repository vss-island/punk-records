# Host it for free

This puts `punkd` online for you or a small team, on the free plans of three services:

| Service | What it does | Free allowance each month |
| --- | --- | --- |
| [Render](https://render.com/docs/free) | Runs `punkd` and gives it an `https://` address | 750 hours, 5 GB of traffic |
| [Neon](https://neon.com/docs/introduction/plans) | Keeps the facts in PostgreSQL | 100 CU-hours (400 hours at the smallest size), 1 GB of storage, 5 GB of traffic |
| [Gemini API](https://ai.google.dev/gemini-api/docs/pricing) | Turns text into vectors for search | Limited requests per minute and per day, shown in [AI Studio](https://aistudio.google.com/) |

The allowances were checked in December 2026, and can change.

**What it's not for:**

- **Confidential facts.** Google can use what you send on Gemini's free plan to improve its products. [Its terms](https://ai.google.dev/gemini-api/terms) say it doesn't if you're in the EEA, Switzerland, or the UK.
- **Teams in the EEA, Switzerland, or the UK.** The same terms allow only the paid plan for an app you make available to people there. Read them before you share your `punkd`, or use [another provider](embeddings.md).
- **Instant answers.** Render puts `punkd` to sleep after 15 minutes without requests. The next one takes about a minute.
- **Facts you can't lose.** Neon's free plan keeps 6 hours of history. Save a copy now and then with [`punk export`](cli.md).

## Avoid charges

Don't add a payment card to any of the three. Without one, a used-up allowance stops something instead of costing money:

- **Render** suspends the service until the next month. With a card, it bills extra traffic. Render sometimes asks for a card to check who you are. If it does and you want to rule out charges, stop there.
- **Neon** suspends the database until the next month when the hours or traffic run out, and refuses new facts when the storage is full. It deletes nothing.
- **Gemini** refuses requests until the limit resets. Storing and searching then fail with a `503`. Leave billing off for the Google project that your key belongs to.

## Set it up

1. **Neon**: create a project in **AWS Europe (Frankfurt)**, close to the Render region below. Select **Connect**, turn **Connection pooling** off, and copy the connection string. `punkd` needs the direct connection, whose host has no `-pooler` in it. In the copied string, change `sslmode=require` to `sslmode=verify-full`, so that `punkd` checks that it talks to Neon, and leave the rest as it is. To make the hours last, set the compute's maximum size to 0.25 CU.
2. **Gemini**: create an API key in [AI Studio](https://aistudio.google.com/api-keys).
3. **Render**: open [this Blueprint](https://render.com/deploy?repo=https://github.com/vss-island/punk-records), paste the connection string as `DATABASE_URL` and the key as `GEMINI_API_KEY`, and deploy.

The Blueprint is [`render.yaml`](https://github.com/vss-island/punk-records/blob/main/render.yaml). It runs the latest released image on the free plan in Frankfurt, and generates `PUNK_API_KEY`, which opens everything. To use another region, copy the file to a repository of your own and change `region` there. Render can't move a service later.

When the deploy is live, copy `PUNK_API_KEY` from the service's **Environment** page and check it from your machine with [`punk`](install.md), using your service's address:

```bash
export PUNK_URL=https://punk-records-xxxx.onrender.com
export PUNK_API_KEY=...
punk doctor
```

Then [model your org](model-your-org.md), and [give each team its own key](run-punkd.md#give-each-team-a-key) rather than this one. To let people generate their own, [send them an invite](run-punkd.md#invite-people-from-a-web-page) from the `/keys` page of your service.

The address is public. Without a key, nobody can read or store facts, but requests from strangers still wake `punkd` and Neon. Many of them could use up the month's hours, which stops the server and costs nothing.

## Connect agents

Use [`punk-mcp`](connect-agents.md) with the `https://` address as `PUNK_URL` and the team's key. It waits up to 90 seconds, which is long enough for Render to wake `punkd`. Codex stops a call after 60 seconds, unless you set `tool_timeout_sec` as in [its example](connect-agents.md#codex). Before v0.6.0 it gave up after 30 seconds, so the first call after a pause fails, and works if the agent tries again a minute later. If storing a fact fails that way, search for it before storing it again, as `punkd` may have saved it after the agent stopped waiting.

An agent that connects to `/mcp` directly needs `punkd` v0.6.0 or later, as older versions refuse such requests on Render with `403 Forbidden: invalid Host header`. It also has to wait that long itself. Claude Code gives a server 30 seconds, so start it with `MCP_TIMEOUT=90000`. A connection also ends when `punkd` falls asleep, and the agent may have to reconnect.

## Keep it running

- **Upgrade**: Render doesn't fetch new releases by itself. Select **Manual Deploy > Deploy latest reference**. If you publish the releases, [let GitHub do it](#deploy-each-release).
- **Go back to an older version**: see [below](#go-back-to-the-previous-version).
- **Health check**: leave it at `/healthz`. `/readyz` asks the database every few seconds, so Neon would never sleep and would run out of hours.
- **Other free services**: the 750 hours are for all free services in your Render workspace together. One service can't use them up, as a month has at most 744.

## Deploy each release

This is for whoever publishes the image that the service runs: the maintainers of this repository, or of a fork with releases and a service of its own. After each stable release, [the release workflow](https://github.com/vss-island/punk-records/blob/main/.github/workflows/release.yml) can tell Render to run the new image, and wait until it is live. If Render refuses or the deploy fails, the workflow's **render** job fails. When a new version doesn't start, Render keeps the old one running.

1. In Render, [create an API key](https://dashboard.render.com/u/settings?add-api-key) for the service's workspace. Under **Deploys**, select **Run**, and leave every other permission unset. The key can then start, cancel, and roll back deploys in that workspace, and can't read environment variables.
2. In the GitHub repository, open **Settings > Secrets and variables > Actions**. On the **Secrets** tab, add the key as a repository secret named `RENDER_API_KEY`.
3. On the **Variables** tab, add a repository variable named `RENDER_SERVICE_ID`. The ID starts with `srv-`, and is in the address of the service's page on Render.

Without these two, the job does nothing. It also skips pre-releases, and releases older than the newest one. To turn it off, delete both.

## Go back to the previous version

On the service's page on Render, open **Deploys**, find the last deploy that worked, and select **Rollback**. This works however the version was deployed.

- **Until the bad release is fixed**, don't select **Deploy latest reference** or change the service's settings, as either can deploy the latest release again. The next stable release replaces the version you went back to.
- **The database stays as it is.** An older `punkd` starts on a database that a newer one has upgraded, but check the release's notes in case they say otherwise.
