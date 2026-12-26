# 307: Buildkite: builds and jobs

Depends on: 303, 306

## Goal and scope

`build_created`. The pure function of a build's steps and reports: the jobs, each one's state, the build's state and `blocked`. Wait, block, `depends_on`, `soft_fail`, `broken`. The three lists of builds with their filters, one build, create, cancel; the lists of jobs and one job.

## Context

Card K5 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A table test of the function has a wait after a failure, `continue_on_failure`, a block with each `blocked_state`, a dependency that fails with and without leave, and a soft failure.
- [ ] REST shows `passed` where the function says `finished`.
- [ ] A build made over REST and one from a seed are the same event.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
