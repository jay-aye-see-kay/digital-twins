# 330: Buildkite: a backend, end to end

Depends on: 322, 323, 327

## Goal and scope

A client in a test that makes a pipeline, starts a build, hears `build.finished`, reads the log and an artifact, unblocks, and retries a failure. `bk` against the twin where its commands stay within REST.

## Context

Card K10 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
