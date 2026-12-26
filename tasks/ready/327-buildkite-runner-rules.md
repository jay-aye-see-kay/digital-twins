# 327: Buildkite: rules that run its jobs

Depends on: 311, 322

## Goal and scope

The Buildkite side of `/_twin/runners`: jobs matched by step key, label, queue and tags, taken in the documented order of priority, with an exit status as the outcome.

From the review of retries and time (card 322): the twin ends a job 10 seconds after its timeout, so an end that a rule scheduled for later is refused, as the job is over. A rule's end is dropped, or moved into those 10 seconds, when its job is `timing_out`. And a rule has to answer a job that is `canceling` too: nothing else ends one.

## Context

Card K7 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A build made over REST finishes with no story once a rule is set, and stays scheduled without one.
- [ ] A rule that fails the first attempt and passes the second meets an automatic retry.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
