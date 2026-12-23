# 221: The Date header from the twin's clock

Depends on: 205 (it edits the registries' `Origin.Front`)

## Goal

Every answer's `Date` is the simulated clock's now, so a replay's is the same and `TestAnonymousCache` stops failing whenever a real second passes between its two reads.

## Context

net/http writes `Date` from the wall clock on every answer. The shared cache of anonymous reads (`internal/server/cache.go`) means to keep a cached answer's `Date`, as GitHub was seen to, but never has one to keep. The test failed in the verify runs of cards 202, 204 and of `main` after 203: each costs a rerun of four minutes. Found by card 202.

## In scope

- `Date` set from the twin's clock in the API's headers (`githubHeaders`), the git endpoints, the control plane if it has one, and the registries' `Origin.Front`. In wall-clock mode it is then what it was.
- The cache keeps and replays the cached answer's `Date`, as its comment says.
- A test that advances the manual clock between two anonymous reads, in place of relying on the machine's second.
- How the replay compares `Date` (by format): unchanged, or say what moved.

## Out of scope

Any other header.

## Done when

- [x] `TestAnonymousCache` passes 200 times in a row (`-count=200`, scoped by `-run`).
- [x] No answer's `Date` comes from the machine in manual or fixed-step mode: a test reads one from each origin.
- [x] Docs: one line where [server](../../docs/server.md) or [rate limits](../../docs/rate-limits.md) has the cache.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

## Outcome

Every handler's answer is dated by the simulated clock, read as the answer is sent. One wrapper does it, `dated.Handler` (`internal/github/dated`): round the whole API origin in `server.New` (REST, GraphQL, git, the control plane), and in `Origin.Front` for each registry, blob tickets and a broken twin's 500 included.

- **Not in `githubHeaders`**, as the card had it. That runs inside the read trace, where reading the clock would tie every traced answer to its exact second, and git and the control plane don't pass through it. The wrapper reads the clock outside both, after the handler, so a write on a step clock is dated after its own event.
- **The cache** sets the `Date` of an answer it stores, so an identical read replays the first one's. `TestAnonymousCache` checks it across a 7 s advance of the manual clock, and passed 200 times in a row.
- **git's CGI answer** carries no `Date`; net/http added the machine's.
- **Blob streams** through `/_twin/blobs` now take the twin's lock for an instant, to read the clock. Files are still sent net/http's own way.
- **Still the machine's**: `OPTIONS *`, which net/http answers itself, before any handler. No client is known to send it, and passing it on would change the answer, so it is left.
- **The replay** compares `Date` by format only, as before: no comparison was added, and no recording changed.

What the agreement suite selects, samples or skips didn't change.

`mise run verify` passes, and fidelity has 0 unexplained.
