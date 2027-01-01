# Getting started

Run Punk Records on your machine, load a small example org, and connect an agent. To use a `punkd` that runs already, you only need to [install the tools](install.md).

You need Git and Docker. [Go](https://go.dev/dl/) works instead of Docker for a quick trial.

::: steps

1. **Start `punkd`**

   ```bash
   git clone https://github.com/vss-island/punk-records.git
   cd punk-records
   ```

   ::: code-group

   ```bash [Docker (recommended)]
   # Starts PostgreSQL, Ollama, and punkd with no API keys.
   # The first run downloads the images and an embedding model.
   docker compose --profile ollama up -d
   ```

   ```bash [Local Go (in-memory)]
   # Keeps facts in memory until stopped; matches shared words, not meaning.
   # Leave this running and use a second terminal for the next steps.
   EMBEDDING_PROVIDER=localhash go run ./cmd/punkd
   ```

   :::

   Either way, `punkd` listens on `http://localhost:8080`.

2. **Install the tools**

   You need the `punk` CLI and the `punk-mcp` adapter that agents use.

   ::: code-group

   ```bash [Homebrew]
   brew tap vss-island/punk-records https://github.com/vss-island/punk-records
   brew install vss-island/punk-records/punk
   ```

   ```bash [curl (~/.local/bin)]
   curl -fsSL https://vss-island.github.io/punk-records/install.sh | sh
   ```

   :::

   [Install the tools](install.md) covers Windows, Go, and other choices.

3. **Load the example org**

   Facts belong to a place in your org, so the org comes first. The example has one company, `acme`, with a few teams:

   ```bash
   punk org apply -f examples/org.yaml
   ```

   Tell `punk` who you are acting as, then import four example facts:

   ```bash
   export PUNK_COMPANY=acme PUNK_TEAM=checkout PUNK_FUNCTION=engineering
   punk import -f examples/facts.jsonl
   punk doctor
   ```

   Every line of `punk doctor` should say `[OK]`.

4. **Search and store**

   ```bash
   punk search "how many pgxpool connections per pod"
   ```

   ```text
   1. [team:checkout | score=0.511 sim=0.538] Checkout service requires pgxpool max 20 connections per pod
      id=3e0d5cc6-ffa9-44b1-a109-8de882c59f96 tags=postgres,checkout
      created=2026-12-25
   ```

   Your scores and IDs will differ. The score is a little below the similarity because nobody has [verified](concepts.md#sources-and-verification) this fact yet.

   Now store a fact of your own:

   ```bash
   punk store "Checkout retries Stripe webhooks for 24 hours" --tags stripe,webhooks
   ```

   It goes to your team, `checkout`. Search as another team and you won't find it, but you will find facts shared across the unit:

   ```bash
   punk search "when are production deploys frozen" --team refunds
   ```

   [Concepts](concepts.md) explains who sees what.

5. **Connect an agent**

   Print the config for your client:

   ```bash
   punk init --client claude   # or: cursor, vscode, codex, http
   ```

   For Claude Code, run the command it prints. For the others, paste the output into the client's MCP config; [Connect agents](connect-agents.md) says where each one lives.

   Then ask your agent something like "search punk records for our deploy freeze". It should answer from the fact you imported.

:::

## Next steps

- [Run punkd for a team](run-punkd.md#run-it-for-a-team), with an API key and a real database
- [Model your own org](model-your-org.md)
- [Use the tools well](guide.md), and give your agents the [suggested instructions](guide.md#suggested-agent-instructions)
- [Explore the architecture](architecture.md) to see how search, storage, and security fit together
