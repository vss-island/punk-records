# Punk Records

Shared memory for your AI agents. What one agent session learns, the next one finds, across your team, your unit, and your whole company.

<figure><img src="punk-records.png" alt="A glass apple full of connected points of light floats above an island. Streams of light link it to the satellites around it." width="1344" height="756"></figure>

<div>
<h2 id="one-brain-many-agents">One brain, many agents</h2>
<p>In <em>One Piece</em>, Dr. Vegapunk keeps all he knows in Punk Records, a giant brain that his satellites sync with. Here, the satellites are your agents.</p>
<p>Without it, every session starts from zero, and finds out again what another one knew yesterday.</p>
</div>

## How it works

::: steps

1. **One agent learns something**

   While it works on checkout, it finds a limit that isn't obvious, and stores it as a fact:

   > Checkout service requires pgxpool max 20 connections per pod

2. **Punk Records files it**

   The fact belongs to the checkout team, and is indexed by its meaning.

3. **The next agent finds it**

   Days later, another session is asked to raise the pool size. It searches first:

   > how many pgxpool connections per pod

   The fact comes back, so it knows the limit before it changes anything.

:::

![How Punk Records shares memory across agent sessions](diagrams/how-it-works.excalidraw)

## What it does

::: cards

- [Finds facts by meaning](embeddings.md) Agents ask in plain language. Use OpenAI or Gemini embeddings, or run Ollama and keep everything on your own machines.
- [Knows your org](concepts.md) Facts belong to a team, unit, function, or company. A search covers all of yours and ranks closer scopes higher.
- [Works with your agent](connect-agents.md) Connect Claude Code, Cursor, VS Code, Codex, or any MCP client, over stdio or HTTP.
- [Stays current](guide.md#cite-and-verify) Cite the file or page behind a fact, check it later with one command, and correct, retire, or expire what no longer holds.

:::

## Try it

With Git and Docker, this starts the server, a database, and a local embedding model. You need no API keys:

```bash
git clone https://github.com/vss-island/punk-records.git
cd punk-records
docker compose --profile ollama up -d
```

Then [load the example org and connect an agent](getting-started.md).

## Explore the docs

::: cards

- [Getting started](getting-started.md) Run `punkd` locally, load an example org, and connect your first agent.
- [Run punkd](run-punkd.md) Deploy with Docker, PostgreSQL, team API keys, invites, and fact review.
- [Using the tools well](guide.md) Search habits, scope choices, verification, and suggested agent instructions.
- [Architecture](architecture.md) Visual overview and deep dives on search, lifecycle, storage, and security.

:::
