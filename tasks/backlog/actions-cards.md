# Actions cards

[GitHub Actions](../../docs/actions.md) is the design each of these builds and updates, and its [decisions](../../docs/actions.md#decisions-to-make) are the owner's to accept first. In order, for the main session to number. Card 271 made the list. Card 1 is done, as [296](../done/296-actions-run-plans.md), card 2, as [300](../done/300-read-actions-runs.md), card 3, as [304](../done/304-send-actions-webhooks.md), card 4, as [305](../done/305-list-actions-runs.md), card 6, as [308](../done/308-cancel-workflow-runs.md), card 7, as [313](../done/313-rerun-workflow-jobs.md), card 8, as [309](../done/309-delete-disable-workflows.md), card 9, as [310](../done/310-read-workflow-files.md), card 10, as [314](../done/314-workflow-expressions-matrix.md), card 11, as [324](../done/324-start-workflow-runs.md), card 12, as [338](../done/338-dispatch-workflow-runs.md), card 14, as [332](../done/332-workflow-run-concurrency.md), card 16, as [325](../done/325-actions-job-tokens.md), and card 17, as [331](../done/331-actions-artifacts.md).

Every card also: reads again the pages its rules marked M come from, and corrects the label; takes its refusals from the design's open questions by number; registers a [contract](../../docs/contracts.md) for the workflow it serves; and ends with `mise run verify`. Card 1 moves the scope.

```mermaid
flowchart LR
    c1[1 runs and plans] --> c2[2 REST: run, job, workflow]
    c2 --> c3[3 webhooks]
    c2 --> c4[4 lists, GraphQL]
    c3 --> c5[5 a runner end to end]
    c2 --> c6[6 cancelling]
    c2 --> c7[7 re-runs]
    c2 --> c8[8 delete, disable]
    c4 --> c9[9 reading files]
    c9 --> c10[10 expressions, matrix]
    c10 --> c11[11 push and pull request]
    c6 --> c11
    c11 --> c12[12 dispatches]
    c11 --> c13[13 other triggers]
    c11 --> c14[14 concurrency]
    c5 --> c15[15 logs]
    c5 --> c16[16 job tokens]
    c15 --> c17[17 artifacts]
```

**Can run side by side**: 3 with 4; then 6 or 7 with 9 (6 and 7 both change the plan's function, so not together); 12 with 14; 15 with 16. 1 and 11 are alone: they touch the domain's follow-ups and the stories.

## Slice 1: what `workflow_run` and `workflow_job` need

### 1. Runs with a plan

Depends on: none.

`workflow_run_requested` in place of `check_suite_created` with a `workflow_run`, its actor who triggered it. The pure function of the plan and the jobs, called by the domain and the projection: which jobs are queued or skipped, the run's and its suite's status and conclusion. Queuing and skipping as follow-ups, beside auto-merge's. A job's labels, and its runner from the report that starts it. The story builder, the base world and its fixtures. Actions' three `actions/*` groups from milestone 5's `later` to a milestone of their own in `internal/scope`.

Done when: a table test of the function has needs, `when`, `continue_on_error`, a skipped chain and a mixed failure; the suite stays in progress between two jobs; a run told job by job and one left to the twin give the same state; a saved log loads to the same bytes; the merge gate and the rollup agree with it.

Files: `prdomain` (`events_actions.go`, new files, `Follow`), `prproj` (`apply_actions.go`, `read_actions.go`), `story`, `world`, `internal/scope`, `domain-checks.md`, `checks.md`.

### 2. A run, a job and a workflow over REST

Depends on: 1.

`get-workflow-run`, `get-job-for-workflow-run` and `get-workflow`, by ID and by file name, in both versions, for each kind of viewer. Their bodies are what card 3 sends.

Done when: each validates against both descriptions; a job's ID is its check run's; a private repository's are a 404 to who can't see it and need `actions:read` of an App.

### 3. The webhooks

Depends on: 2.

`workflow_run` and `workflow_job`, their rows in `WebhookEvents`, order and senders, to Apps and to repositories' and organisations' own webhooks.

Done when: every payload passes GitHub's schemas; a run of two jobs in a chain sends one `requested`, one `in_progress` and one `completed`, and each job its three; the backlog note on webhooks loses its line.

### 4. The lists, and GraphQL

Depends on: 2.

The four lists: runs of a repository and of a workflow with their filters, jobs of a run, workflows (an attempt's jobs are card 7's). `Workflow.runs`. The list of workflows is refused where a file that hasn't run would be missing from it.

Done when: every filter has a test; `gh run list` and `gh run view` work against the base world. The agreement suite's selection changes: say so in the Outcome.

### 5. A runner, end to end

Depends on: 3.

A small program in a test that hears `workflow_job` `queued`, takes the jobs with its labels, and reports steps and outcomes. A pull request with required checks merges on them.

## Slice 2: the writes

### 6. Cancelling

Depends on: 2.

`cancel` and `force-cancel`, the 5-minute deadline, `fail-fast` in a plan.

Done when: a run nobody reports on ends when the clock passes the deadline, and not before; a job with `when: always` still runs after a cancel, and not after a forced one.

### 7. Re-runs

Depends on: 2. Best after A1 is captured.

The three re-run operations, attempts and their two reads, `filter=all`, rerequests of an Actions suite or job.

Done when: re-running the failed jobs of a run queues them and what needs them; required checks wait again and then pass; the first attempt still reads as it was.

### 8. Deleting a run, turning a workflow off

Depends on: 2.

`delete-workflow-run`, `disable-workflow`, `enable-workflow`.

## Slice 3: the twin starts runs

### 9. Reading workflow files

Depends on: 4.

A strict reader of `name`, `run-name`, `on` and `jobs`, pure, with a reason for whatever it can't take. The list of workflows from the default branch, `deleted`, a new name, `WorkflowRun.file`. Starts nothing.

Done when: a corpus of real workflows, written for the test after public examples, reads or gives a reason; nothing in a file is ignored without being on the list of what only a runner reads.

### 10. Expressions and a fixed matrix

Depends on: 9.

GitHub's expression language over `github`, `inputs`, `matrix` and `needs`, for `if`, `name`, `run-name`, `runs-on` and a matrix with `include` and `exclude`.

### 11. Runs from pushes and pull requests

Depends on: 6, 10.

The follow-up that starts runs for `push`, `pull_request` and `merge_group`, with filters and `[skip ci]`. The harness's switch. `GET /_twin/actions` and the lists' refusal for a run that couldn't be made.

Done when: pushing a workflow to a pull request's head by git starts its runs with no other help, and card 5's runner finishes them; a merge queue lands on a workflow's checks; no existing story changes by accident.

### 12. Dispatches

Depends on: 11.

`create-workflow-dispatch` in both versions, inputs with their types and defaults, the `workflow_dispatch` webhook. `repository_dispatch` with its operation and webhook.

### 13. The other triggers

Depends on: 11.

`schedule` as a deadline, with its cap; `workflow_run`; `pull_request_target` once A9 is settled; the events the twin already has a webhook for (issues, comments, reviews, labels, releases when there are any).

### 14. Concurrency

Depends on: 11.

`concurrency` of a workflow and of a job, `pending`, `cancel-in-progress`, `max-parallel`, the three operations.

## Slice 4: what a real runner needs

### 15. Logs

Depends on: 5.

Handed in through the control plane, kept as blobs; the five operations with links that expire; `enable_debug_logging`.

### 16. Job tokens

Depends on: 5.

A token of the Actions App for one job, with its permissions; that what it does starts no runs, once 11 is there; packages' `GITHUB_TOKEN` line.

### 17. Artifacts

Depends on: 15.

The five operations, expiry on the clock, an upload through the control plane.

## Not carded, and why

- **Environments and deployments**, `waiting` jobs and custom gates: a design card of its own.
- **Approving a fork's run**: with the setting that asks for it.
- **Reusable workflows**, and a matrix from a job's output: after 10 shows how far expressions go.
- **Required workflows** in a ruleset: after 11, as a card of [rulesets](ruleset-cards.md).
- **Settings** (permissions, secrets, variables, runners, caches, policies, OIDC): about 170 operations that store and read back. One card a group, in any order, once the owner wants them.
- **A program that executes workflows** against the twin: the owner's third question. It needs 11, 15 and 16.
- **The capture**: A1 to A4 go with [card 147's sitting C](../ready/147-capture-checks.md); the rest is [capture-actions](capture-actions.md).
