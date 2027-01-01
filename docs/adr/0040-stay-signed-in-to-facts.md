# ADR-0040: Stay Signed In to the Facts Page

- **Status**: Accepted (amends [ADR-0034](0034-invites-and-key-pages.md) and [ADR-0035](0035-facts-tree-page.md))
- **Date**: 2027-01-01

## Context

`/facts` forgot the key at every reload, so people had to find and paste it each time, which is worst on a phone. ADR-0034 decided against a session cookie for the admin key, because it leaves a credential in the browser and needs protection against other sites. `/facts` only reads, so a credential for it can do much less.

## Decision

1. **Whoever enters a key at `/facts` can choose to stay signed in for a week.** `POST /api/v1/session` then sets a cookie. After a week the key is needed again, however often the page was used. The choice is off at first.
2. **The cookie only reads.** It opens the requests that `/facts` makes: the list of companies, the tree, one fact, and the session itself. Every other route, `/mcp` included, still needs a key, and ignores the cookie. So another site has no change to trigger with it, and a stolen one can't change facts or create keys.
3. **Nothing is stored for it.** It holds the SHA-256 of the key, when it ends, and a signature. `punkd` looks the key up by that hash on every request, as it does for a key, so revoking the key ends the session at once. The hash can't be used as a key. For `PUNK_API_KEY` the cookie only says so.
4. **The signature's key is derived from `PUNK_API_KEY`**, so sessions survive a restart and work with several replicas, and changing `PUNK_API_KEY` ends them all. The derivation is slow (PBKDF2, 600,000 rounds), because people with a member key could otherwise use their own cookie to guess a weak `PUNK_API_KEY` quickly.
5. **The cookie is `HttpOnly`, `Secure`, and `SameSite=Strict`**, and has no `Path`, so browsers send it only under `api/v1/`, also behind a proxy that serves `punkd` under a path.
6. **`/keys` still asks for the key each time.** It gives and takes away access. Both pages now let password managers save and fill in the key.

## Rationale & Trade-offs

- **Pros**: No table, dependency, or setting, and it works with every store.
- **Cons / Trade-offs**:
  - Anyone who uses the browser during that week can read the company's facts.
  - **Sign out** removes the cookie from the browser. A copy of it would work until it ends, or the key is revoked.
  - The first session after a start costs the slow derivation once.
  - Without `https://` the choice isn't offered, except on `localhost`. Safari doesn't keep the cookie there.

## Alternatives Considered

- **Passkeys**: no key to paste, and good enough for `/keys` too. They need a table in every store, a new dependency, and a fixed public address. They can still be added.
- **The key in `localStorage`**: any script on the page could read it, and it does everything the key does.
- **Sessions in the database**: signing out could end one everywhere, but every store would need them. In memory, they would end whenever a free host sleeps.
- **A link that shows facts until it expires**: whoever gets the link can read everything.

## References

- [`internal/api/session.go`](../../internal/api/session.go), [`internal/api/web/facts.js`](../../internal/api/web/facts.js)
