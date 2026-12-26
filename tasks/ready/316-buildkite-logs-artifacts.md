# 316: Buildkite: agents as told, logs and artifacts

Depends on: 307

## Goal and scope

`agent_connected` and its kin, `job_accepted`, `job_started`, `job_finished`, `steps_uploaded`, `artifact_uploaded`. The log and artifacts as blobs: a job's log in its three forms, its environment, artifacts with their download link on the clock. The agents' list.

## Context

Card K6 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A story runs a build whose first job uploads the rest.
- [ ] An upload with `replace` drops what hasn't started.
- [ ] A link is refused after its minute.
- [ ] A load that lacks a blob says which.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
