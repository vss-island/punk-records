# ADR-0034: Invites and Pages to Create Keys

- **Status**: Accepted (amends [ADR-0021](0021-team-keys-and-fact-review.md))
- **Date**: 2026-12-31

## Context

Only `punk keys create` makes keys. Whoever runs a server has to install `punk`, create a key for each person, and send it to them, and a key in a chat works for as long as anyone can read the chat. Signing in with an account elsewhere was ruled out for now.

## Decision

1. **An invite creates one key.** An admin chooses the key's name, role, and team, and gets a link. Whoever opens it can generate that key, once, within 3 days. The role is member or maintainer, never admin.
2. **The code is 32 random bytes, and only its SHA-256 is stored**, as for keys. Creating the key and closing the invite is one transaction, so an invite can't create two keys. `RejectSecrets` recognises codes.
3. **The code is after the `#` in the link.** Browsers don't send that part. The page removes it from the address bar and sends it in a request body. Looking at an invite doesn't use it up, so a chat's link preview can't.
4. **`punkd` serves two static pages**, `/keys` for admins and `/join` for invites. They hold no data and use the REST API like any client.
5. **The admin key stays in the page's memory.** There is no cookie or session, so other sites have nothing to misuse, and nothing is left behind after a reload.
6. **The pages run only `punkd`'s own files**, by their Content-Security-Policy. They can't be framed, aren't cached, and send no referrer. Text from the API is never put into HTML.
7. **Both are off without `PUNK_API_KEY`**, since keys mean nothing then.

## Rationale & Trade-offs

- **Pros**: People get a key without `punk` or a terminal, and what is sent in a chat is worthless once used. No new dependency, build step, or setting.
- **Cons / Trade-offs**:
  - Whoever gets the link first gets the key. The invited person then sees that it was used, and an admin has to revoke it.
  - If the answer with the new key is lost, the invite is used up. The key has to be revoked, and its name can't be used again.
  - A key created this way has the same limits as any other: on a Team or Enterprise plan, the Claude app sends one key for the whole organization.
  - Revoking an admin key leaves the invites it created open, as it leaves the keys.
  - An unknown code costs a database lookup, as an unknown key does. There is no rate limit. Codes can't be guessed. The two calls that need no key read at most 1 KiB, for at most 10 seconds.

## Alternatives Considered

- **Only the page for admins**: smaller, but the key itself still goes through a chat.
- **Sign-in with OAuth**: the way to separate people in the Claude app on every plan, but much more to build and to keep safe. Invites could later let people in there too.
- **A session cookie after entering the admin key**: survives a reload, but needs protection against other sites and leaves a credential in the browser.
- **Invites without a stored state**, as signed tokens: can't be limited to one use or canceled.

## References

- [`internal/api/web/`](../../internal/api/web), [`internal/api/pages.go`](../../internal/api/pages.go), [`internal/service/invite.go`](../../internal/service/invite.go), [`migrations/009_invites.sql`](../../migrations/009_invites.sql)
