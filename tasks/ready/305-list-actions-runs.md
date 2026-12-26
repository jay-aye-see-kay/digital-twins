# 305: Lists of runs, jobs and workflows, and GraphQL

Depends on: 300

## Goal and scope

The four lists: runs of a repository and of a workflow with their filters, jobs of a run, workflows (an attempt's jobs are card 7's). `Workflow.runs`. The list of workflows is refused where a file that hasn't run would be missing from it.

## Context

Card 4 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Every filter has a test.
- [ ] `gh run list` and `gh run view` work against the base world. The agreement suite's selection changes: say so in the Outcome.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
