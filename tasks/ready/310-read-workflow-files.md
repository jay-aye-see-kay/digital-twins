# 310: Reading workflow files

Depends on: 305

## Goal and scope

A strict reader of `name`, `run-name`, `on` and `jobs`, pure, with a reason for whatever it can't take. The list of workflows from the default branch, `deleted`, a new name, `WorkflowRun.file`. Starts nothing.

## Context

Card 9 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A corpus of real workflows, written for the test after public examples, reads or gives a reason.
- [ ] Nothing in a file is ignored without being on the list of what only a runner reads.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
