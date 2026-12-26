# 296: An Actions run has its jobs planned

Depends on: none

## Goal and scope

`workflow_run_requested` in place of `check_suite_created` with a `workflow_run`, its actor who triggered it. The pure function of the plan and the jobs, called by the domain and the projection: which jobs are queued or skipped, the run's and its suite's status and conclusion. Queuing and skipping as follow-ups, beside auto-merge's. A job's labels, and its runner from the report that starts it. The story builder, the base world and its fixtures. Actions' three `actions/*` groups from milestone 5's `later` to a milestone of their own in `internal/scope`.

Files it is likely to touch: `prdomain` (`events_actions.go`, new files, `Follow`), `prproj` (`apply_actions.go`, `read_actions.go`), `story`, `world`, `internal/scope`, `domain-checks.md`, `checks.md`.

## Context

Card 1 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted. Needs no account.

## Done when

- [x] A table test of the function has needs, `when`, `continue_on_error`, a skipped chain and a mixed failure.
- [x] The suite stays in progress between two jobs. (As the main session restated it: neither the run nor the suite is completed between two jobs. What they read there is believed, and is `queued` once the next job is.)
- [x] A run told job by job and one left to the twin give the same state.
- [x] A saved log loads to the same bytes.
- [x] The merge gate and the rollup agree with it.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `workflow_run_requested`, by who triggered it, with its plan of jobs. The twin queues and skips the jobs as follow-ups (`Domain.followRuns`), before any merge auto-merge would make of the same event. The state of a run and its suite is `prdomain.Plan.State`, and the next job `Plan.Next`, in [`actions_plan.go`](../../internal/eventlog/prdomain/actions_plan.go): four small rules (`resultOf`, `runs`, `State`, `runConclusions`), called by the domain and the projection and nowhere repeated. A job has its labels (`prproj.Reader.WorkflowJob`), and its runner and start from the report that starts it; no API reads those yet. `CheckSuite.creator` now answers for a run a person triggered. The story builder has `Workflow(...).By(...).On(...).Plans(...)` or `PlansJobs(...)`. Milestone 9, Actions, has the three `actions/*` groups.

**Changed on evidence from card 299** (public repositories, not the lab, labelled "observed"):

- Jobs are known by their place in the plan (`job` in `check_run_created`), not by name.
- A run that has started can read `queued` again. The design's table was wrong. The twin reads `queued` while a job is, whatever the others do; that is believed, inferred from the times of the one run seen (A22).
- A matrix that is skipped is one job, named with its raw `${{ matrix.x }}` text. A planned job has an optional `matrix_name` for it, which the reader of files has before it expands anything. The one job takes the place of the matrix's first, and the other places are over with it, for the run's state, for whoever needs the key and for replay. Without a `matrix_name` the plan is taken, and the event that would skip the matrix is refused before it is recorded (`Plan.checkSkips`). It is enough to ask at a report's end and at the request: what follows by itself is only queued jobs and more skips. Accepting the plan matters, as "build, then a matrix" is the commonest shape.

**Decisions**

- `when` has a fifth value, `never`: an `if:` that is false whatever the needs did. Without it a story couldn't tell the commonest skipped job.
- `success` and `failure` look at every ancestor, as the documentation has it, not only the direct needs. A failure under `continue_on_error` counts as a success for the jobs that need it (believed).
- Two jobs of one name are still refused by name: both are listed, but what the rollup and a required check make of them isn't known ([backlog](../backlog/two-jobs-one-name.md)).
- A told job is accepted only when it is the one the twin makes. A finished job takes no second report. A runner can't report `skipped`, `neutral` or `action_required`.
- A run needs its `branch`: a branch or tag, or the head of a pull request to the repository.
- A skipped job's times are all one second, where GitHub's `completed_at` is sometimes a second earlier.
- A run with a job gone stale after 14 days reads `stale` (twin, A14), and stays open while another job waits for it.

