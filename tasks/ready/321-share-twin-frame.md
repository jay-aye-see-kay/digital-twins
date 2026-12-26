# 321: What a third twin shares

Depends on: 302, 315

## Goal and scope

Into the engine: the two steps of an origin that streams, and a blob's answer (`registry.go`); the buffered answer and the routing past `/_twin` (Buildkite's `server.go`); a command's clock and seed flags, and its shutdown; the story builder's cursor. Buildkite's `restdesc` moves to where another twin may import it.

## Context

Card 2 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Both twins use them, and their tests change only in import paths.
- [ ] The engine's toy twin has an origin that streams a blob while its lock is free.
- [ ] The lint rule has three twins, and fails on a deliberate import between any two.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
