# 329: npm: who there is, and tokens

Depends on: 321, 326

## Goal and scope

`cmd/npm-twin` and `internal/npm`: users, organisations with their teams and access, granular and session tokens, as events, a projection and a story builder. Two listeners. `/-/ping`, `/`, `/-/whoami`, and the refusals of nobody.

## Context

Card 4 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] `npm whoami` prints the user of a granular and of a session token, and npm says who isn't logged in.
- [ ] A token past its expiry, revoked, or used from another address than its `cidr` is a 401.
- [ ] Each 401 of files 035 to 037, 040 and 043 to 046 is the same, but for `npm-notice` and Cloudflare's headers.
- [ ] A seed loads and saves to the same bytes, and `/_twin` is the engine's.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
