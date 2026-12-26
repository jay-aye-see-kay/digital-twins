# 313: Re-running a workflow run

Depends on: 308

## Goal and scope

The three re-run operations, attempts and their two reads, `filter=all`, rerequests of an Actions suite or job.

What public repositories showed ([A1 and A3](../../docs/public-ci.md#actions)) corrects the design: a re-run keeps its run ID and its check suite, and the jobs that aren't run again are copied into the new attempt with new IDs, keeping their times and runner. The page's limits: 50 re-runs, within 30 days, none while the workflow is disabled. `gh run rerun` works.

## Context

Card 7 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Re-running the failed jobs of a run queues them and what needs them.
- [ ] Required checks wait again and then pass.
- [ ] The first attempt still reads as it was.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
