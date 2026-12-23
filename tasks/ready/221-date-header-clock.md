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

- [ ] `TestAnonymousCache` passes 200 times in a row (`-count=200`, scoped by `-run`).
- [ ] No answer's `Date` comes from the machine in manual or fixed-step mode: a test reads one from each origin.
- [ ] Docs: one line where [server](../../docs/server.md) or [rate limits](../../docs/rate-limits.md) has the cache.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.
