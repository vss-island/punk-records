# Security, auth, and MCP transports

Punk Records separates *who can read* from *who can change what everyone relies on*. Every caller—local stdio agent, remote HTTP agent, CLI operator, or browser UI—passes through the same authentication and capability-scoping layer inside `punkd`.

![Authentication, RBAC capability boundaries, and MCP transport architecture](diagrams/security-boundaries.excalidraw)

## Dual MCP transport and the shared `Backend` seam

Both MCP transports expose the exact same 8 tools via [`internal/mcpserver/`](../internal/mcpserver/server.go) and share the `mcpserver.Backend` interface ([ADR-0005](adr/0005-dual-mcp-transport-and-shared-http-backend.md)):

| Transport | Entrypoint | Holds DB/embedder secrets? | Session state | Scaling |
| --- | --- | --- | --- | --- |
| **stdio (`punk-mcp`)** | [`cmd/punk-mcp/main.go`](../cmd/punk-mcp/main.go) | No — forwards over HTTP via `api.Client`; logs strictly to `stderr` | Stateless adapter | Any number of `punkd` replicas |
| **Streamable HTTP (`/mcp`)** | [`internal/mcpserver/http.go`](../internal/mcpserver/http.go) | Runs inside `punkd` | Stateful session in one pod's memory | Keep `replicaCount: 1` when agents use `/mcp` directly |

Notice what is **intentionally missing** from `mcpserver.Backend`: there is no method to approve or reject proposed facts, manage API keys or invites, apply org manifests, or trigger `reembed`. Those operations exist only in the REST API and `punk` CLI, keeping the tool surface exposed to agents narrow by construction.

Every `/mcp` call also passes through the `publicErrors` wrapper in [`internal/mcpserver/http.go`](../internal/mcpserver/http.go): `4xx` errors return actionable guidance directly to the agent, while `5xx` internal failures (such as upstream embedder URLs or database errors) are logged server-side and replaced with a generic message.

## Authentication and startup safety guards

When `PUNK_API_KEY` is configured, [`internal/api/auth.go`](../internal/api/auth.go) wraps every `/api/v1/*` and `/mcp` route in `requireAuth` ([ADR-0021](adr/0021-team-keys-and-fact-review.md)):

1. Extract `Authorization: Bearer <token>`.
2. Compare against `PUNK_API_KEY` using `subtle.ConstantTimeCompare`. A match yields `domain.RootPrincipal()`.
3. Otherwise hash the token with SHA-256 and look it up in `api_keys` (plaintext key secrets are never stored in the database). Revoked keys are rejected immediately with `401 Unauthorized`.

