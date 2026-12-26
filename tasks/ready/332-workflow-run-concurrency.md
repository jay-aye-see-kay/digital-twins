# 332: Concurrency of workflows and jobs

Depends on: 324

## Goal and scope

`concurrency` of a workflow and of a job, `pending`, `cancel-in-progress`, `max-parallel`, the three operations.

Before the release: a workflow with `cancel-in-progress` is among the commonest there are, and its second run can't start without this.

## Context

Card 14 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
