# 308: Cancelling a workflow run

Depends on: 296, 304, 305

## Goal and scope

`cancel` and `force-cancel`, the 5-minute deadline, `fail-fast` in a plan.

The limits [the CI plan](../../docs/ci-plan.md#what-would-change-in-the-actions-cards) adds: a job waiting for a self-hosted runner is cancelled after 24 hours, a job is ended after 6 hours on a hosted runner and 5 days on its own, a run is cancelled after 35 days, and a matrix has at most 256 jobs. Each is a deadline or a refusal. Read the page again.

## Context

Card 6 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A run nobody reports on ends when the clock passes the deadline, and not before.
- [x] A job with `when: always` still runs after a cancel, and not after a forced one.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `cancel` and `force-cancel` in both versions, for who can write and an App with `actions` at write. A request is one event, `workflow_run_cancel_requested`; every job it ends is an event of the twin's, so a run told job by job, one left to the twin and a saved log agree. `fail-fast` in a plan (`fail_fast`), `timeout_minutes`, at most 256 jobs of a matrix. The limits are deadlines, in [`actions_limits.go`](../../internal/eventlog/prdomain/actions_limits.go). The rules and how sure each is: [cancelling](../../docs/actions.md#cancelling) and [what the clock does](../../docs/actions.md#what-the-clock-does). Contracts: "Cancel the runs that a newer one supersedes" and "Cancel a workflow run with gh".

**What the evidence says, read again** (files 004, 019, 023)

- The page and this card's context had it that waiting jobs are made at the moment of the cancel. File 019 says otherwise: the eight came one, two and eleven seconds apart, each in the second or two after another job had ended. So they are made as their needs end, as in any run, and no new rule was needed. `public-ci.md` is corrected.
- **Which are `cancelled` and which `skipped` isn't settled** by the evidence and the page together. Chosen, and labelled believed: `skipped` if the job's `if:` is false whatever the stop did, else `cancelled`. It fits the eight. So does another reading, that the three `skipped`, which have no labels, call a reusable workflow. The capture is in [capture-actions](../backlog/capture-actions.md).

**The limits, and which applies when**

- Queued for a self-hosted runner: 24 hours. Queued for one of GitHub's: no limit is documented but its run's.
- Running: `timeout-minutes`, whose default is 360 on any runner. So a self-hosted job has 5 days only if it asks for more than 6 hours, which this card's text doesn't say.
- The run: 35 days, ending what runs `always()` too.
- **The 14 days no longer apply to jobs.** The page on checks makes no exception, but a job's conclusions have no `stale`, a run may last 35 days, and public runs two months old still read `queued`. With that, a job and a run are no longer refused as stale (A14).
- **The pages disagree** on a job out of time: "cancelled" or "terminated and fails", and for the 24 hours too. The twin has `cancelled` (believed), so its run is `cancelled` and `failure()` doesn't hold after it.

**Decisions**

- Whose runner a job waits for is read from its labels (twin): `ubuntu-…`, `windows-…` or `macos-…` is GitHub's, anything else self-hosted. A larger runner's own label is taken for a self-hosted one.
- `fail_fast` left out is true, as GitHub's is. No story or test changed by it.
- A matrix whose `matrix_name` isn't told is named by its key when a cancel or the clock ends it unexpanded. A report that would skip it is still refused.
- A job that is cancelled with nothing said of its steps has the running one `cancelled` and the rest `skipped`, as was seen of jobs their runner ended.
- **The webhooks need no rule for the request.** The brief expected that a request can end a run by itself. It can't, as every end is a job's event: the families were left as they are, and `TestConsumerCancelsSupersededRuns` and `TestActionsLimitsWebhooks` check that `completed` is sent once, in one jump and in steps.

**For the harness that never reports**: `checks.md`, `actions.md` and `v0.0.9.md` say what the clock does. A seed's clock starts at its last event, so loading one ends nothing. A test that moves a clock by six hours past a running job now finds it cancelled.

**Assertions changed**

- `actions_plan_test.go`: `TestPlanStale` is gone with the rule, and the calls have one more argument.
- `actions_test.go` (REST): a job left for 14 days was a 501, and is now cancelled after a day or five, or still queued. The world's `build` asks for five days, as the fixture's clock is hours on.
- `actions_lists_test.go`: after 14 days `status=stale` had four runs, and has none.

**For later cards**

- **Re-runs**: `Plan.Next`, `State` and `Stops` take the attempt's jobs and its `Stop`. An attempt needs its own `run`'s `requested`, `stop`, `next` and `due` in `checkSuite`, and its own `workflow_runs.stop`. Whether the 35 days count from the first attempt isn't known. At most 50 re-runs, within 30 days, and none while the workflow is disabled (read on the pages).
- **Workflow files**: `timeout-minutes` and `strategy.fail-fast` go into the plan as they are.
- **Concurrency**: `cancel-in-progress` is this event, by whoever GitHub says.
- **Runner rules**: a runner told to stop has 5 minutes; a rule could answer it.
- A story's time comes with its next event, so `Wait` past a deadline shows its effects only once something follows.

**The agreement suite**: nothing it selects, samples or skips changed. One write test and one bump case are new. No mutants were run.

**After review**

- A job on `failure()` goes on past a cancel once a job it needs has failed, as `always()` does: the cancellation page's rule, read literally. For `failure()` it is believed, and in A6's capture. It was cancelled before.
- A job without labels that a stop or the clock could queue is refused by name before: at the request with `always` or `not_cancelled`, at the first failing report with `failure`. A cancel then has nothing to refuse.
- A matrix that doesn't say its `matrix_name` takes its key as a name, so another job of that name is refused.
- A `timeout_minutes` too large for a duration is capped, where it ended the job at once.

**Least sure**: which waiting jobs are skipped; `cancelled` for a job out of time.
