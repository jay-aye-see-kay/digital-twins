# 296: An Actions run has its jobs planned

Depends on: none

## Goal and scope

`workflow_run_requested` in place of `check_suite_created` with a `workflow_run`, its actor who triggered it. The pure function of the plan and the jobs, called by the domain and the projection: which jobs are queued or skipped, the run's and its suite's status and conclusion. Queuing and skipping as follow-ups, beside auto-merge's. A job's labels, and its runner from the report that starts it. The story builder, the base world and its fixtures. Actions' three `actions/*` groups from milestone 5's `later` to a milestone of their own in `internal/scope`.

Files it is likely to touch: `prdomain` (`events_actions.go`, new files, `Follow`), `prproj` (`apply_actions.go`, `read_actions.go`), `story`, `world`, `internal/scope`, `domain-checks.md`, `checks.md`.

## Context

Card 1 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted. Needs no account.

## Done when

- [ ] A table test of the function has needs, `when`, `continue_on_error`, a skipped chain and a mixed failure.
- [ ] The suite stays in progress between two jobs.
- [ ] A run told job by job and one left to the twin give the same state.
- [ ] A saved log loads to the same bytes.
- [ ] The merge gate and the rollup agree with it.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
