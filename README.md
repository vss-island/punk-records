# Punk Records

[![Documentation](https://img.shields.io/badge/docs-vsslog.dev-blue)](https://vsslog.dev/punk-records/)
[![CI status](https://github.com/vss-island/punk-records/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/vss-island/punk-records/actions/workflows/test.yml?query=branch%3Amain)
[![Latest release](https://img.shields.io/github/v/release/vss-island/punk-records)](https://github.com/vss-island/punk-records/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/vss-island/punk-records?logo=go&logoColor=white&color=00add8)](https://github.com/vss-island/punk-records/blob/main/go.mod)
[![License](https://img.shields.io/github/license/vss-island/punk-records)](https://github.com/vss-island/punk-records/blob/main/LICENSE)

![Punk Records](docs/punk-records.png)

A shared, embedding-backed knowledge store in Go + PostgreSQL (`pgvector`) — named after Vegapunk's shared cloud brain — so agent sessions can sync discoveries and make them searchable across your organization's matrix hierarchy.

**[Try the demo](https://vsslog.dev/punk-records/demo/)**: the facts page, with a copy of the facts that our own agents stored and one example that expires.

## Matrix Hierarchy & Search Cascade

```
company (e.g. "acme")                         [weight: 0.78]
 ├── unit (e.g. "payments")                   [weight: 0.90]
 │    └── team (e.g. "checkout")              [weight: 1.00]
 └── function (cross-cutting, "engineering")  [weight: 0.85]
```

- **Tree + Cross-Cutting Axis**: Every `team` belongs to one `unit` under a `company`. Passing a `team` automatically resolves its parent `unit`. `function` (`engineering`, `product`, `ops`, etc.) cuts across units inside the same `company`.
- **Weighted Upward Cascade (default)**: Searching checks every scope along the caller's path (`team`, `unit`, `function`, `company`), runs a per-scope top-K vector search so large company corpora never crowd out team facts, and ranks by `cosine_similarity * scope_weight * verification_weight`, where a fact nobody has verified weighs `0.95`.
- **Team-Only Mode**: Set `team_only: true` on search requests (or `POST /api/v1/facts/search`) to restrict strictly to the caller's team.

## Components

- **`cmd/punkd`**: Shared HTTP REST API + Streamable HTTP MCP server (`/mcp`). Uses PostgreSQL + `pgvector` (auto-runs [`migrations/`](migrations/) and creates an HNSW index for dimensions `<= 2000`), or falls back to an in-memory store when neither `DATABASE_URL` nor `RESP_URL` is set. [Redis or Tortoise](docs/run-punkd.md#use-redis-or-tortoise-instead-of-postgresql) can replace PostgreSQL, which is experimental.
- **`cmd/punk-mcp`**: Lightweight stdio MCP server for local agent clients (Claude Code, Cursor, Antigravity) that forwards tool calls to `punkd` with session org defaults.
- **`cmd/punk`**: Operator & developer CLI for declarative org sync (`org apply` / `org show`), diagnostics (`doctor`), MCP config generation (`init`), terminal search/store/list/get/archive/verify, a local copy that shows what changed (`pull`), and bulk `import`/`export`.

## Quickstart

**Option A — One-command local semantic search (PostgreSQL + `pgvector` + Ollama + `punkd`):**
```bash
docker compose --profile ollama up -d
```
This pulls `embeddinggemma` (621 MB) into Ollama automatically and exposes `punkd` on `http://localhost:8080` with real semantic embeddings and zero API keys. It runs the latest released image; add `--build` to run your checkout. Set `OLLAMA_EMBED_MODEL=all-minilm` for a smaller, faster CPU model (for unlisted custom models whose output size isn't 768, also set `EMBEDDING_DIMENSIONS`).

**Option B — Run `punkd` locally with Go:**
1. **Start PostgreSQL with `pgvector`**:
   ```bash
   docker compose up -d postgres
   ```

2. **Start `punkd`** (using `localhash` for quick local testing, or configure `openai` / `gemini` / `ollama`):
   ```bash
   export DATABASE_URL="postgres://punkrecords:punkrecords@localhost:5432/punkrecords?sslmode=disable"
   export EMBEDDING_PROVIDER=localhash
   go run ./cmd/punkd
   ```

3. **Seed your org hierarchy** (declaratively with `punk`, or via REST):
   ```bash
   go run ./cmd/punk org apply -f examples/org.yaml
   ```
   Or import starter facts and verify your setup:
   ```bash
   export PUNK_COMPANY=acme PUNK_TEAM=checkout PUNK_FUNCTION=engineering
   go run ./cmd/punk import -f examples/facts.jsonl
   go run ./cmd/punk doctor
   go run ./cmd/punk search "how many pgxpool connections per pod"
   ```

4. **Generate MCP client config**:
   ```bash
   go run ./cmd/punk init --client claude   # or: cursor, vscode, codex, http
   ```

## Embedding Providers

| Provider | `EMBEDDING_PROVIDER` | Required Env Vars | Default Model & Dim |
| --- | --- | --- | --- |
| Local Hash (dev/test only) | `localhash` | none | `localhash-v1-256` (256) |
| OpenAI | `openai` | `OPENAI_API_KEY` | `text-embedding-3-small` (1536) |
| Google Gemini | `gemini` | `GEMINI_API_KEY` | `gemini-embedding-001` (768) |
| Ollama (local) | `ollama` | `OLLAMA_URL` (default `http://localhost:11434`) | `embeddinggemma` (768) |

Override defaults with `EMBEDDING_MODEL` and `EMBEDDING_DIMENSIONS`. Note: facts are matched only against embeddings created with the same `embedding_model` and `embedding_dim`.

See [Embedding providers](docs/embeddings.md) for Ollama task prompts (read it before upgrading a deployment that uses Ollama) and CPU benchmarks.

## MCP Client Configuration

Install `punk` and `punk-mcp` with Homebrew or `curl` ([other ways](docs/install.md)):
```bash
brew tap vss-island/punk-records https://github.com/vss-island/punk-records
brew install vss-island/punk-records/punk
# or
curl -fsSL https://vss-island.github.io/punk-records/install.sh | sh
# or from a local checkout (writes ./bin/punk-mcp; use its full path or add bin/ to PATH):
make build
```

Both `punkd` and `punk-mcp` send built-in MCP server `instructions` and tool annotations (`readOnlyHint` on `search_facts`, `list_facts`, `get_fact`, and `get_org_hierarchy`), so clients can auto-approve memory lookups and guide agents without extra prompting.

Print the config for your client, filled in from your `PUNK_*` variables:
```bash
punk init --client claude   # or: cursor, vscode, codex, http
```

[Connect agents](docs/connect-agents.md) has ready-made configs for Claude Code, Cursor, VS Code, Codex, and Streamable HTTP.

### Exposed MCP Tools
- `search_facts` *(read-only)*: Weighted upward cascade across `team > unit > function > company` (or `team_only: true`).
- `store_fact`: Store a fact (defaults to `team` scope; needs a short `summary`; supports `dedup_mode`: `allow`, `skip`, `supersede`, plus `sources`, `ttl_hours`, and `supersedes_fact_id`).
- `list_facts` *(read-only)*: List active facts in a scope.
- `get_fact` *(read-only)*: Fetch one fact by UUID, with its full content, provenance, status, and history of replacements.
- `archive_fact`: Archive an outdated fact by UUID.
- `verify_fact`: Record that you checked a fact and it still holds.
- `set_summary`: Give a fact that has no summary one.
- `get_org_hierarchy` *(read-only)*: Inspect available units, teams, functions, and session defaults.

## Development & Tests

```bash
make vet
make test              # domain, store contract (memory), service, transport; no database
make up                # PostgreSQL + pgvector in Docker
make test-integration  # store contract against PostgreSQL
make test-resp         # store contract and e2e against a running Redis or Tortoise
make test-e2e          # real punkd + punk-mcp binaries
make eval              # score search quality with your embedding model
make docker-build docker-smoke  # build the image and smoke-test it
make helm-lint         # check the Helm chart
make helm-smoke        # install the chart and the image in a throwaway kind cluster
```

### Building with Please (`please.build`)

Punk Records ships with a pinned `.plzconfig`, `pleasew` wrapper, `please-build/go-rules`, and `puku`-managed `BUILD` files so teams using [Please](https://please.build) (e.g. Thought Machine) can build, test, or consume `//cmd/punkd`, `//cmd/punk-mcp`, and `//cmd/punk` directly:

```bash
./pleasew build //cmd/...          # builds punkd, punk-mcp, and punk hermetically
./pleasew test //...               # runs unit, property, and e2e tests
./pleasew puku sync -w             # sync go.mod changes into third_party/go/BUILD
./pleasew puku fmt //...           # regenerate/format Go BUILD files
./pleasew puku lint                # verify BUILD files are up to date
```

See [Testing](docs/testing.md) for the test layers and how to work with the property tests.

### Releases

Before tagging, add a `## v1.2.3` section to [the changelog](CHANGELOG.md); it becomes the top of the GitHub Release notes. Pushing a tag such as `v1.2.3` runs [the release workflow](.github/workflows/release.yml), which smoke-tests the image and publishes `ghcr.io/vss-island/punk-records:1.2.3`, `:1.2` and `:latest` for `linux/amd64` and `linux/arm64`, then the Helm chart as `ghcr.io/vss-island/charts/punk-records:1.2.3`. If [Render is set up](docs/free-hosting.md#deploy-each-release), a stable release is then deployed there. The same tag runs [a separate workflow](.github/workflows/release-binaries.yml) that attaches the prebuilt archives to a GitHub Release; the two do not wait for each other, so check that both passed. GitHub makes a new container package private, so after the first release of the image or the chart, set its visibility to public in the package settings (this can't be undone). Dependabot opens weekly PRs for GitHub Actions and the Dockerfile's base images. Go modules are updated by hand, followed by `./pleasew puku sync -w`.

## Documentation & ADRs

The user docs are published at <https://vss-island.github.io/punk-records/>. The site is made with [Kozuki](https://github.com/vss-island/kozuki): `kozuki build` writes it to `dist/docs`, and `kozuki check` only looks for broken links.

**Using Punk Records**

- [Getting started](docs/getting-started.md)
- [Concepts](docs/concepts.md)
- [Run punkd](docs/run-punkd.md), [Run on Kubernetes](docs/kubernetes.md), [Host it for free](docs/free-hosting.md), [Embedding providers](docs/embeddings.md), and [Model your org](docs/model-your-org.md)
- [Connect agents](docs/connect-agents.md) and [Using the tools well](docs/guide.md)
- [CLI](docs/cli.md) and [HTTP & MCP API](docs/api.md) reference
- [Architecture](docs/architecture.md): [search and ranking](docs/architecture-search.md), [fact lifecycle and sync](docs/architecture-lifecycle.md), [data model and storage](docs/architecture-storage.md), and [security and transports](docs/architecture-security.md)
- [Troubleshooting](docs/troubleshooting.md)

**Working on Punk Records** (not on the site)

- [Testing](docs/testing.md)
- [Domain Context & Invariants](CONTEXT.md)
- [Architecture Decision Records (ADRs)](docs/adr/README.md)

## License

[MIT](LICENSE)
