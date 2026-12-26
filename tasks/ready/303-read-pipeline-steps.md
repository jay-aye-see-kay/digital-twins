# 303: Buildkite: reading a pipeline's steps

Depends on: 298

## Goal and scope

A strict, pure reader of a pipeline's steps from YAML or JSON: `command`, `wait`, `block`, `input` and the attributes slice 1 lists, with a reason by name for anything else. What only an agent reads is on a list, and kept.

## Context

Card K4 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A corpus of pipelines written for the test after the documentation's examples reads or gives a reason.
- [ ] No key is dropped without being on the list.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
