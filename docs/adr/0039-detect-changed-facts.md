# ADR-0039: Find Out Which Facts of a Copy Changed

- **Status**: Accepted
- **Date**: 2026-12-31

## Context

A fact read earlier may have been replaced, archived, or expired since. Nothing told its reader. A file from `punk export` couldn't even be compared with the server, because it has no IDs, and no other client kept a copy. Reading everything again shows what is current, but not what changed, and costs the most when nothing did.

## Decision

1. **`punkd` gives each scope a version, and the company one for all of them.** `GET /api/v1/facts/versions` returns them. The company's is also the `ETag`, so a client that is up to date gets `304` and no body.
2. **A version is a hash of the IDs of the current facts, and of when each got a summary later.** The text of a fact never changes: a correction is a new fact with a new ID. So a single fact needs no version, and verifying, using, or re-embedding one changes none.
3. **Versions are calculated on request.** Nothing is stored for them, and a fact that expires changes them although nothing is written.
4. **`POST /api/v1/facts/check` says what became of facts by ID**, and which current fact replaced each.
5. **`punk pull` keeps a copy of the company's facts in one file**, reads only the scopes whose version differs, and lists what changed. `--check` only reports.
6. **The versions in a copy are those from before its facts were read.** If facts change in between, the next pull finds a difference and reads that scope again. So a copy may be behind, but the next pull always notices. If the list of a scope moved between two of its pages, facts may be missing without any trace in the versions. `punk` notices that because each page starts with the last fact of the one before, and then keeps no version for that scope, so the next pull reads it again.

## Rationale & Trade-offs

- **Pros**: No migration, and it works with every store. For 3,000 facts in 40 teams, `punk pull` took 23 to 29 ms when nothing had changed with PostgreSQL 16 on the same machine, and 49 to 61 ms with Redis 8.2.
- **Cons / Trade-offs**:
  - **A `304` saves the download, not the query.** Looking up a named key queries the database too. So `punk` checks when it is run, and never on a timer: a database that sleeps when idle, such as Neon's free plan, would stay awake.
  - Each check reads the IDs of all current facts of the company, and with Redis or Tortoise the facts themselves.
  - One changed fact means reading its whole scope again.
  - An agent still has to search the server before a change. The copy can't be searched by meaning.

## Alternatives Considered

- **The latest `updated_at` and the number of facts**: two changes that overlap can leave both as they were.
- **A counter for each scope**: every write to a scope would wait for the same row, and expiry would not count.
- **Versions in `punkd`'s memory**: with more than one replica they would be wrong, and a free host forgets them when it sleeps.
- **A version for each unit that includes its teams**: one answer has every scope, so it would save nothing.
- **IDs in `punk export`**: an older `punk import` refuses fields it doesn't know, and a backup has another purpose.
- **Telling an agent which facts it read earlier have changed**: left for later. It can use `POST /api/v1/facts/check`, but whether agents would ask has to be tested first.

## References

- [`internal/domain/versions.go`](../../internal/domain/versions.go), [`internal/service/versions.go`](../../internal/service/versions.go), [`internal/cli/pull.go`](../../internal/cli/pull.go)