**What moved.** In the base world, events 289 to 298 became 289 to 302: each run is now an event with its two jobs queued after it, and the reports follow. Times are unchanged from the first report on. So every ID after 288 moves: the second run's suite from 290001 to 292001, the jobs from 291, 293, 294, 296 to 290, 291, 293, 294, and all that comes after by 4, which is why `page-edge-nested.jsonl` (it names review comments by ID) was regenerated. No recording or capture changed.

**Assertions changed**

- `pr_review_answers_test.go`: 27 review IDs up by 4, and one node ID for the same reason.
- `prdomain/actions_test.go`: rewritten for the new event; the cases on attempts are gone with the field, and "no workflow run" is now "Actions can't create a suite".
- `webhook_check_workflow_test.go`: a workflow run now sends `check_run` `created` for its job, where the old event sent nothing; a step was added for a failure and a skip.
- `story/actions_test.go`, `graphql/actions_test.go`, `server/actions_workflow_test.go`: told by the new events, with the same expectations; `creator` added to one query.
- `webhooktest`'s lists: the built-in App's `client_id` may be missing, and its `attestations` and `models` permissions are extra. Nothing had sent a delivery about Actions' checks in a test before.

**For later cards**

- **Webhooks** (card 3 of the list): `workflow_run` `in_progress` is expected once an attempt. Don't derive it from each change of status, which can go back to `queued`; take the attempt's first job that starts. `completed` can follow the status. A skipped job is a check run created completed, so its `check_run` `completed` is withheld by W6 today, where the design has `workflow_job` `completed` sent.
- **Re-runs**: nothing here prevents attempts in one suite, but `workflow_runs` has one row a suite, and `checkState.jobs` and `prproj.runJobs` take the latest run of each place, so attempts need a column on the check run.
- **Upgrading**: no log saved by v0.0.8 from the base world loads, as each has the old events. [The release notes](../../docs/releases/v0.0.9.md#github-actions-checks-are-told-another-way) have the error and a repair, which `TestLogsWithActionsBefore` checks.
- **REST's jobs** (card 2): `Reader.WorkflowJob` gives a skipped matrix the labels of its first job. On GitHub it kept labels that name no matrix; those that do weren't seen.
- **Cancelling**: a matrix cancelled before it is expanded is one job too, and `Plan` meets it already (`TestPlanMatrixCancelledUnexpanded`); making one is what is left. "Asked to stop" goes first in `runConclusions`, and `not_cancelled` becomes different from `always` in `runs`.
- `go run ./cmd/scope queries 9` can't reach the new types yet ([capture-actions](../backlog/capture-actions.md)).
- `AGENTS.md`'s index line for `actions.md` changed, and [actions-cards](../backlog/actions-cards.md) says card 1 is done.

**The agreement suite**: how it finds Actions' suites changed (`readCast` looks for `workflow_run_requested`), and it selects the same ones; the base world's check runs are the same four with other IDs. It samples and skips by the same rules. One case was added to the bump rules. No mutants were run.

**After review**

- **The repair** of a log saved by v0.0.8 also takes out the webhook attempts and redeliveries that the old checks caused. `TestRepairOfALogWithActions` runs the published `jq`, and a log saved by v0.0.8's own binary, with an attempt and a redelivery, was repaired and loaded by hand.
- **The harness as an actor**: `prdomain`'s `Check` refuses `twin` for every event of its own, in one place. It could read a public repository, so an event that needed only that was recorded and broke the projection (`issue_opened`, `issue_comment_posted`, `review_submitted`, `reaction_added` and `workflow_run_requested`). No other domain's event broke in a sweep of those in the base world and the stories, tried with the harness as actor; the rest of `orgdomain`'s that need only read ask for a user already.
- **Status**: `queued` before `in_progress`. In `TestPlanStatus` one case moved, one running beside one queued; in `TestWorkflowRunStates` one step, the first job's start while another is queued.
- A report with steps or a start on a queued job that it doesn't start is refused. A planned job may have no labels, if it is skipped.
- **Planning** takes one pass over the jobs and their needs for each job made (a chain of 500 skipped jobs takes 0.2 s here). No limit was added: GitHub's 256 is for one matrix, and belongs to the reader of files.
- For card 300: REST's `head_branch` of a run for a tag is believed, and GraphQL's `branch` is null there.
