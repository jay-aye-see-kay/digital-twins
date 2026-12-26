# 308: Cancelling a workflow run

Depends on: 296, 304, 305

## Goal and scope

`cancel` and `force-cancel`, the 5-minute deadline, `fail-fast` in a plan.

The limits [the CI plan](../../docs/ci-plan.md#what-would-change-in-the-actions-cards) adds: a job waiting for a self-hosted runner is cancelled after 24 hours, a job is ended after 6 hours on a hosted runner and 5 days on its own, a run is cancelled after 35 days, and a matrix has at most 256 jobs. Each is a deadline or a refusal. Read the page again.

## Context

Card 6 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A run nobody reports on ends when the clock passes the deadline, and not before.
- [ ] A job with `when: always` still runs after a cancel, and not after a forced one.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
