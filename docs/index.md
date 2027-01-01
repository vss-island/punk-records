# Punk Records

Shared memory for your AI agents. What one agent session learns, the next one finds, across your team, your unit, and your whole company.

<p align="center"><img src="punk-records.png" alt="" width="480"></p>

## What it does

::: cards

- [Finds facts by meaning](embeddings.md) Agents ask in plain language. Use OpenAI or Gemini embeddings, or run Ollama and keep everything on your own machines.
- [Knows your org](concepts.md) Facts belong to a team, unit, function, or company. A search covers all of yours and ranks closer scopes higher.
- [Works with your agent](connect-agents.md) Connect Claude Code, Cursor, VS Code, Codex, or any MCP client, over stdio or HTTP.
- [Stays current](guide.md#cite-and-verify) Cite the file or page behind a fact, check it later with one command, and correct, retire, or expire what no longer holds.

:::

## How it works

One session writes a self-contained fact. `punkd` embeds it, files it inside your org hierarchy, and returns the most relevant matches to the next session—while people can browse facts at `/facts`, review wider changes, and verify cited files.

![How Punk Records shares memory across agent sessions](diagrams/how-it-works.excalidraw)

## Explore the docs

::: cards

- [Getting started](getting-started.md) Run `punkd` locally, load an example org, and connect your first agent in minutes.
- [Run punkd](run-punkd.md) Deploy with Docker, PostgreSQL, team API keys, invites, and fact review.
- [Using the tools well](guide.md) Search habits, scope choices, verification, and suggested agent instructions.
- [Architecture](architecture.md) Visual overview and deep dives on search, lifecycle, storage, and security.

:::
