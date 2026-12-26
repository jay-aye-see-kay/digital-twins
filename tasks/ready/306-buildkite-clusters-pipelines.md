# 306: Buildkite: clusters, queues and pipelines

Depends on: 302

## Goal and scope

Their events and reads, and the writes of pipelines (create, update, archive, unarchive, delete) and queues (create, pause and resume dispatch). A pipeline keeps its `configuration` as text and its provider settings as given.

## Context

Card K3 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Each body validates against the description.
- [ ] A pipeline's slug follows the documented rule, a taken one included.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