Requests that `/facts` makes may carry a read-only [session cookie](#one-time-invites-and-embedded-browser-pages) instead. Only four categories bypass Bearer authentication by design:

- Health probes: `GET /healthz` and `GET /readyz`
- Static browser shells: `/facts`, `/keys`, and `/join` (embedded via `go:embed`, containing no org data)
- Invite-code endpoints: `POST /api/v1/invites/look-up` and `POST /api/v1/invites/use`, where the one-time invite code in the POST body is the proof (never passed in the URL query string so it stays out of proxy logs)
- Signing out: `DELETE /api/v1/session`, which only removes the browser's cookie

To prevent accidental misconfiguration, `punkd` enforces three **startup safety guards**:

- **Loopback default when unauthenticated**: without `PUNK_API_KEY`, `punkd` binds to `127.0.0.1:8080` by default and logs a warning if `PUNK_ADDR` overrides it to a non-loopback address.
- **Refuses to drop auth with active keys**: if named keys exist in the database, `punkd` refuses to start with an empty `PUNK_API_KEY`.
- **Refuses key reuse as root key**: if `PUNK_API_KEY` matches the SHA-256 hash of any named key created via `punk keys create`, `punkd` refuses to start so a team's agents never accidentally gain admin access.

## Capability-scoped service (`Service.As`) and context precedence

Once authenticated, `api.Server` turns the request's token into a `domain.Principal` (`admin`, `maintainer`, or `member` bound to one company and team) and calls `s.svc.As(principal)` ([`internal/service/access.go`](../internal/service/access.go)). That returns a lightweight shallow copy of `Service` scoped to that principal—so REST, the CLI, and both MCP transports enforce the exact same authorization rules. A zero `Principal` (e.g., an unauthenticated context) is denied everything.

Caller context fields come from the first source that sets them:

| Path | 1st priority | 2nd priority | 3rd priority |
| --- | --- | --- | --- |
| **REST (`/api/v1/*`)** | Request body or query params | `X-Punk-*` headers | *(none — `PUNK_*` defaults never apply to REST)* |
| **MCP over `/mcp`** | Tool arguments | Session `X-Punk-*` headers | `punkd`'s `PUNK_*` environment defaults |
| **MCP over stdio (`punk-mcp`)** | Tool arguments | `punk-mcp`'s `PUNK_*` env defaults | *(none)* |

For **member** and **maintainer** keys, `Principal.Confine` overrides this slightly for safety:

- The key always supplies its own `company`—any attempt to name a different company returns `403 Forbidden`.
- It supplies its own `team` when nothing explicitly names a team or unit.
- It **never** inherits `company`, `team`, `unit`, or `function` from `punkd`'s `PUNK_*` defaults.

## One-time invites and embedded browser pages

`punkd` serves three self-contained web pages directly from [`internal/api/pages.go`](../internal/api/pages.go) ([ADR-0034](adr/0034-invites-and-key-pages.md), [ADR-0035](adr/0035-facts-tree-page.md)):

- **`/facts`**: read-only tree browser backed by `GET /api/v1/facts/tree` (shortened 200-char summaries and contents). Any valid key works; keys live only in browser memory until reload, unless someone chooses to stay signed in for a week. They then get a signed, `HttpOnly` cookie that opens only the page's own `GET` requests, never a change or `/mcp`, and that ends with its key ([ADR-0040](adr/0040-stay-signed-in-to-facts.md)).
- **`/keys`**: admin/root console to mint keys directly, create invite links, cancel open invites, and revoke keys. Disabled (`404`) when `punkd` runs without `PUNK_API_KEY`.
- **`/join#<code>`**: one-time invite redemption page. Keeping the secret code in the **URL fragment** (`#...`) ensures browsers never send it in HTTP requests or referrer headers. Invites expire after 3 days, never mint `admin` keys, and are safe against chat link previews because loading the page only calls `look-up`, not `use`.

Every embedded page sends strict defensive headers:

```text
Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'
Referrer-Policy: no-referrer
Cache-Control: no-store   (fonts cached for 24h)
X-Content-Type-Options: nosniff
```

## Network and prompt-injection hardening

- **DNS-rebinding protection and session binding** ([`internal/mcpserver/http.go`](../internal/mcpserver/http.go)):
  - When `PUNK_API_KEY` is **unset**, `/mcp` enables the MCP SDK's localhost `Host`-header guard so a malicious web page cannot rebind a DNS name to your laptop and drive local MCP tools (`403 Forbidden: invalid Host header`).
  - When `PUNK_API_KEY` is **set**, `/mcp` disables that localhost check (so reverse proxies like Render and Ingress work cleanly) and instead binds every MCP session to the `Principal.ID` that opened it via `auth.RequireBearerToken`. Another key trying to reuse a session ID receives `403`.
- **Untrusted-fact formatting and quoting** ([ADR-0016](adr/0016-provenance-in-mcp-result-text.md)): facts are written by agents and people across the org, so Punk Records treats stored text as untrusted data. MCP result lines quote and escape stored text so it cannot forge extra lines or metadata fields. Provenance distinguishes verified facts (`key` was authenticated by `punkd`) from unverified claims (`by`, `agent`, and `verified` are whatever the caller claimed).
- **Compact MCP outputs** ([ADR-0027](adr/0027-smaller-search-results-over-mcp.md), [ADR-0030](adr/0030-smaller-fact-lists-over-mcp.md)): `search_facts` and `list_facts` truncate content above 500 characters and strip non-essential fields from `StructuredContent` to save model context and limit prompt-injection surface; `get_fact` and REST return full facts.
- **Terminal output safety**: `punk` sends all human-readable text and errors through `printText` ([`internal/cli/text.go`](../internal/cli/text.go)), escaping control, bidi, and invisible Unicode characters so stored text cannot manipulate your terminal. JSON, YAML, and exports remain raw.

## Next steps

- [Architecture overview](architecture.md) — system topology and package map
- [Search and ranking](architecture-search.md) — weighted cascade and guarded HNSW
- [Fact lifecycle and sync](architecture-lifecycle.md) — secret checks, dedup, and history chains
- [Run punkd](run-punkd.md#who-can-do-what) — role matrix and operational setup
