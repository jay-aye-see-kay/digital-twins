# 425: Workflow runs start faster, in less code

Depends on: 424

Branch: `follow-ups`.

## Goal

What starts a workflow run is worked out once, and a run's state is a column.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- `status` and `conclusion` of `workflow_attempts`.
- The `github` context once for each plan.
- A job's report reads nothing twice, `schedulesDue` asks once, `gateRuns` reads only the runs that can matter.
- No errors from triggers that can only be faults.
- One type for a planned job.
- The merge queues are asked for once after a write, if ties keep their order.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [ ] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.
