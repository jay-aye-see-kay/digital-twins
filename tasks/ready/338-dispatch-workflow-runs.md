# 338: Dispatching a workflow

Depends on: 324, 325

## Goal and scope

`create-workflow-dispatch` in both versions, inputs with their types and defaults, the `workflow_dispatch` webhook. `repository_dispatch` with its operation and webhook.

A job's token may start runs by these two events, where nothing else it does can (card [325](../done/325-actions-job-tokens.md) left room). Checks of a run dispatched by hand don't satisfy a ruleset's required check: see [required check events](../backlog/required-check-events.md), which goes with this card if it is settled here.

## Context

Card 12 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
