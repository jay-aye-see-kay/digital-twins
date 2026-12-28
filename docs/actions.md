# GitHub Actions domain

> How the twin models GitHub Actions, accepted by the owner on 2026-12-26 with [the CI plan](ci-plan.md). Built: [runs with their plan and jobs, over REST and in webhooks, cancelling, re-running and deleting them, turning a workflow off, concurrency groups, the token of a job, its logs and its artifacts, the runs that a push, a pull request and a merge group start from a repository's workflow files, and those that somebody dispatches](#what-is-built). The rest is the design. The decisions for the owner, then workflow runs and jobs as causes and derived state, who reports them, webhooks, REST and GraphQL, what a workflow file means, refusals, and the open questions.

It extends [checks](domain-checks.md), where a workflow run is already a check suite of the built-in App's and a job a check run, and uses the log's [follow-ups and deadlines](event-log.md#an-event-the-twin-makes). The cards are [Actions cards](../tasks/backlog/actions-cards.md).

[How sure each rule is](labels.md) is a label beside it. What was observed is of [public repositories](public-ci.md#actions) on 2026-12-26, and a page was read [then or since](#sources).

**Nothing about Actions is captured** from the lab. The design was written from the pinned specs and memory; what was observed and read since is in the rules that are built, and in the [open questions](#open-questions). A rule still marked M isn't built.

## What is built

**Runs start by themselves** from the workflow files of a push, a pull request and a merge group: [what starts one](#what-a-workflow-file-starts), and [the switch](#the-switch).

**Somebody asks for one** by [a dispatch](#dispatches), of one workflow with its inputs or of an event of their own: a person, an App, or a job with its token.

A run started so, or told by a seed or `/_twin/events`, with its plan, which has [any condition a job can have](#conditions-a-plan-has-no-word-for); its jobs queued and skipped by the twin; the state of the run and its suite. In [`actions_plan.go`](../internal/eventlog/prdomain/actions_plan.go) are the rules of [derived state](#derived-state), as pure functions that the domain and the projection both call: to correct one, change it there. The [event and what it refuses](checks.md#github-actions) are in `events_actions.go` beside it.

Over REST, [a run, a job and a workflow](#a-run-a-job-and-a-workflow), each by its ID. The same bodies are sent by [webhooks](#webhooks) as a run and its jobs go on.

[The lists](#the-lists) of them, over REST, and `Workflow.runs` over GraphQL.

[Cancelling a run](#cancelling), over REST, and [what the clock does](#what-the-clock-does) to one that nobody reports on. A harness that leaves a job alone should read the second: its job is cancelled after a day, or its run after 35.

[Deleting a run, and turning a workflow off and on](#deleting-a-run-turning-a-workflow-off), over REST.

[Running a run again](#re-running), all of it or a part, over REST and GraphQL, and the attempts that come of it.

[The logs](#logs) of its jobs, over REST, as their runner told them.

[The artifacts](#artifacts) that its jobs leave, such as test reports, over REST.

[Rules that run its jobs](#rules-that-run-jobs): a harness says once how jobs go, and every run then goes to its end by itself.

[The token of a job](#job-tokens), `GITHUB_TOKEN`: a harness gets one for a job that runs, and uses GitHub's APIs, git and the registries with it.

[A job as a runner is handed it](#handing-a-job-to-a-runner): its workflow file and its contexts, for a runner that [really runs the steps](actions-runner.md).

[The reader of workflow files](#reading-a-workflow-file), and [the planner](#planning-a-run-from-a-file), which has GitHub's expressions and matrices and gives a run's jobs.

[Concurrency groups](#concurrency) of runs and jobs, with `max-parallel`: which waits, `pending`, and which is cancelled.

GraphQL has a run as `CheckSuite.workflowRun`, and both APIs its jobs as check runs.

## Decisions to make

Each was accepted as recommended on 2026-12-26.

**1. The twin plays GitHub's half of Actions, never the runner's.** GitHub decides that a run exists, queues its jobs, skips those whose needs failed, and says when the run is over and how. A runner takes a job and reports steps and an outcome. The twin does the first by itself; somebody outside reports the second.

- _Why_: the first half is rules over known state, which is what a twin is for. The second executes arbitrary programs, so it can't be deterministic or replayed.
- _Rejected_: **everything told by the harness**, as today: the fixture's author then models GitHub's rules (when a run completes, what gets skipped). **Running workflows in the twin**: it needs containers and the network, against the single binary and determinism.

**2. A workflow run is one event, with its jobs planned in it, whoever makes it.** `workflow_run_requested` names the workflow, the commit, the trigger and the jobs with their `needs`. Its actor is the person who triggered it.

- _Why_: without the plan, a run whose first job has finished can't be told from one that is over, so `workflow_run` `completed` would be sent early or twice. With one event, a run told by a seed and a run the twin starts from a file are the same to everything downstream.
- _Rejected_: a `workflow_run_completed` event, which states an effect. Keeping `check_suite_created`, whose actor is the bot, so nothing says who triggered the run, which both webhooks need.
- _Cost_: stories and the base world that tell Actions runs are rewritten, and IDs after them move.

**3. A job stays a check run, and the twin queues it.** `check_run_created` and `check_run_updated` by `github-actions[bot]` remain a job's only events. The twin makes those that are GitHub's doing (queued, skipped, cancelled) as follow-ups, as [auto-merge](event-log.md#an-event-the-twin-makes) makes a merge. A runner reports the rest.

- _Why_: a job and its check run have one ID (D, the job's example), and annotations, the rollup, required checks and the merge queue work on it already. Actions is an App that writes checks, so its service half is an actor like any other.
- _Rejected_: a second family of job events, which would repeat every rule of a check run. Jobs made silently in the run's tick: their IDs would be [children of a sequence](event-log.md#identifiers), far above other Apps' runs, and lists ordered by ID would be wrong.

**4. Workflow files are read, but in the third slice, and then by default.** The first two slices read none: runs are told. Then the twin reads `on:` and `jobs:` and starts runs by itself on a push, a pull request, a dispatch or a schedule. A harness event turns that off for a repository.

- _Why_: on GitHub a push with a workflow starts a run, and a twin where it doesn't is wrong by default. It comes third because it needs an evaluator for GitHub's expressions, and the webhooks don't have to wait for it.
- _Rejected_: **never reading files**: dispatching over the API could then never work, as its answer names the run it started. **Off by default**: the commonest behaviour of Actions would be an option nobody finds.
- _Cost_: a pushed workflow that nobody reports on stays queued, as on GitHub with no runner, so its commit reads pending.

**5. A runner uses GitHub's own ways to find work, and `/_twin/events` to report.** It learns of a job from `workflow_job` `queued` or the jobs API. The twin has no runner protocol and bundles no runner. One that really executes, such as `act`, would be a separate program. There is one now, [`github-runner`](actions-runner.md#the-runner).

- _Why_: GitHub's own runner protocol isn't in the specs (D: only registration and lists of runners are), so a clone of it would be a guess.
- _Rejected_: linking or bundling a runner, which ties the binary to Docker. A `/_twin/actions` endpoint for claiming jobs: nothing it says isn't in GitHub's API.

**6. A re-run is a new attempt of the same run, in the same check suite.** It starts again with new jobs.

- _Why_: GraphQL gives a `WorkflowRun` one `checkSuite` and one `runAttempt` (D schema, the reading I), and REST gives attempts one run ID (D).
- _Rejected_: a suite for each attempt, which the projection's tables leave room for today. Public repositories show it to be so (O, A1). The prepared [sitting C](test-org.md#runbook-milestone-5s-captures) confirms it with alpha alone, no admin.

**7. Actions is a milestone of its own, in slices**: webhooks and reads, then writes, then workflow files, then logs, tokens and artifacts. Environments and deployments need [a design of their own](#later). What only stores settings (secrets, variables, runners, policies) comes last, as nothing else here depends on it.

### What most needs an answer

1. Decision 4: should the twin start runs by itself, and by default?
2. Decision 6: build re-runs on belief, or after sitting C?
3. Is a separate program that executes workflows against the twin wanted at all? Nothing before slice 4 depends on the answer. **Answered on 2026-12-28: it is**, and [which one](actions-runner.md) is decided there.

## Size

The same operations in both REST versions (D). The webhooks' own objects are the same too.

| REST | Operations | Where |
| --- | --- | --- |
| `workflows`, `workflow-runs`, `workflow-jobs` | 6, 19, 5 | 9 reads in slice 1; 8 writes in slice 2; dispatch in 3; 5 for logs in 4; 5 with environments and fork approvals; 2 for billing time refused, as GitHub is closing them down |
| `concurrency-groups`, `artifacts` | 3, 5 | built: [the first](#concurrency-over-rest), [the second](#artifacts) |
| `cache`, `oidc`, `permissions`, `policies`, `secrets`, `variables` | 18, 10, 36, 10, 20, 20 | [later](#later) |
| `self-hosted-runners`, their groups, `hosted-runners` | 26, 14, 16 | later |
| `deployments/*` | 21 | a design of its own |

- **GraphQL** has little: `Workflow` (9 fields, all served) and `WorkflowRun` (15, 13 served), `WorkflowRunFile` (9, all but its `id`: A17), and the connection of `Workflow.runs`. A run's status and conclusion are its `checkSuite`'s. No mutation starts, cancels or re-runs a run by name; `rerequestCheckSuite` may re-run one (A4). `approveDeployments` and `rejectDeployments` go with environments.
- **Webhooks**: `workflow_run` (`requested`, `in_progress`, `completed`), `workflow_job` (`queued`, `in_progress`, `completed`, `waiting`), `workflow_dispatch` (no action, an App's alone), and near them `repository_dispatch` and four deployment events.
- **The versions differ** in one thing of Actions' own: a dispatch under `2026-03-10` always answers 200 with the run, where `2022-11-28` answers 204 unless `return_run_details` asks.

## The model

```mermaid
flowchart LR
    T["a push, a pull request,<br/>a merge group"] -->|"the workflow files<br/>of its commit"| R
    S["seed or /_twin/events"] --> R["workflow_run_requested<br/>by who triggered it, with its jobs"]
    R --> Q["the twin queues each job<br/>whose needs are met"]
    Q --> W["workflow_job queued"]
    W --> X["a runner, outside"]
    X -->|"check_run_updated: started, steps, outcome"| J[the job]
    J --> Q
    J --> C["no job left: the run<br/>and its suite complete"]
```

### Causes

| Event | Actor | What it says |
| --- | --- | --- |
| `workflow_run_requested` | Who triggered it | A run of a workflow on a commit, with its plan |
| `check_run_created` | `github-actions[bot]`, made by the twin | A job of the plan is queued, `pending` or skipped, and with `concurrency` the [group](#concurrency) it comes into |
| `check_run_updated` | `github-actions[bot]`: a runner, through the seed or `/_twin/events` | The job started, on which runner; its steps; its outcome; [its log](#logs); [what it left](#artifacts) |
| the same | `github-actions[bot]`, made by the twin | A job is cancelled that no runner has; a pending one's turn has come (`status` `queued`, or `pending` with the `concurrency` it comes into) |
| `workflow_run_rerequested` (`run`, and `failed` or `job`) | A user with write, or an App with `actions:write` | [A new attempt](#re-running): all jobs, those that failed, or one |
| `check_run_created` with `copy_of` | `github-actions[bot]`, made by the twin | A job of the last attempt that isn't run again |
| `workflow_run_cancel_requested` (`run`, `force`) | the same, or `github-actions[bot]`, made by the twin when the run is out of time, or when [another ends it](#concurrency) | Stop it |
| `job_token_issued` (`job`, `token`) | `github-actions[bot]`: for a runner, through the seed or `/_twin` | The job is given [its token](#job-tokens) |
| Anything a job does with it | `github-actions[bot]`, with the job in the event's `job` | As by any App |
| `workflow_permissions_set` (`repo` or `org`, `default_workflow_permissions`, `can_approve_pull_request_reviews`) | Who administers it | What such a token [may do by default](#job-tokens) |
| `workflow_run_logs_deleted` (`run`) | the same | Its [logs](#logs) deleted, and not the run |
| `workflow_artifact_deleted` (`artifact`) | the same | One of its [artifacts](#artifacts) deleted |
| `workflow_run_deleted` (`run`), `workflow_disabled`, `workflow_enabled` (`path`) | the same | As named |
| `workflow_schedule_due` (`path`, `cron`, `timezone`), `workflow_schedules_left_out` (`until`, `schedules`) | `github-actions[bot]`, by the clock alone | A [schedule](#schedules)'s time; the run follows |
| `workflow_runs_due` (`of`) | the same | The runs of an earlier event, [held back](consistency.md#workflow-runs), follow |
| `workflow_dispatched` (`path`, `ref`, `inputs`, `return_run_details`) | the same, or a job with its token | [Run this workflow](#dispatches); the run follows |
| `repository_dispatched` (`event_type`, `client_payload`) | A user with write, or an App or a job's token with `contents: write` | [An event of their own](#dispatches); the runs of the workflows that are for it follow |

```json
{
  "repo": "acme/api",
  "path": ".github/workflows/ci.yml",
  "name": "CI",
  "event": "pull_request",
  "sha": "…",
  "branch": "rework-routes",
  "title": "Rework routes",
  "jobs": [
    { "key": "build", "name": "build", "labels": ["ubuntu-latest"] },
    { "key": "ship", "name": "ship", "labels": ["ubuntu-latest"], "needs": ["build"] }
  ]
}
```

- **The plan's jobs**: `key` is the job's name in the file (P: a letter or `_`, then letters, digits, `-` and `_`); the jobs of a matrix share one. `needs` names keys. `when` is `success` unless told, or `always`, `failure` or `not_cancelled`, after the functions a job's `if:` may use (P), or `never` (twin): an `if:` that is false whatever the needs did, as a deploy job's is on a pull request. `if`, in place of it, is [any other condition](#conditions-a-plan-has-no-word-for), in GitHub's language. `continue_on_error` keeps a failure from failing the run (P). `timeout_minutes` is how long it may run, [360 unless told](#what-the-clock-does) (P). `permissions` are [its token's](#job-tokens).
- **A matrix** is told expanded, a job for each combination, with the same `key`, `needs`, and `when` or `if`. `matrix_name` is optional, the same for each, and `matrix_labels` beside it, its labels where they name the matrix, `["${{ matrix.os }}"]`: the name they have before the matrix is expanded, as the file has it, `test (${{ matrix.os }})`. It is what a reader of the file has before it expands anything. `matrix` has the values that are the job's, `{"os": "ubuntu-latest"}`, for a [runner rule](#rules-that-run-jobs) to ask for. `fail_fast`, the same for each too, is true unless told, as GitHub's is: [one that fails cancels the others](#cancelling). At most 256 jobs (P).
- **`concurrency`**, in the request beside `jobs` and in a job, is the [group](#concurrency) that the run or the job waits for: `{"group": "ci-main", "cancel_in_progress": true}`, or with `"queue": "max"`. `max_parallel` is the same for each job of a matrix.
- **`branch`** is a branch or tag of the repository, or the head of a pull request to it. It is the suite's `head_branch` over REST, a tag's name too (believed: the description only calls it a nullable string, and no run of a tag was looked at). GraphQL's `CheckSuite.branch` is a `Ref` that its schema calls "the name of the branch for this check suite" (D), so for a tag, which is no branch, the twin answers null (believed).
- **The run number is derived**, one more than the workflow's last (P: it begins at 1). An event may give a higher one, to replay a recording (`run_number`).
- **A told job** is refused unless it is the very one the twin makes, which [is that event](event-log.md#an-event-the-twin-makes). So a saved log loads the same. `check_run_created` has the job's place in the plan, from 1 (`job`): a job isn't known by its name, which two can share (O, A10).
- **A run told** that the twin [has started already](#the-switch) is refused.
- **No API makes a run** but [a dispatch](#dispatches) and a re-run (D), and none reports a job. A [job's token](#job-tokens) can't do that either.

### Derived state

**Jobs**, after every event of a run: a job whose needs have all completed is made then, queued if its `when` or [`if`](#conditions-a-plan-has-no-word-for) holds, else skipped, and what needs it is asked in turn. Before that it doesn't exist (O: made in the second its last need completed, or the next). Several at once are made in the plan's order (twin), in the second of what brought them on; the first ones can come later than their event, by [`workflow_run_delay`](consistency.md#workflow-runs). They come before [a merge](event-log.md#an-event-the-twin-makes) the same event allows (twin).

| `when` | The job runs if |
| --- | --- |
| `success` | Every job it needs, and those they need in turn, succeeded (P: "a failure or skip applies to all jobs in the dependency chain from the point of failure or skip onwards") |
| `failure` | One of them failed (P: "if any ancestor job fails") |
| `always`, `not_cancelled` | Its needs are over (P) |
| `never` | It doesn't |

**A matrix that is skipped is one job**, named by its `matrix_name`, as it is never expanded (O, A21). It has the place of the matrix's first job in the plan, and the other places are over with it: the run completes, and what needs the matrix is asked. A branch that requires `test (linux)` waits for good, since no check has that name (I). Without a `matrix_name`, a matrix of several jobs is queued like any other when its needs are met, and an event that would have it skipped is refused by name before it is recorded: the report that ends the job it waits for, or the run's own request. When it is a cancel or the clock that ends it, nobody is there to refuse, and it is named by its key (twin), so no other job may have that name. A job of a matrix that is run again alone, and is skipped or cancelled as it is made beside those that are copied, keeps its own name (twin).

A failure under `continue_on_error` counts as a success for the jobs that need it (believed). GitHub's page on status checks says a skipped check "is treated as a success for dependent checks", against the page on `needs`: the second is followed.

A job may be planned without labels, as some skipped ones are listed (O): what could queue it is refused by name (twin): with `always`, `not_cancelled` or an `if` the request, as the clock may be what queues it; with `failure` the report of the first failure it would run on; with `success` the report that ends the last job it needs. A skipped job is completed as it is made, on no runner (O), with all three of its times that second. GitHub's `completed_at` is sometimes one second before its `started_at` (O), which the twin doesn't copy.

**The run and its suite** have one state, from one function of the plan and the latest attempt's jobs, called by the domain and the projection. It replaces `SuiteState` for Actions' suites, which looks only at jobs that exist. The suite has its run's conclusion (O).

| Status, first that holds | When (believed, A22) |
| --- | --- |
| `completed` | Every job of the plan has completed or been skipped, so never between two jobs |
| `queued` | A job is, whatever the others do |
| `in_progress` | A job is |
| `pending` | A job is, or the run waits for its [group](#concurrency) (A61) |
| `in_progress` | A job has ended, skipped ones aside, and the next isn't made yet |
| `queued` | Otherwise: no job has started |

A run that has started can read `queued` again (O). The one seen had 26 jobs in progress and none queued, and read `queued` 66 seconds later in the same attempt, where the jobs of its kind that had finished took 8 to 25 minutes. So most of the 26 were very probably still running, and a queued job counts before a running one: that is inferred, as the queued job wasn't seen. A change of status, then, isn't a run starting: what announces that has to look at the attempt's first job.

| Conclusion, first that holds | When (A2) | How sure |
| --- | --- | --- |
| `cancelled` | It was [asked to stop](#cancelling) before it was over, whatever its jobs did then | O, the asking inferred |
| `failure` | A job failed, without `continue_on_error`, whatever the others did | O, beside cancelled, skipped and passed jobs; `continue_on_error` P |
|  | or timed out | Believed |
| `cancelled` | A job was cancelled, by its runner or [by the clock](#what-the-clock-does) | Believed |
| `skipped` | Every job was | O, of a run with one job; believed of several |
| `success` | Otherwise | O, with skipped jobs beside |

A suite of another App's puts `cancelled` before `failure` ([C1](domain-checks.md#open-questions)), which doesn't hold for Actions' (O).

**Other facts of a run**

- `actor` is who triggered the first attempt, `triggering_actor` who asked for the latest (O). `run_started_at` "resets on re-run" (D); `created_at` doesn't (O).
- `pull_requests` are the open ones whose head has the run's commit or branch, "not necessarily" those that triggered it (D). They come **from the run's repository, into any**: a run for a fork's pull request has none, and a run of `main` has those that take `main` into forks (O). A private fork's are listed to who can see it (believed). Oldest first (twin).
- `head_repository` is the fork for a pull request from one (O), else the run's own. The event names only the branch, so the twin takes the pull request whose head is that branch at that commit, or once it has moved on the one from that branch. If they are of several repositories, or the fork is deleted or can't be seen, the run is refused over REST by name.
- `name` over REST, and a job's `workflow_name`, are what the workflow was called when the run was requested, which the event says. Two runs of one workflow were seen with other names, `PR reviewer: #199884` and `PR reviewer: #199712` (O), so where there is a `run-name` GitHub probably gives that (A32).
- `referenced_workflows` is empty: a plan can't say that a job came from a reusable workflow.
- `head_sha` of a `pull_request` run is the head's commit, though GitHub tests a merge of it (P for the merge, `GITHUB_SHA`; believed for the field).
- `CheckSuite.creator` is the person who triggered the run (believed). One triggered by an App is refused, as any suite's.

**A job** has its labels from the plan, and its runner (ID, name, group) from the report that starts it, null before (D). Its `started_at` is then, and before that its `created_at` (believed, A8; O of a skipped job). A report on a queued job with steps or a start that doesn't start it is refused, and so is a job started without saying on which runner (twin), but for one that ends `cancelled`, which no runner may have taken; the story builder has a made-up one. A report can end a job as `success`, `failure`, `cancelled` or `timed_out`, once.

### Cancelling

Built: [`actions_plan.go`](../internal/eventlog/prdomain/actions_plan.go) says which jobs stop, and `workflow_run_cancel_requested` is the one event a request appends. What follows is made by the twin, each an event of its own by `github-actions[bot]`, at once unless a line says otherwise. So a request never ends a run by itself: the last job to end does.

| Job | After `cancel` | After `force-cancel` |
| --- | --- | --- |
| Queued or pending | `cancelled` (believed: the page speaks of running jobs) | `cancelled` |
| Running | Goes on until its runner ends it, with any outcome, as it may have steps that always run (P). After 5 minutes GitHub ends it (P) as `cancelled` | `cancelled` |
| Queued or running, with `when: always` or `failure`, or an `if` that holds even so | Goes on, as long as [the clock](#what-the-clock-does) lets it: its `if:` is asked again and still true. P for a running job, the page's example being `always()`; for `failure`, which its words don't settle, and for a queued job, believed | `cancelled` (P, D) |
| Waiting for jobs it needs | Made once they are over (O), and then as below | The same |

**A waiting job** isn't made when the run is cancelled but when what it needs has ended, as in any run. In the one cancelled run seen, each of the eight came in the second or two after a job had ended, the last eleven seconds after the first (O: 019; that it is its needs is inferred, as they aren't in the API). Of the eight, four were `cancelled`, three `skipped`, and one ran.

| It has | It is | How sure |
| --- | --- | --- |
| `when: always`, not forced | Queued, and run | P; O |
| `failure` past a failure, or an `if` that holds though the run was asked to stop, `cancelled()` too, not forced | The same, as a running one goes on | Believed |
| An `if:` that is false whatever the stop did: `never`, `failure` with no failure, `success` past a failure or a skip. An `if` is asked as if each job that was cancelled had passed, with outputs nobody knows | `skipped` | Believed |
| Any other, one that hangs on such outputs too, and all that would run when forced | `cancelled` | Believed |

`failure()` "returns true if any ancestor job fails" (P), so it is as true after the stop as before: the page's rule, read literally, keeps such a job. A cancelled job is no failure.

**The evidence and the page don't settle which are cancelled and which skipped** (A6). The page is about jobs that run. By the rule for `needs` alone each would be `skipped`, as `success()` is false after a cancelled job, and four weren't. The three that were `skipped` have no labels, which the four have: so it may be the condition that tells them apart, as here, or that they call a reusable workflow, which has none.

- **A cancelled run** is `cancelled` once over, though a job that ran always failed after the stop (O), or every job passed (believed).
- **A run that waits for its [group](#concurrency)** is over at once, whatever its jobs' `if`s say (believed).
- **Asking twice** is a 202 again and gives no more time (believed). `force` after `cancel` ends what is left.
- **The answers**: 202 with `{}`, and 409 for a run that is over (D for the codes; the words believed, A16). Who can write may (P), and an App with `actions` at write (P); a reader has a 403 with the words of [a reader's other writes](domain-issues.md) (believed). An archived repository takes none.
- **`fail-fast`**: a job of a matrix that fails, without `continue_on_error`, cancels the matrix's others, queued and running (P), in the same way: a running one has 5 minutes (believed), and no `when` or `if` keeps it (believed). One may still pass before its runner hears (O: 030). The run has failed.
- **A job's steps** end with it when nobody says how: the one running is `cancelled` and those after it `skipped` (O, of jobs their runner ended).

### What the clock does

Each is a [deadline](event-log.md#a-deadline): an event of the twin's at its own second, however far the clock was moved, and moving on can bring on the next. A report in the same second [is in time](event-log.md#a-deadline) if it says so; one that comes later is refused, as for any finished job.

| Nobody reports on | GitHub ends it | How sure |
| --- | --- | --- |
| A queued job that waits for a self-hosted runner | 24 hours after it was queued: `cancelled` | P |
| A queued job that waits for one of GitHub's | Not by itself: only its run's limit does | Nothing says otherwise (I) |
| A `pending` job, or a run that waits for its [group](#concurrency) | Not by itself: only its run's limit does, which has "time spent on waiting" in it. The 24 hours begin when it is queued | P for the run; the rest, believed |
| A running job | After its `timeout_minutes`, 360 unless told: `cancelled` | P |
|  | At most 6 hours on GitHub's runner, 5 days on a self-hosted one, which takes a longer `timeout_minutes` | P |
| A job told to stop | 5 minutes after that: `cancelled` | P |
| A run | 35 days after its request, its waiting too: as if `force-cancel`led | P for `cancelled`; that no job goes on, believed |

- **Whose runner** a job waits for is read from its labels (twin): GitHub's if one is `ubuntu-…`, `windows-…` or `macos-…` and none is `self-hosted`. A larger runner has whatever label its organisation gave it, which is taken for a self-hosted one's.
- **`cancelled`, not `failure` or `timed_out`** (believed, A14). Of a job that runs too long, "Workflow syntax" says three times that it is cancelled, and "Actions limits" that it "is terminated and fails". Of one queued for a day, "Actions limits" says cancelled, and "Self-hosted runners" that it "will fail". No run of two large repositories is `timed_out` (O). A runner may [report](#derived-state) `timed_out`.
- **The 14 days** after which [a check run goes stale](domain-checks.md#derived-state) aren't applied to jobs (I). The page on checks makes no exception. But a job's conclusions have no `stale` (D), a run may last 35 days, and runs two months old still read `queued` (O), so no stale job had ended them. Why 35 days hadn't either isn't known.
- **A test that doesn't want this** reports on its jobs, has [a rule](#rules-that-run-jobs) that does, or doesn't move the clock past them. `next_due` in `GET /_twin/status` says when the next deadline is. A seed's clock starts at its last event, so loading one ends nothing.
- **An archived repository's** runs stand still, and what was due comes once it isn't archived (twin).

### Deleting a run, turning a workflow off

Built. For who can write (P for a deletion, believed for the switch, whose page doesn't say), and an App with `actions` at write (P); refused as [cancelling](#cancelling) is. Each answers 204 (D). **None sends a webhook**: no event has such an action (D).

**A deleted run**

- **Can be deleted** once it is over, or more than two weeks old (P). Another is refused by name (A11). One that wasn't over has no more jobs, and the clock leaves it alone.
- **Its artifacts go with it** (P), those of every attempt.
- **Its jobs go with it**, their check runs and annotations, and its check suite (believed, A11): each is a 404, `node(id:)` finds none, and no list or count has them. So its commit's checks are as if it had never run: a required check it passed is missing again, one it failed no longer holds a merge, which [auto-merge](event-log.md#an-event-the-twin-makes) or a [merge queue](merge-queue.md) then acts on.
- **Its workflow stays**, without a run too, and its number isn't given again (believed).
- **What was sent** of it stands, and can be sent again.

**A disabled workflow** (P but for what a line says)

- **Nothing triggers it.** A run told of is refused, so a harness hears that GitHub would have made none (twin). The runs it has go on, and can be cancelled and deleted (I for the two). None is run again (P).
- **It reads `disabled_manually`** (D), by its ID, its file, in the list and as `Workflow.state`, and `active` once enabled. `updated_at` moves with each (believed). Nothing brings about `disabled_inactivity`, of [a schedule](#schedules) without activity, or `disabled_fork` (A33).
- **`deleted` wins** (believed, A31): one whose [file has gone](#which-workflows-there-are) reads `deleted`, turned off or not. If the file comes back it is as it was, still off. Turning a deleted one off or on is refused by name.
- **One that never ran** can be turned off too, by its file on the default branch. So can a fork's, though its state before isn't known (A33): each operation says what the state is then (D).
- **Turning it off twice** answers as the first time and records nothing (believed).

### Re-running

Built, over REST in both versions ([the page](#sources) read for it). A run that is over is run again as another **attempt** of itself: `workflow_run_rerequested` is the one event a request appends, and what follows is made by the twin, each an event of its own by `github-actions[bot]`.

| Request | Runs again, each with all the jobs that need it, directly or not (P) |
| --- | --- |
| `POST …/runs/{id}/rerun` | Every job |
| `POST …/runs/{id}/rerun-failed-jobs` | Those that failed or timed out, under `continue_on_error` too (believed), and those that were cancelled (I: a matrix that failed fast could never pass without them) |
| `POST …/jobs/{id}/rerun` | That job of the latest attempt, whatever became of it (believed). Of a matrix, it alone: the failures of the last attempt don't stop it by `fail-fast` (believed) |

**The run** keeps its ID, its number, its check suite and its `created_at` (O). `run_attempt` goes up by one, `run_started_at` and `triggering_actor` are the request's, `actor` stays, and `previous_attempt_url` names the one before (O). The commit, the branch and the plan are those of the first (P: "the same `GITHUB_SHA` … and `GITHUB_REF`"), and so is the workflow's name (believed).

**A job that isn't run again is copied** into the new attempt (O, field by field: `TestActionsRerunsMatchPublic`).

| Of the copy | It has |
| --- | --- |
| ID, node ID and addresses, `run_attempt`, `created_at` | Its own: it is a check run made as the run is run again |
| Name, conclusion, `completed_at`, runner, steps | The job's |
| `started_at` | The job's, or for one no runner took, such as a skipped one, the copy's `created_at`. So it starts after it ended |
| `runner_group_id` | The job's, but null for GitHub's own runners, whose group is 0 (O, of two) |
| Output and annotations, and [the outputs](#outputs-of-a-job) for the jobs that need it | The job's (believed) |

GitHub makes the copies over nine seconds or so, in no order that shows (O). The twin makes them at once, in the plan's order, before the first job it queues (twin). A copy counts for the jobs that need it, and for the run's conclusion, as the job did (believed). The attempt's other jobs are made as [any run's are](#derived-state). A copy isn't a start, so the attempt is `queued` until one of its own jobs runs.

**A run with a [concurrency group](#concurrency)** comes into it again, and may wait, or cancel what is there (believed).

**What each attempt has of its own**: whether it was asked to stop, [the time its jobs and it may take](#what-the-clock-does), 35 days from its own request (believed), its `updated_at` and its jobs. The first attempt reads as it did once there is a second (O).

**Checks read the latest attempt.** A check run of an earlier one is in no rollup, meets no required check and isn't in `filter=latest`, from the request on, though the job that replaces it is still to come (believed). So a required check waits again if its job is run again, with [auto-merge](event-log.md#an-event-the-twin-makes) and a [merge queue](merge-queue.md#required-checks-on-a-group), and one whose job is copied holds what it held (believed). The suite reads its latest attempt (O).

**Of a workflow's runs on a commit, only the newest counts for a required check**, a pull request's or a merge group's: "required status checks only evaluate the latest check suite for each workflow", and a check run of an older one "doesn't count toward the requirement" (P). So an older run's success doesn't let a pull request merge while the newest is run again, whose check is then expected, and an older failure doesn't hold it. That is what is in the suite, a job's own check run and [one that a job made with its token](#job-tokens) alike: the page says it of the second ("Check runs created with GITHUB_TOKEN stay "Expected"") and of both. A **status** isn't part of a suite, and another App's check run is in that App's: either counts, whichever run it was posted from (P). `isRequired` is false where the gate doesn't read a check run (believed). What the page leaves open (A36), all believed:

- The newest is the one requested last. Running an older one again doesn't make it the newest.
- Runs for different events, a push and a pull request, are runs of one workflow and don't count apart: the page speaks of the workflow alone. Two workflow files do.
- Once the newest is deleted, the one before it is the newest. What was in the deleted one's suite is gone.
- Within the newest, a check run that a job made counts until that job is run again, and then once it is made anew (A53): a re-run keeps the suite, so by the page's words the old one may still count, and this way nothing merges on it too soon. One whose job is copied counts on.
- Such a check run and a job of one name are both read, so both have to pass (A10).
- **A run for another event than these counts for none of it**: `push`, `pull_request`, `pull_request_review`, `pull_request_target`, `deployment`, `deployment_status` (P: "For checks created by workflow jobs to be evaluated for a pull request, the workflow run must be triggered by one of these events"), and `merge_group`. So CI that a bot [dispatched](#dispatches) on a pull request's head meets no required check there, though it passed (P), nor does a check run that its job made (believed: the page speaks of those "created by workflow jobs"), and as the newest run it doesn't hide the one that does (believed, A74). A status it posts, or another App's check run, does meet one (P).
- The older run's checks are still in the rollup and in the lists. The page says so of REST's list, and nothing of the rollup, for which no recording has a run of Actions'. One that failed or goes on leaves the merge state `UNSTABLE`, as any check that isn't required.

| Refused | How | How sure |
| --- | --- | --- |
| A run that isn't over, more than 30 days after its first request, run again 50 times already, of a workflow that is turned off, or whose failed jobs are asked for and that has none | 403 | P for the 30 days, the 50 and the workflow. The code is the one the pinned `gh` takes for "cannot be rerun", and D for a job; the words are believed (A16) |
| A job of an earlier attempt | By name | Not known |
| `enable_debugger` when true | By name | (twin): no runner of the twin's has one. False or left out is taken |
| Something that would skip a matrix without its `matrix_name`, queue a job without labels, or ask an `if` of a copied job's outputs that nobody told | By name | (twin), [as a report would be](#derived-state) |

Who can write may (P), and an App with `actions` at write (P); refused as [cancelling](#cancelling) is.

**Rerequesting over the checks API** (A4). A suite of Actions', by `POST …/check-suites/{id}/rerequest` or `rerequestCheckSuite`, by a person who can write, is a re-run of all its run's jobs, the same event (believed: the one suite seen says `rerequestable: true`). By an App it is refused, as any other App's suite is (D). A job's check run, by `POST …/check-runs/{id}/rerequest`, is refused by name: that suite says `runs_rerequestable: false` (O), GitHub's page sends one to re-running the job instead, and it lists both a 403 and a 422 for a check run that isn't rerequestable (P).

## Webhooks

Built: `workflow_run` and `workflow_job`, for an App with Actions: read, and for a repository's and an organisation's own webhooks (P, D). [How deliveries work](webhooks.md) is there. [The two dispatches](#webhooks-of-a-dispatch) have webhooks of their own.

| Event | Action | Sent when | How sure |
| --- | --- | --- | --- |
| `workflow_run` | `requested` | `workflow_run_requested` | D, "was triggered". Not for a re-run: P, "does not occur when a workflow is re-run" |
|  | `in_progress` | A runner takes the first of the attempt's jobs, so once an attempt | D, "started processing on a runner"; that it is sent once is believed |
|  | `completed` | The last job is over, once an attempt | P, "regardless of whether the workflow was successful" |
| `workflow_job` | `queued` | The twin queues a job, which is once its needs are done | D, "was created" |
|  | `in_progress` | The report that gives it its runner. A report of more steps sends nothing | D, "started processing on a runner"; nothing for steps, as there is no action for it (I) |
|  | `completed` | It has an outcome, `skipped` too | P, "regardless of whether the job was successful"; D has `skipped` among the conclusions |
|  | `waiting` | As a job is made, or its turn comes, and it [waits for its environment](domain-deployments.md#with-a-protection) | D |

- **A `pending` job sends no `workflow_job`**, and `queued` once its turn has come: no action has that status, nor has the `queued` payload's schema (D for the schema; believed, A61). Its `check_run` `created` is sent as it is made. So a runner that takes what is `queued` never takes one too soon. A run that waits is `requested` with the status `pending`, which that payload may have (D). One cancelled before its turn sends `completed`, its jobs too.

- **A run's `in_progress` isn't a change of its status**, which can go [back to `queued`](#derived-state). A run none of whose jobs a runner took, all skipped or cancelled first, goes from `requested` to `completed` (believed).
- **A skipped job sends `completed` alone** (believed, A6): no runner processes it, and it is never queued. Its `check_run` sends `created` and `completed` ([W6](webhooks.md#open-questions)). Nothing shows the `queued` that GitHub may send. A skipped matrix is one job, and one delivery.
- **A job that one report starts and ends** has its `completed` sent. Its `in_progress` is [withheld](webhooks.md#driving-it), as is the run's if the run is over with it: there was no such state to tell of. A harness reports the start first.
- **Cancelling** sends nothing of its own: no action says that a run was asked to stop. Each job that ends then sends its `completed`, one that was never queued too, and the last of them the run's, once. So does what [the clock](#what-the-clock-does) ends, dated when it was due.
- **A copied job** sends nothing of its own: its `workflow_job` `completed` and `check_run` `created` are [withheld](webhooks.md#driving-it) (believed, A35). It has an ID that nobody was told of, but nothing was queued, processed or completed. Nothing says which way GitHub goes, and either answer guessed would hide the other from a test: so it stays withheld, as class [`A35`](webhooks.md#why-one-is-withheld).
- **Payloads** are REST's own [run, job and workflow](#a-run-a-job-and-a-workflow), as a `GET` just after the event has them, with the `workflow` beside a run (D). So a run's status in `requested` is `queued` (A12), and in `in_progress` it is `queued` when another job is (A25): go by the action. `workflow_job`'s `deployment` is left out, being optional (D).
- **What REST refuses by name is withheld**, that delivery alone: a run whose head repository isn't known, a run whose workflow has [a name the twin can't tell](#which-workflows-there-are) or a state it doesn't know.
- **`sender`** is who triggered the attempt, for a job's too (believed, A7; the page says only "a GitHub user"). The [`check_run`](webhooks.md#events) of the same job is still sent by `github-actions[bot]`.
- **Private repositories** (twin, A24). An App is told of the head repository and the pull requests its installation can read. An own webhook's payload is read as an owner, who may read more than whoever receives it: of a private repository it names only its own, and for an organisation's webhook the organisation's others. A pull request into another private repository is left out of `pull_requests`, and a run from another private repository is withheld. Its jobs, which name no other repository, are sent.
- **Order** (twin, A23), within one event: `workflow_job`, `check_run`, `check_suite`, `workflow_run`, so a run is over after its jobs. A job's `completed` comes before the `queued` of those that needed it, and all of them before [a merge](event-log.md#an-event-the-twin-makes) they allow. All are due in the second of their cause; `webhook_delay` and [fault rules](webhooks.md#faults-and-disorder) change that.

## Reading it

### A run, a job and a workflow

Built, over REST in both versions, for anyone who can read the repository. [`rep_actions.go`](../internal/github/rest/rep_actions.go) has one function for each body, which the [webhooks](#webhooks) call too.

- **Compared with public repositories** field by field: which fields there are, their types and nulls in each state, addresses, how the times stand to each other, runner and group names, node IDs (`TestActionsBodiesMatchPublic`, `TestActionsIDsMatchPublic`; [what differs](public-ci.md#beside-the-twins-bodies)). So a run and a job are O, but for what the next points say. **No workflow was seen**: its body is the description's.
- **A queued job** starts when it was made, until it does (believed, A8). A skipped or cancelled one that no runner took has nulls for its runner and an empty list of steps (O).
- **A matrix skipped or cancelled before it was expanded** has its labels as the file has them, `${{ matrix.os }}`, where they name the matrix (believed, as its name is so: A21), and else those its jobs run on (O). A plan told without `matrix_labels` has the ones all its jobs have in common, or none (twin).
- **A workflow** is found by its ID or its file's name (D), in the case it has (believed); by a whole path it is refused. [Which there are](#which-workflows-there-are), and what each is called, is below. Its `html_url` is the file on the default branch and its `badge_url` has its name, after the description's examples, with their slips corrected (believed). Its times have milliseconds and the reader's time zone, as those examples and as [an invitation's](rest-organisation.md) (believed).
- **`WorkflowRun.file`** of GraphQL has the workflow's path, a link to it at the run's commit, the repository as `owner/name`, and a page under the run's, `/workflow` (all believed). A run told of a commit without the file is refused by name, as a null would say that GitHub has none. Whether an App can push is refused too.
- **Who**: a classic token needs `repo` for a private repository, else a 404 (D, P). An App needs `actions` at read (P), but [in a public repository](server.md#apps), where only an artifact's download asks for it.
- Another App's check run is no job, a 404 (I).

### Which workflows there are

A repository has a workflow for each file that is directly in `.github/workflows/`, ends in `.yml` or `.yaml` (P), and is on the default branch, or was; and for each that a run has named, on whichever branch (believed).

| Fact | Where it is from | How sure |
| --- | --- | --- |
| It is one workflow, with one ID | Its path. A file under another path is another workflow, and one that comes back is the old | Believed (A31) |
| `name` | The `name:` of the file on the default branch, or of the last one there | P |
|  | The file's path, if it has no `name:` | P, "GitHub displays the workflow file path relative to the root of the repository" |
|  | The path, if [GitHub refuses](#why-a-file-isnt-read) the file | Believed (A30) |
|  | What its latest run called it, if the default branch never had it | (twin) |
| `state` | `active`, or `disabled_manually` while it is [turned off](#deleting-a-run-turning-a-workflow-off) | D |
|  | `deleted`, before either, once its file has gone from the default branch, whether it was deleted, renamed or left behind by a change of the default branch | D for the word, which is among a workflow's states; when, and that it is still listed, believed (A31) |
| `created_at` | When the default branch first had its file, or a run first named it | Believed |
| `updated_at` | When the default branch last changed the file, or it was last turned off or on, else `created_at` | Believed |
| `deleted_at` | When it went; left out while it is there | D for the field, which may be left out |

- **A file that only the twin refuses** and that has a `name:` leaves the name unknown: that workflow is "not implemented", with the file, the line and the reason, alone and in the list. Without a `name:` it is called by its path either way.
- **A fork's workflow that has never run**, nor been turned off or on, is refused by name. "Workflows don't run in forked repositories by default" (P), and what state they are in until somebody turns them on isn't said (A33).
- **When a file is read**: when somebody asks for the name. The tick of an event that moves or chooses a default branch only notes which blobs its files are (the `workflow_files` system), so no file can fail an event, and a replay does as little. The name is a function of the path and the blob, and one request reads a file once.

### The lists

Built, over REST in both versions ([`service_actions_lists.go`](../internal/github/rest/service_actions_lists.go)), for whoever may read [one of the things listed](#a-run-a-job-and-a-workflow), each of which is as it is read alone.

| REST | What it lists |
| --- | --- |
| `GET …/actions/runs`, `…/actions/workflows/{id or file}/runs` | Runs by `created_at`, newest first, a re-run where it was (O). In one second GitHub's are in no order of their IDs (O); the twin's are newest first (twin) |
| `GET …/actions/runs/{id}/jobs` | Jobs by ID, oldest first (O): with `filter=latest`, or without it, those of the latest attempt, copies too (O), and with `all` those of every one (O) |
| `GET …/actions/runs/{id}/attempts/{n}/jobs` | Those of one attempt, in the same order (believed) |
| `GET …/actions/workflows` | Workflows by ID, oldest first (believed, as the description's example is) |
| `GET …/actions/artifacts`, `…/actions/runs/{id}/artifacts` | [Artifacts](#artifacts), a repository's or a run's |

**Filters** of the lists of runs. Several narrow each other (I).

| Parameter | Keeps |
| --- | --- |
| `status` | A status or a conclusion (D), as the run reads at that moment: so a run that has started can be under [`queued`](#derived-state). No run of the twin's is `requested`, `waiting`, `action_required`, `neutral`, `stale` or `timed_out`, so those lists are empty |
| `actor` | Who triggered the first attempt, in any case (believed). An unknown login has no runs (believed) |
| `branch` | The run's `head_branch`, a fork's too (I), or a tag, exactly |
| `event`, `head_sha`, `check_suite_id` | Exactly. A SHA has to be whole |
| `created` | A date or a range in [search's syntax](rest-organisation.md#search) (P): `>=2026-01-01`, `2026-01-01..2026-01-31`, `*..2026-01-01T09:00:00Z`. A date is its whole day, in UTC (believed) |
| `exclude_pull_requests` | Every run, with `pull_requests` empty (D). It is no filter |

- **A list with a filter has 1,000 runs at most** (P), of a `total_count` that stops at 2,500 (O, of six lists). GitHub's `Link` goes on to the last page of that count (O: 25 of 100), so the pages after the 1,000th run are there and empty (believed, A26). To read more, narrow `created`. A list without a filter has and counts every run (I).
- **A value whose reading isn't known is refused by name**: an empty one, a status the description doesn't list, a short SHA, a date in another form, such as one whose `+` wasn't escaped as `%2B`.
- **A page with a run or a job that the twin can't represent is refused** by name, with the cause and its ID, as one [read alone](#a-run-a-job-and-a-workflow) is: a gap in a list would be seen by nobody. The other pages answer, as does a filter that leaves it out. A run is refused only when its fork is deleted or unseen or can't be told; a job only when it is a matrix over different labels that was never expanded, and the list of runs isn't touched by either.
- **The list of workflows** has every one [there is](#which-workflows-there-are), deleted ones too (believed, A31). A page with one that the twin can't represent is refused, naming its file.
- **Cost**: a page takes the same number of queries whatever its size, but for the open pull requests its runs are for, at two each, and none with `exclude_pull_requests`. `status` works out the state of every run that the other filters keep.
- **GraphQL** has only `Workflow.runs`: by `CREATED_AT`, newest first unless told (D), ties by ID (twin), without a cap (I). It has no list of a repository's runs or workflows, so a client goes there from a run it knows, or by `node(id:)`. The rest of a run is its suite's.

**One attempt of a run**, `GET …/actions/runs/{id}/attempts/{n}`, is the run as that attempt left it: its status, conclusion, `updated_at`, `run_started_at` and `triggering_actor`, with a `jobs_url` for its own jobs (O) and a `logs_url` for its own logs (believed). `pull_requests` are today's (believed). One there wasn't is a 404 (believed; D for its jobs). GraphQL has the latest attempt alone.

**Who may write**: a classic token needs `repo` (D), an App `actions` at write (P).

### Logs

Built: a job's and a step's as text, a run's and an attempt's as an archive, and deleting a run's, over REST in both versions ([`service_actions_logs.go`](../internal/github/rest/service_actions_logs.go), [`joblog`](../internal/github/joblog/joblog.go)). GraphQL has none (D).

```mermaid
sequenceDiagram
    participant R as Runner
    participant T as Twin
    participant C as Consumer
    R->>T: POST /_twin/events: check_run_updated, its steps with a log each
    C->>T: GET …/actions/jobs/{id}/logs, with a token
    T-->>C: 302, to a link good for a minute
    C->>T: GET /_logs/jobs/{id}/signedlogcontent?…, with none
    T-->>C: the text, read from the store as it is sent
```

**How a runner tells it.** In the [report](checks.md#github-actions) it makes anyway, by its steps or whole (twin):

```json
{
  "repo": "acme/api",
  "run": 312,
  "conclusion": "failure",
  "runner": { "id": 1, "name": "r-1", "group_id": 1, "group_name": "Default" },
  "steps": [
    {
      "name": "Set up job",
      "number": 1,
      "status": "completed",
      "conclusion": "success",
      "log": "ready\n"
    },
    {
      "name": "Run make test",
      "number": 2,
      "status": "completed",
      "conclusion": "failure",
      "log": "##[group]Run make test\n##[endgroup]\n##[error]3 failed\n"
    }
  ]
}
```

- **`log` in each step**, and the job's is theirs, one after the other (believed). Or one **`log` beside `steps`**, for a runner that can't tell them apart: the job then has a text, and no step has. Both is refused, as each would say what the other has.
- **It is a text, or a blob** of the [store](packages.md#the-blob-store), `{"digest", "size"}`. A text over 64 KiB has to be a blob, put at `/_twin/blobs/{digest}` first; a report that names one that isn't there is refused. A seed has the same fields, and the [story builder](base-world.md#the-story-builder) `.Logs(…)` and `.Log(…)`.
- **It may come early**: a step that has started may have what it wrote so far, and a later report's replaces it. That is the one way for a job that [the clock](#what-the-clock-does) or a cancel ends to have a log, as nobody reports on it afterwards.
- **If one step has a log, every step that ran has to**, once the job is over. `""` says that it wrote nothing, and a step that never started is reported as `skipped`. A report that has none of this is refused, as is one that leaves out, or skips, a step whose log was told before.
- **A log belongs to the job it was reported for**, not to its run, and goes with it into a [copy](#re-running).

**What nobody told is refused by name, and is never empty**: a 501 that names the job, and for a run's archive the first such job. On GitHub every job that ran has a log, "Set up job" writing the first lines (P for the step), so an empty one would be false, and a 404 would say that GitHub has none.

| Asked for the logs of | Answer | How sure |
| --- | --- | --- |
| A job that a runner had, over | 302 to its link, for a minute | D, P |
| A job that isn't over, or a run | 404 | Believed (A38). gh doesn't ask: "logs will be available when it is complete" |
| A job that was skipped, or stopped before a runner had it; a step that was skipped, or that isn't there | 404 | Believed (A38) |
| A run whose logs were deleted, or a job of one | 404 | Believed (A38) |
| A run made 90 days ago or more, or [the days its repository keeps logs for](actions-config.md#retention), though none of its jobs ran, unless its logs were deleted. A job that never ran is a 404 still | 410 | P for the days, "retained for 90 days before they are automatically deleted"; that they count from when the attempt that ran the job was asked for, believed; the 410 is an expired artifact's (D), its words believed (A38) |
| A run none of whose jobs ran | By name, 501 | P: GitHub has an archive, with only [its own file](#logs) |
| An attempt there wasn't | 404 | Believed |

**Who may read them**: whoever can read the repository (P), with the token and the permission of [the other reads](#a-run-a-job-and-a-workflow). **Nobody without a credential**, in a public repository too, a 403 (believed, A45). Two pages disagree: each operation's says that it "can be used without authentication … if only public resources are requested", and the page on logs that one "must be logged in to a GitHub account to view workflow run information, including for public repositories".

**The link** needs no credential and is spent from no budget.

- It is good for a minute (P) on the twin's clock, and then a 403 in the twin's words (twin). So is one that was altered.
- It has the form of the description's example, `…/signedlogcontent?urlExpires=…&urlSigningMethod=HMACV1&urlSignature=…` (D). GitHub's is on another host, one of `*.blob.core.windows.net` (P: where runners put and get logs). The twin's is on its own API's, below `/_logs/`, for the reason a [registry's blob](packages.md#where-blobs-come-from) is. A [fault rule](faults.md) can name `/_logs/**`.
- What it leads to is asked again as it is followed, so logs deleted meanwhile are a 404. A download that has begun ends well.
- The twin is held to find the log, and not while it is read and sent. No more than a buffer of it is in memory, a line without an end too. So the answer has no `Content-Length`, takes no `Range`, and one that fails half way is cut off.

**A line** has the time in front that its runner wrote it, in UTC with seven digits: `2026-01-02T03:04:05.1234567Z text` (believed, A39; D for the form, in the link's example).

- **A log whose first line has such a time is served as it was told**, to the byte: a real one can be replayed.
- **In any other, each line gets its step's start** (its job's, if the log was told whole), as `.0000000Z` (twin). The digits then don't tell lines apart, as they do on GitHub.
- **Groups and levels** are `##[group]Title`, `##[endgroup]`, `##[error]`, `##[warning]`, `##[debug]` and `##[command]` (believed, A39). They come from what a step prints, `::group::Title` and the like (P). Turning one into the other, hiding what was masked and making annotations is a runner's work, so a harness tells the first form. A `::group::` in a log is served as it is.

**The archive** is a zip, whose bytes are the same each time, in a replay too.

| File | What | How sure |
| --- | --- | --- |
| `0_build.txt` | A job's whole log: a number from 0, and the job's name | Believed, as gh finds them, whose comments say that the number is "an ordinal and cannot be mapped to the corresponding job's ID". The twin's order is the jobs' |
| `build/2_Run make test.txt` | A step's, in its job's folder, by the step's number and name | The same |
| `build/system.txt` | What GitHub itself says of a job, such as how its `if:` was evaluated, for a skipped one too | P. **Left out**, as the twin wasn't told; `X-Twin-Omitted-Files` on the download says so |
| `runner-diagnostic-logs/…` | A runner's own logs, with debug logging | P. There are none, as below |

- **Names** lose `/` and `:`, are cut to 90 UTF-16 units, and lose spaces around, as gh does with a job's to find its files in GitHub's own archives. That a step's is treated alike is inferred. gh's comment speaks of "characters in the job name that aren't allowed in file paths", so GitHub may take out more, such as `*` and `?` (A37): gh wouldn't find those, and the twin keeps them. So `Run actions/checkout@v4` is `2_Run actionscheckout@v4.txt`.
- **Two jobs whose names come to the same** are refused by name: GitHub adds a number (gh), and which isn't known (A37). So is a name with nothing left.
- **Jobs that never ran** aren't there. A job told whole has no folder, which GitHub's sometimes hasn't either (gh).
- **After a re-run**, "the archive only includes the jobs that were re-run" (P), and is the latest attempt's unless one is asked for: the others are in the archive of the attempt that ran them. A copied job's own address gives the log of the job it copies (believed).

**Deleting them** (`DELETE …/runs/{id}/logs`, 204) is for who can write (P) and an App with `actions` at write (P). It takes the logs of every job the run has had (P, "all logs"), those never told too. The run, its jobs and its `updated_at` stay as they are (believed). Of a run that goes on it is refused by name, and done twice it records nothing (A38). No webhook tells of it (D).

**Debug logging** isn't in anything that reads a run: a run and a job have no field for it (D). `enable_debug_logging` with a [re-run](#re-running) asks its runners to write more, so the request's event has `debug` for a harness to see in `/_twin/events`, and what it then tells is its own to choose (twin).

### Artifacts

Built: the five operations, over REST in both versions ([`service_actions_artifacts.go`](../internal/github/rest/service_actions_artifacts.go), [`events_actions_artifact.go`](../internal/eventlog/prdomain/events_actions_artifact.go)). GraphQL has none (D). An artifact is one archive with a name, that a job uploads as it runs: a test report, a build.

**A harness gives one in one call** (twin). GitHub's runners upload to a service of its own, which no page describes, so `actions/upload-artifact` itself doesn't run against the twin.

| Way | For |
| --- | --- |
| `artifacts` in the job's [report](checks.md#github-actions), with `files`: texts by their paths, `{"name": "junit", "files": {"junit.xml": "<testsuites>…"}}` | Test reports. The twin makes the archive, which has to fit in the event (64 KiB). The same files have the same digest always |
| `POST /_twin/actions/artifacts?job=292&name=junit`, its body the zip, up to 32 MB | Any files, while the job runs. It answers with the artifact's `id` and `digest`, and appends a report with nothing else in it |
| `"zip": {"digest", "size"}` in the report, in place of `files`, of a zip put in [the blob store](packages.md#the-blob-store) | Any size. One of 64 KiB or less has its bytes in the event, as `data` in base64 |

With `retention_days` in each. A story has [`.Artifacts(…)`](base-world.md#the-story-builder). **A job's runner is told what its run's jobs left** (twin) by `GET /_twin/actions/artifacts?job=292`: `{"artifacts": […]}`, the newest first, each with `id`, `name`, `size_in_bytes`, `digest`, `expired` and, with a blob store, `archive_download_url`, a link as [a download's](#artifacts) that needs no credential. GitHub tells a runner so in its own protocol, whatever the job's token may read; [the runner beside the twin](actions-runner.md#artifacts-between-jobs) downloads by it. Several reports of one job add up, and the one that ends it may have some: so a harness that reports once gives everything in that call. A job that no runner has, or that is over, leaves none.

| Rule | How sure |
| --- | --- |
| A **name** is taken once in an attempt, by any of its jobs: artifacts "are considered immutable", so another needs another name | P; that it is the attempt's jobs together, believed (A58) |
| Once it is deleted its name is free | Believed (A58) |
| Names are told apart by their case. None is empty or has `"`, `:`, `<`, `>`, ` | `, `*`, `?`, `\`, `/` or a control character, and nor has a path in `files`, but for its slashes | Believed: remembered of the action, which refuses them |
| **A re-run keeps what the attempts before left**, and may leave one of the same name. A run's list has all of them, and doesn't say which attempt left which | Believed (A58). gh's source has the first of each name in the list, and the newest is first |
| A copied job leaves nothing again | Believed |
| **`digest` and `size_in_bytes`** are the archive's: what is downloaded has them | P, "a SHA256 digest of the Artifact you uploaded", which a download is checked against; that the size is the archive's and not its files', believed |
| It is kept for [the days its repository keeps](actions-config.md#retention), 90 unless somebody chose, or `retention_days` of them if those are fewer: "cannot exceed the retention limit" | P. That a day is 24 hours from `created_at`, believed |
| Then it is still there, `expired`, and a download is a 410 | D for both; for how long it is still listed isn't said, and here it is for good (A59) |
| `updated_at` is its `created_at` | Believed |
| `node_id` has the old form, `MDg6QXJ0aWZhY3Qx…` | D, by the example |
| Deleting it is for good, and it is a 404 from then on | P, "it cannot be restored"; the 404 believed |
| Deleting its run deletes it; deleting the run's [logs](#logs) doesn't | P; believed |
| What isn't a zip is refused by name | (twin): whether an artifact can be one is A60 |

**The lists** are newest first (believed, A58; D that `direction` is `desc` unless told, which only a run's list takes), by ID. `name` keeps those of exactly that name (D). An empty name, or another direction, is refused by name. A page with an artifact of a run whose [`head_repository`](#derived-state) isn't known is refused, as [a page of runs](#the-lists) is: its `workflow_run` has the ID of that repository. A run [that isn't started](#a-run-that-isnt-started) has left nothing yet, so unlike a list of runs, these answer without it (twin).

**Who.** Whoever can read the repository lists and reads them, with no credential where it is public (P), and downloads with one: "people who are signed into GitHub and have read access". For a download a classic token needs `repo`, for a public repository too, as that operation's page says without a condition (P, D). Without it the twin answers 403, and 401 to nobody, with words that are remembered (A59). An App needs `actions` at read, a [job's token](#job-tokens) too. Deleting is for who can write (P) and `actions` at write (P), refused as [cancelling](#cancelling) is. No webhook tells of any of it (D).

**A download** is a 302 to a link that is good for a minute (P), on the twin's clock, as [a log's](#logs) is, and `zip` is the only format (P; any other is refused by name). GitHub's is on `*.blob.core.windows.net` (P: where runners put artifacts). The twin's is `/_artifacts/{id}.zip` on its own API's host, with the parameters of such a store's links, `se`, `sig`, `rscd` and `rsct` (believed). The answer has a length, takes a `Range`, and says to save it as `<name>.zip`. Followed too late or altered it is a 403, and a 404 if the artifact was deleted or has expired meanwhile. The twin isn't held while it is sent, and a [fault rule](faults.md) can name `/_artifacts/**`.

### Job tokens

Built. "At the start of each workflow job, GitHub automatically creates a unique `GITHUB_TOKEN`" (P), an installation token of the Actions App. In code: [`events_job_token.go`](../internal/eventlog/prdomain/events_job_token.go) gives one and ends it, [`job_token.go`](../internal/eventlog/orgdomain/job_token.go) has what it may do and holds every domain's events to it.

```mermaid
sequenceDiagram
    participant H as Harness, playing a runner
    participant T as Twin
    H->>T: POST /_twin/events: check_run_updated, the job starts
    H->>T: POST /_twin/actions/token {"job": 292}
    T-->>H: 201 {"token": "ghs_…", "expires_at", "permissions", "repository", "job"}
    H->>T: GitHub's API, git, the registries, with the token
    T-->>H: as github-actions[bot]
    H->>T: POST /_twin/events: check_run_updated, the job ends
    H->>T: the API again
    T-->>H: 401
```

**Getting one is the twin's own way** (twin). GitHub hands it to the runner inside its own protocol, and no API of GitHub's gives one or shows that there is one: nor does the twin's, outside `/_twin`. A runner in a harness asks for it once its job is in progress. The string is drawn from the seeded source, or is the `token` of the request. A seed tells the same with `{"actor":"github-actions[bot]","type":"job_token_issued","payload":{"repo":"acme/api","job":292,"token":"build-token"}}`, and a story with `.Job("build").Starts().Token("build-token")`. A job has one (P, "unique"), so a second request is refused, and so is one for a job that is queued or over. `github.token` in a file is null when it is [planned](#planning-a-run-from-a-file).

**In the log** the string is as it is, as [any token's](server.md#tokens): a made-up one, that is good for nothing but this twin. A [job's log](#logs) is served as it was told: hiding a secret in it as `***` is the runner's work.

**Its permissions** are worked out as it is given, from the job's plan and the settings as they are then:

| First that says | The token has | How sure |
| --- | --- | --- |
| The job's `permissions`, else the workflow's | Those alone: "all of those that are not specified are set to none". `read-all` and `write-all` are "all of the available permissions", with `vulnerability-alerts` at read in both | P. That `read-all` hasn't `id-token` and `copilot-requests`, which the page gives no `read`, is believed |
| The repository's default, or its organisation's where that is the stricter | `read`: `contents` and `packages` at read | P |
|  | `write`: "read and write access for all permissions" | P; that `id-token` isn't among them, believed (A56) |

- **A plan** has the first in a job's `permissions`, by the names an App's have and at `read` or `write`: `{"pull_requests":"write"}`. Left out, they are the defaults, and `{}` is none. [The planner](#planning-a-run-from-a-file) fills them from a file, a job's own in place of the workflow's.
- **`metadata`** is at read always, as every App's (believed, A56).
- **A pull request from a fork** makes each `write` a `read`, for "a pull request event other than `pull_request_target`" (P), a review's too (I). Which pull request a run is for is found [as its head repository is](#derived-state), and where that can't be told the token is refused by name. The setting that sends write tokens to forks isn't modelled.
- **The defaults** are GitHub's own four operations, `GET` and `PUT` of `/repos/{owner}/{repo}` and `/orgs/{org}` `…/actions/permissions/workflow`, in both versions. A new repository of a person's and a new organisation have `read`, and no approving (P); an organisation's repository has its organisation's until somebody chooses, and never more (P): asking for more is a 409 (D). A person needs to administer it, with `repo` or `admin:org` (P), and an App `administration` (P). What a `PUT` leaves out stays (believed).

**Its reach** is the repository of its workflow (P), a person's too, where no other App can be installed in the twin. Of any other it reads what is public.

**It ends** when it is revoked (`DELETE /installation/token`), or when its job does, whoever ends that: its runner, a cancel or [the clock](#what-the-clock-does). Else 24 hours after it was given (P: "it can only be refreshed for up to 24 hours", and on GitHub's own runners a job has 6). From then it is a 401 `Bad credentials`, as any expired token (believed, A57), and an event that says such a job did something is refused. So is one after a [re-run](#re-running): the new attempt's jobs are other jobs, with tokens of their own.

**What it does** is by `github-actions[bot]`: a comment's `user`, with `performed_via_github_app` the Actions App, GraphQL's `author`, a push's pusher, `merged_by`, and a webhook's `sender`. It can do [what the twin lets an App do](app-writers.md), by its permissions, and [publish packages](packages.md#who-may-do-what), which another App can't. Beside that:

| It can't | Answer | How sure |
| --- | --- | --- |
| Start a run, but by the two dispatches, and by a pull request it opens or pushes to, whose runs wait for approval | [None is made](#what-a-workflow-file-starts) | P |
| Push a commit that changes a workflow file, [to any ref](#workflow-files) | git's refusal: "refusing to allow a GitHub App to create or update workflow … without `workflows` permission" | Believed: `workflows` isn't among a workflow's permissions (P), the words are remembered |
| Give a branch somebody else's change of one, by a push, a merge, an update of a pull request's branch or a merge queue | [By name](#workflow-files) | A55 |
| Approve, or ask for changes | By name, 501. The setting that allows approving is stored and served, and decides nothing yet | A54 |
| Open a pull request, write to a plain issue and the rest that [no App can](app-writers.md) | By name | (twin) |
| Read `viewer`, or anything of a person's own | The 403 of any installation token | [As any App's](server.md#apps) |

<a id="workflow-files"></a>**Workflow files.** `checkJobRef` asks it of each ref that a job makes or moves, a tag's and any other's too:

- **A commit that no ref of the repository had** may not write a workflow file: have one that is in none of its parents, or be without one that all have. Each is asked, not only the last, so that none comes in by a tag, on a second ref of the push or under a commit that takes it back.
- **A branch that is there keeps its workflow files as they are.** A fast-forward of `main` to a branch where somebody else changed one is refused, as a merge of that branch over the API is, and an update of a pull request's branch that brings in its base's change. GitHub may let a job do these, as the commits are there already: no page says, so each is refused by name (A55). Merging a branch that changes none goes through.
- **A branch made at a commit the repository has is taken**, and so is a tag made or moved there: that writes nothing, and is what a job that starts a backport or moves `v1` does. So a job can delete a branch that isn't protected and make it again elsewhere, which a rule for branches wouldn't see.

**A check run it makes** goes in its own run's check suite (believed, A53), and is no job: the jobs API doesn't have it, no `workflow_job` tells of it, its page is `/runs/{id}`, and it doesn't change how the run ends. It stays, as one of an attempt, when the run is [run again](#re-running) (believed), and goes with the run when that is deleted. Asking for it again is refused by name: that resets its check suite, which here is a workflow run. A required check of its name reads it [while its run is its workflow's newest](#re-running) on the commit, which is why GitHub advises a status, a check run by an App of one's own, or a job of the name instead (P). GitHub puts one in "any existing GitHub Actions check suite on the commit" (P); here it is its own run's. One on another commit than its run's is refused by name, and so is changing a job's own check run.

**The mark.** An event that a job caused has the job's ID beside its actor: `{"actor":"github-actions[bot]","job":292,…}`. Whether a job's token did something is read from the actor alone, as on GitHub nobody else is that bot: a push told by a seed as `github-actions[bot]` is a token's, whichever job's. What decides that a run isn't started asks that of each trigger, so that the dispatches can pass.

**Its rate limit** is [its repository's](rate-limits.md#whose-budget), 1,000 requests an hour (P).

### Handing a job to a runner

Built ([`actions_handoff.go`](../internal/eventlog/prdomain/actions_handoff.go), [`control_job_handoff.go`](../internal/server/control_job_handoff.go)). GitHub gives a runner its job with the steps to run and the contexts worked out, inside its own protocol, as it gives the token. The twin's own way (twin) is `GET /_twin/actions/job?job=292`, for whoever plays a runner, such as [the one beside the twin](actions-runner.md):

```json
{
  "job": 292,
  "key": "release",
  "name": "release",
  "status": "queued",
  "stopping": false,
  "repository": "acme/api",
  "labels": ["ubuntu-latest"],
  "timeout_minutes": 360,
  "continue_on_error": false,
  "run": { "id": 290, "number": 7, "attempt": 1 },
  "workflow": {
    "path": ".github/workflows/release.yml",
    "sha": "…",
    "text": "name: Release\non: …"
  },
  "contexts": {
    "github": {
      "ref": "refs/tags/v1.2.0",
      "ref_name": "v1.2.0",
      "ref_type": "tag",
      "event": { "ref": "refs/tags/v1.2.0" }
    },
    "inputs": {},
    "vars": { "REGION": "eu-west" },
    "secrets": { "DEPLOY_KEY": "hunter2" },
    "needs": { "build": { "result": "success", "outputs": { "file": "api.tgz" } } },
    "matrix": null
  },
  "unknown": [
    "/github/token",
    "/github/api_url",
    "/github/event/compare",
    "/github/event/repository/*",
    "/strategy"
  ]
}
```

- **The contexts are those the twin [planned the run with](#what-the-twin-knows-of-a-run)**, kept as it started the run, so a runner and the plan can't disagree. Beside them, what only a job has: `github.job`, its ID in the file (P), `github.run_attempt` and `github.triggering_actor`, who asked for this attempt (P), `needs` with each result and the outputs that were told, `matrix`, and `strategy` as the planner has it.
- **What the twin doesn't know is named, and is never null**: `unknown` has a JSON pointer from `contexts` for each such place, and one that ends in `/*` for every property of a map that isn't in the JSON. A runner that reads one of them in an expression has to refuse it by name. A property that isn't known is left out of the JSON, so `github.event`, which a runner writes to the file at `GITHUB_EVENT_PATH`, lacks members that GitHub's has: the gap is [the payload's](#other-events).
- **`vars` and `secrets`** are [the repository's, and its organisation's that it may read](actions-config.md#what-a-job-has): `vars` as the run was planned with them, `secrets` as they are when the job is handed, without `GITHUB_TOKEN`, and none for a fork's pull request (P). A secret that nobody can read is among `unknown`, as `/secrets/NAME`, and never empty. One that isn't set isn't there, and reads as an empty text (P).
- **`github.token`** is among them: it is [asked for apart](#job-tokens). So are `api_url` and `graphql_url`, and `server_url` is GitHub's own, `https://github.com`, as the plan had it: a runner that is to reach the twin puts in the address it knows the twin by.
- **A matrix's values are texts** (twin): the plan keeps them as GitHub writes them, so `matrix.node` of `[18, 20]` is `'20'`. An expression converts it back where it compares it with a number (P).
- **`strategy` in a job without a matrix** isn't known, as [the planner](#planning-a-run-from-a-file) has it.
- **The workflow file** is the text of the commit that the run was planned from, with that commit: the test merge's for a pull request. GitHub sends a runner the steps; here a runner reads those of `jobs.<key>` itself, as the twin [doesn't look into them](#what-becomes-of-each-attribute).
- **`stopping`** says that the job's runner was asked to stop it, by [a cancel](#cancelling) or a failure in its matrix, while the job is still its runner's to end.
- **It is a read**: no event, at any time of the job's life, and of its run's latest attempt only.
- **A run that somebody told** with its plan has no contexts, as the file and the trigger were theirs: a 422, by name. So has a job of an attempt that isn't the latest.
- **A saved log** hands the same: the twin works the contexts out again as it loads.

### Rules that run jobs

A harness says once at [`/_twin/runners`](runners.md) how jobs go, or in a seed, and a push, a dispatch or a re-run then has its whole run by itself, on the twin's clock. The twin tells of each job what a runner would: a `check_run_updated` as it starts and one as it ends, by `github-actions[bot]`. So everything that reads a run, the checks, the merge gate and webhooks among them, is as if a runner had reported. Without a rule a job stays `queued`, as on GitHub with no runner. The rules are the twin's own; what of GitHub's they meet is labelled where it is described.

A test that fails the first time and passes when it is run again, and whatever needs it:

```sh
curl localhost:8080/_twin/runners -d '{"name": "test", "labels": ["matrix.node=20", "attempt=1"], "run_for": 60, "outcome": {"conclusion": "failure",
  "steps": [{"name": "Set up job", "run_for": 2, "log": "ready\n"}, {"name": "Run npm test", "conclusion": "failure", "log": "##[error]1 failed\n"}],
  "artifacts": [{"name": "junit-*", "files": {"junit.xml": "<testsuites/>"}}]}}'
curl localhost:8080/_twin/runners -d '{"run_for": 60, "outcome": {"conclusion": "success", "log": "ok\n"}}'
```

**A rule matches a job by**

|  |  |
| --- | --- |
| `name` | Its name, `test (ubuntu-latest, 20)`, or its ID in the file, `test`, which the jobs of a matrix share |
| `labels` | Its `runs-on`. The twin's own: `repo=acme/api`, `workflow=` (the file's path, its last part `ci.yml`, or the workflow's name), `event=`, `branch=` (the run's `head_branch`), `attempt=`, from 1, and `matrix.os=` for each value of its matrix, `matrix.os.name=` for one inside another |
| `runner` | The name its runner has: nothing waits for it. A `*` in it is a number of the job's own, as a runner's is that is made for one job. It is in the group `Default`, 1. Left out it is `GitHub Actions <number>` on [GitHub's runners](#what-the-clock-does), as observed, and `runner-<number>` on others |

- **A job is a rule's once it is `queued`**, and its seconds count from then: not while it waits for what it needs, for `max-parallel` or for a [group](#concurrency). One in a repository that is archived waits until it no longer is.
- **A run whose workflow file [can't be started](#a-run-that-isnt-started)** has no jobs for a rule. `GET /_twin/actions` has it, by name. Tell the run, and its jobs are run by the rules.
- **No [token](#job-tokens)** is given to a rule's job, as nothing would use it. A harness can ask for one while the job runs.

#### How a job ends

| Field of `outcome` |  |
| --- | --- |
| `conclusion` | `success`, `failure`, `cancelled` or `timed_out`. It has to be said |
| `log` | The whole [log](#logs), as a text or by its digest. Without one, here or in the steps, the job's logs are refused by name |
| `steps` | In their order, each with a `name`; `conclusion`, `success` unless it is said, or `skipped` after a step that failed; `run_for`, its seconds, where those that don't say share what is left of the job's; `always`, for one that runs after a failure and in a job told to stop; and `log`, in each that runs or in none |
| `outputs` | What it sets for the [jobs that need it](#outputs-of-a-job). Left out, it sets none |
| `output` | Its check run's `title`, `summary`, `text` and `annotations`, [as the checks API has them](checks.md) |
| `artifacts` | What it [leaves](#artifacts). A `*` in a name is the job's name, as an attempt has one of each name |

- **While it runs** the job's first step is `in_progress` and the others `queued`: all of them are told as it ends, each with its own times. So a rule costs two events a job, however many steps it has.
- **Told to stop**, by a [cancel](#cancelling) or by `fail-fast`, the job is `cancelled`. The step that runs ends at that second, with the line that GitHub's runner writes in its log (remembered); those marked `always` run then, 5 minutes at most (P); the rest are skipped. It leaves no output and no artifact. A job whose own `if` holds even so goes on.
- **Out of its [time](#what-the-clock-does)** it is `cancelled` at that second, and nothing runs after. One whose `run_for` is just its timeout has made it (twin).
- **Forced to stop**, it ends without a word of its runner, so without a log. A rule without an `outcome` starts the job and is lost, which the clock then ends.
- **An outcome that no job can have is refused with the rule** (422): steps that take longer than the job, a job that fails while no step of it does, a file that isn't there.
- **One that the run then refuses fails the job, with the reason in its log**: an artifact of a name that another job of the attempt took, outputs that make a later `if` fail. If its failure is refused too, as it would skip a [matrix without a `matrix_name`](#derived-state), `GET /_twin/runners` says so as `held`, and the clock ends the job in its time.
- **The answer to a write** is of what the write came to: a rule that takes no time has a new run's jobs start after it, and end.

## Reading a workflow file

`workflowfile.Read` ([`internal/github/workflowfile`](../internal/github/workflowfile/workflow.go)) takes a file's text and gives the workflow, or every reason it can't. It is a pure function: no state, no clock, nothing looked up, and nothing evaluated.

- **An expression stays in its text**, `${{ }}` and all, wherever the pages allow one: a name, an `if`, a label, a flag, a number, a matrix or a part of it. [The planner](#planning-a-run-from-a-file) checks that it is one GitHub accepts there. An `if` may be without the braces (P), so all of it is one.
- **A job's name is as written**, so `Job.MatrixName` is what a plan's [`matrix_name`](#causes) needs: `test (${{ matrix.os }})`, or the job's ID for a matrix without a name (believed).
- **What isn't said is told from what is**: `types` that are missing mean an event's default ones, which for `pull_request` and `pull_request_target` are `opened`, `synchronize` and `reopened`, and for any other all (P). `fail-fast` is true, a concurrency group's `queue` is `single` and an environment makes a deployment (P).
- **One text does for a list of them**, as in `branches: main` and `types: published` (believed, but for `needs` and `runs-on`: P).
- **What isn't checked here**: that expressions can be evaluated and that a matrix makes 256 jobs at most, which [the planner](#planning-a-run-from-a-file) does; and, for whoever starts the run, that a called workflow is there and takes what it is given, that a time zone exists, and the 5 minutes that are the shortest interval of a schedule.

### What becomes of each attribute

Every attribute the pages have. **Read**: it is in the result. **Kept**: only a runner reads it, or the cache for it, so the result has its name in `Kept` and it isn't looked into. Of the steps, the attributes' names are checked, that each does one thing, and what [a page says a step can't be](#why-a-file-isnt-read). Any other key is refused as unknown. A test holds this table against the code.

| Where | Read | Kept |
| --- | --- | --- |
| The top level | `name`, `run-name`, `on`, `permissions`, `concurrency`, `jobs` | `env`, `defaults`, `cache-mode` |
| A job | `name`, `needs`, `if`, `runs-on`, `strategy`, `continue-on-error`, `timeout-minutes`, `permissions`, `concurrency`, `environment` | `steps`, `env`, `defaults`, `container`, `services`, `outputs`, `snapshot`, `cache-mode` |
| A job that calls a workflow | `name`, `needs`, `if`, `uses`, `with`, `secrets`, `strategy`, `permissions`, `concurrency` | `cache-mode` |
| A step |  | `id`, `name`, `if`, `uses`, `run`, `with`, `env`, `shell`, `working-directory`, `continue-on-error`, `timeout-minutes`, `background`, `wait`, `wait-all`, `cancel`, `parallel` |
| `strategy` | `matrix`, `fail-fast`, `max-parallel` |  |
| `runs-on` | `group`, `labels` |  |
| `concurrency` | `group`, `cancel-in-progress`, `queue` |  |
| `environment` | `name`, `url`, `deployment` |  |
| `on.schedule` | `cron`, `timezone` |  |
| An input | `type`, `description`, `required`, `default`, `options` |  |
| A secret of `workflow_call` | `description`, `required` |  |
| An output of `workflow_call` | `description`, `value` |  |

`on` takes the 33 events of the page on them, each with the activity types and the filters it has there. **What is read may still not be built**: a run made from a file has to plan from each of these or be [refused by name](#refusals).

### Why a file isn't read

Each reason has a name, a place such as `jobs.test.strategy.matrix.os[1]`, the line, and words, which are the twin's own: no page quotes GitHub's. Whose it is decides what comes of it:

- **GitHub's**: a page says that it refuses this, or that it can't be. It then "prevents your workflow from running", or the workflow "fails to run" (P). What that looks like over the API no page says (A30).
- **The twin's**: no page says what GitHub does. Nothing that would depend on it is answered.

All are given at once, GitHub's first: a file that GitHub refuses is refused as it does, whatever else the twin can't read in it.

| Reason | Whose | When |
| --- | --- | --- |
| `malformed` | GitHub | It isn't YAML: "a parse error that prevents your workflow from running" |
| `file-too-big` | GitHub | Over 500 KB, which "will not start runs". That these are of 1,024 bytes is believed |
| `exclamation-mark` | GitHub | A text that begins with `!` and isn't quoted, as an `if` or a pattern "must" be |
| `component-missing` | GitHub | No event, no job, or a job without a runner or steps: what "a workflow must contain" |
| `job-id-invalid` | GitHub | An ID that doesn't start with a letter or `_`, or has more than letters, digits, `-` and `_` |
| `job-id-taken` | GitHub | Two jobs of one ID, which "must" be unique |
| `filters-together` | GitHub | `branches` with `branches-ignore`, and so for `tags` and `paths` |
| `filters-negative` | GitHub | A filter with only patterns that begin with `!` |
| `cron-invalid` | GitHub | Other than five fields of what the page allows, `@daily` among them |
| `input-invalid` | GitHub | A type that isn't listed, or none for a called workflow's; `options` for other than a `choice`; a default that isn't one of them; over 25 of a dispatch |
| `access-invalid` | GitHub | A permission's access that it can't have, such as `vulnerability-alerts: write` |
| `queue-and-cancel` | GitHub | `queue: max` with `cancel-in-progress: true`, "a workflow validation error" |
| `call-invalid` | GitHub | A job that calls a workflow with a keyword it can't have; a `uses` with an expression, with `$/` and a ref, or with `refs/heads/` |
| `step-invalid` | GitHub | An `if` on a `wait`, `wait-all` or `cancel`; an `id` that another step has; a timeout that isn't a positive whole number |
| `attribute-unknown` | twin | A key that isn't in the table, or that the event doesn't have |
| `attribute-missing` | twin | No `cron`, no `group`, a choice without `options` |
| `event-unknown` | twin | An event that isn't on the page |
| `value-shape` | twin | A list where the pages have a text, a null where they have something, `'true'` in quotes for a flag |
| `value-not-documented` | twin | A value outside what the pages list, or an empty list |
| `number-unclear` | twin | [Below](#yaml) |
| `key-twice` | twin | A key twice in one map, or two jobs or variables of a matrix that differ only in their case |
| `key-not-text` | twin | A map's key that is null, true or a list |
| `merged` | twin | `<<`: the page on anchors and aliases doesn't have it |
| `tagged` | twin | A YAML tag, such as `!!set` |
| `several-documents` | twin | Two YAML documents in the file |
| `excessive-aliasing` | twin | Aliases that make over 100,000 values |
| `needs-unknown`, `needs-cycle` | twin | A need of a job that isn't there, and jobs that need each other. GitHub surely refuses both, but no page says so |
| `step-type-unclear` | twin | A step that does nothing, or two things |

### YAML

**It is YAML 1.2**, whose specification the pages link to for anchors and for lists, read by its core schema (believed, A34). So `on`, `yes` and `off` are texts, `22:22` and `2026-01-02` too, `010` is ten and `0o10` eight.

- **A number is a number in a matrix**, and GitHub writes one in decimal: `python-version: [3.9, 3.10]` is 3.9 and **3.1**, as people find out (P for how an expression writes a number; that a matrix's is one, believed). Quoted, it is the text.
- **Where a text belongs**, a number or `true` is taken if GitHub would write it as the file does, `name: 2026` but not `name: 1.10`. Otherwise it is `number-unclear`, as is a number that would get an exponent or lose digits.
- **Anchors and aliases are read** (P). An alias stands for what its anchor marks, in whole jobs too.

The nodes come from `go-faster/yaml`, as for [Buildkite's steps](buildkite.md#yamls-traps). The two readers share no code: what is the same is a walk over the library's nodes, and what a plain value is, which refusals there are and what a merge does all differ.

## Planning a run from a file

`workflowplan.Of` ([`internal/github/workflowplan`](../internal/github/workflowplan/plan.go)) takes a workflow that was read and what is known of the run, and gives its title and its jobs as [a run's request](#causes) has them, or every reason it can't. It is a pure function too. [Whoever starts the run](#what-the-twin-knows-of-a-run) says what is known, and gets the [concurrency groups](#concurrency) of the run and of its jobs with them. What an expression can't have where it is, by the page's table, is refused first, reached or not, in every attribute the reader reads.

**What is known** is the caller's to say: `github` by property, with the event's payload, `inputs`, and `vars`. **Two kinds of nothing are kept apart**:

- A property that isn't there is null, an empty text where one belongs (P). So are `inputs` of a run that wasn't dispatched, `matrix` in a job without one, `needs.x` of a job that isn't a direct need, and `github.token` and `github.job` outside of steps (P for each).
- A value the twin doesn't know, such as `github.triggering_actor`, isn't null. If the outcome depends on it the file is refused by name, and else it isn't: `github.event_name == 'push' && github.triggering_actor` is false for a pull request.

### Expressions

| Rule | How sure |
| --- | --- |
| Literals, operators and what binds most, functions, object filters; `format`'s braces; `case` | P |
| `==` of two kinds compares them as numbers. A text is a number if it is one in JSON, so `'01'` and `'0x10'` aren't. Lists and maps are equal only to themselves | P |
| Texts, properties, contexts and functions are told apart without their case | P; for contexts and functions, believed |
| `&&` and `\|\|` give one of their operands | P, by an example |
| `<` of two texts compares them as texts, so `'10' < '9'` | Believed (A42) |
| A number is written in decimal, "exponential for large numbers" | P. That it has 15 digits, and `1E+15` from there, believed (A42) |
| `toJSON` has two spaces a level | P, "pretty-print"; the two, believed |
| An item past the end of a list is null | Believed |

A list or a map where a text belongs is refused, as the page says only that it isn't converted. So is `contains(list, x)` where comparing loosely and as texts differ, as for `true` in `['true']`.

**A text with several expressions** has each as a text. One that is a single `${{ }}` gives what it gives, a list of labels too. An `if` with anything beside its `${{ }}`, the end of a line in a `|` block among them, is refused: GitHub may well take it for a text, which is always true (A44).

### A matrix from a file

By the page on [variations of jobs](https://docs.github.com/en/actions/how-tos/write-workflows/choose-what-workflows-do/run-job-variations), whose examples are the tests.

- **Its jobs** are in the order the page has: the first variable changes last, and what only `include` has comes after. The IDs that GitHub gives them [aren't in that order](public-ci.md#actions) (O); the twin's are.
- **`exclude`** takes out each combination that has all of an entry's values (P). **`include`**, after it, adds an entry to each combination whose own values it doesn't change, over what an earlier entry added, and is a combination of its own if it fits none (P).
- **Values match** if they are the same. If they are only alike, as `16` and `'16'`, `x` and `X`, or a map and a part of one, it is refused where it decides (A43).
- **At most 256 jobs** (P), counted after `exclude`. A matrix, a variable, `include` or `exclude` can be an expression, of anything known. From a job's output it is refused.
- **A job's name** without a `name:`, or with one that has no expression, has the matrix's values after it: `test (default, 5, 10, large)`. O for the form, of 145 jobs whose last value is their runner's label; that they are the job's ID and its values is inferred, as the files weren't read. Believed (A40): values inside others are there in their order, those of `include` too, empty ones aren't, and a name over 100 characters is cut to 97 and `...`.
- **A name with an expression** is what it comes to, or the job's ID if that is nothing (believed). In a matrix, one that reads neither `matrix` nor `strategy` is refused (A40).

### When a job of a file runs

GitHub asks an `if` when the job's needs are over; without a status function it is `success() && …` (P). The planner asks it when the run is requested, with all that is known then, and three things come of it:

1. **A word**, [`when`](#causes), if it says the same as one whatever the needs come to. `always() && github.event_name == 'push'` is `always` for a push and `never` for a pull request, and `needs.build.result == 'success'` is `success`.
2. **An expression**, of what is left: status functions, and `needs.x.result` and `needs.x.outputs.y`. `always() && contains(needs.*.result, 'failure') && github.ref == 'refs/heads/main'` leaves `always() && contains(needs.*.result, 'failure')`.
3. **A refusal**, if it depends on something the twin doesn't know.

**A job that is certain to be skipped** has its result already. So what needs it is skipped too, or asked with `skipped` and no outputs. Such a job isn't refused for what a run can't be told of a job that runs, a group of runners or a workflow it calls, as none of it happens. A matrix that is certain to be skipped isn't expanded, and may come from an output.

A job without needs is asked at once, and has a word always: one that a cancelled run would let go on is `always`.

### Conditions a plan has no word for

`!failure() && !cancelled()`, `needs.build.result != 'failure'` and `needs.changes.outputs.src == 'true'` are common, and `when` can't say them. A planned job then has an **`if`**, in place of `when`.

- **It is GitHub's language**, whoever wrote it, the planner or a story by hand: status functions, and `needs.x.result` and `needs.x.outputs.y` of the jobs it needs. Without a status function it is `success() && …` (P), so the planner leaves `always() && …` where that is meant. Refused at the request: one beside a `when`, one that can't be read or that reads anything else, a job without labels.
- **It is asked where `when` is**, in one place ([`actions_condition.go`](../internal/eventlog/prdomain/actions_condition.go)): once what the job needs is over, in any attempt, and again when the run is asked to stop, by [the same rules](#cancelling). Until then there is no such job, and a required check of its name is expected.
- **`needs.x.result`** is one of four (P):

| Result | Of a job | Of a matrix (believed, A41) |
| --- | --- | --- |
| `success` | It passed, or failed under `continue_on_error` (believed, A41) | None failed or was cancelled, and one passed |
| `failure` | It failed, or timed out (believed) | One failed |
| `cancelled` | It was cancelled, by its runner, a stop or the clock | One was, and none failed |
| `skipped` | It was skipped | It was, as one job |

- **Replay**: all it asks about is in the log, so a log replays as it does with `when`. What depended on the run's context was worked out before. To correct a rule here has the price of correcting one of `when`'s: a log whose jobs would now come out otherwise is refused at the first of them, by name.
- **Its result is never guessed.** One that fails, such as `fromJSON` of an output that isn't JSON, is refused at the report that would have it asked, and nothing is recorded: what GitHub makes of the run isn't known (A44). Where nobody is there to refuse, as when the clock ends the job it reads, it doesn't hold (twin).

### Outputs of a job

`outputs` in the report that ends a job (`check_run_updated`) are the names and texts it sets for the jobs that need it, as its runner works them out "at the end of each job" (P). Only a plan's `if` reads them; no API does.

- **Left out, nobody told them; `{}` says that there are none.** A report that leaves them out is refused by name if the `if` of a job still to come may read them, whatever becomes of the other jobs and if the run is cancelled. It is refused at that report, as a job that is over takes no other. So is a [re-run](#re-running) that would ask about a copied job's.
- **One that isn't among those told is empty**, and one told as empty "is not set" (P). A job that was skipped, that no runner took, or that the clock or a stop ended has none (twin).
- **Of a matrix** they are those of all its jobs together, and "the last matrix job that runs and sets the output" has it (P): the last to end (believed), where one that is run again is later than those copied.
- **At most** 1 MB a job and 50 MB a run, by their length in UTF-16 (P); that names count, and an MB has 1,024 KB, is believed. More is refused by name, as what GitHub does then isn't said (A46).
- In `toJSON(needs)` they are in the order of their names (twin): the log doesn't have the file's.

### Why a file isn't planned

Whose a reason is [means the same](#why-a-file-isnt-read) as for the reader's.

| Reason | Whose | When |
| --- | --- | --- |
| `context-unavailable` | GitHub | A context where the page's table doesn't have it, as `secrets` or `matrix` in a job's `if`: they "may not be used anywhere else" |
| `function-unavailable` | GitHub | The same for `hashFiles` and the status functions |
| `double-quotes` | GitHub | `"` around a text, which "will throw an error" |
| `matrix-too-big` | GitHub | Over 256 jobs of one matrix |
| `job-output`, `job-result` | twin | An output or a result that a name, a label, a flag, a group or a matrix has to have before the job is over |
| `runner-only` | twin | A property of `github` that is about a step or a runner's files, such as `github.workspace` |
| `value-unknown` | twin | Anything else that the caller didn't say |
| `expression-malformed` | twin | It isn't an expression, or a `${{` isn't closed. GitHub surely refuses it, but no page says so |
| `name-unknown`, `arguments-wrong` | twin | A context or a function that isn't there, a job that a plan's `if` reads and doesn't need, and a function without the values it needs |
| `cast-unclear` | twin | A list or a map as a text, a property of what isn't known yet, a predicate of `case` that isn't true or false |
| `json-invalid` | twin | `fromJSON` of a text that isn't JSON, an empty one too, or with a name twice but for its case |
| `if-mixed` | twin | [Above](#expressions) |
| `value-unusable` | twin | What an expression comes to doesn't belong there: a text for a flag, an empty label or group, `cancel-in-progress` that is true with `queue: max` |
| `match-unclear`, `exclude-unknown`, `matrix-empty` | twin | [Above](#a-matrix-from-a-file); an `exclude` of a name that is no variable; a matrix, or a variable of one, with nothing in it |
| `name-unclear` | twin | [Above](#a-matrix-from-a-file) |
| `too-much` | twin | An expression over 21,000 characters or nested over 50 deep, a text over 1 MiB, or a file that would take too long |
| `unplanned-group`, `unplanned-call` | twin | What a run's request has no words for yet, in a job that may run: a group of runners, a workflow it calls |

Two jobs of one name are planned, and [refused](#refusals) when the run is requested. `permissions` go into the plan of each job that may run, [for its token](#job-tokens).

## What a workflow file starts

Built for `push`, `pull_request` and `merge_group`, by the rules here, for [dispatches](#dispatches), and for [the other events](#other-events) ([`actions_starts.go`](../internal/eventlog/prdomain/actions_starts.go), [`actions_triggers.go`](../internal/eventlog/prdomain/actions_triggers.go)). After each event the twin compares the refs, the pull requests and the merge queues with what they were, whatever event it was: a git push, a merge, a file written over the API, auto-merge or a queue's landing. Each trigger that comes of it looks at the workflow files of its commit, and each file that listens is a run: the same `workflow_run_requested`, [made by the twin](event-log.md#an-event-the-twin-makes) right after the event, at its time.

| Trigger | The run's commit and branch | The file is read from (P) | Its actor |
| --- | --- | --- | --- |
| `push`: a branch or tag made or moved | What was pushed, an annotated tag's commit; the ref's short name | The same commit, so one that isn't on the default branch counts | Who pushed, merged or wrote it; the merge queue's bot for what a queue does (believed, A48) |
| `pull_request`, by its activity | The head's; its branch | The test merge, so files of either side count. Of one that was merged, the branch it was merged into | Who did it |
| `merge_group`, `checks_requested` | The group's; `gh-readonly-queue/…` | The same. It is what a [merge queue](merge-queue.md#required-checks-on-a-group) waits for | The queue's bot (believed, A48) |

"GitHub searches the `.github/workflows` directory … for workflow files that are present in the associated commit SHA or Git ref of the event", and "will use the version of the workflow that is present" there (P).

- **Order** (twin): pushes, by the ref's name and a queue's own after, then pull requests by number, then merge groups; the workflows of each in the order of their paths. All of an event's runs are requested before the first job is queued, and before [a merge or a deletion](event-log.md#an-event-the-twin-makes) the event also brings on.
- **The title** is the `run-name`, else the pull request's title, or the commit message's first line (P for the two; believed that it is the first line, and for a merge group). `name` stays the workflow's (A32), and the run number one more than its last.
- **One push, several runs**: each ref, and each pull request whose head it moves, has its own. A workflow on `push` and `pull_request` runs twice (P, "multiple workflow runs will be triggered").
- **A repository made from a template** pushes its default branch (P). One made with a first commit has no workflow file.
- **A deleted branch or tag starts nothing** (believed, A47). The page has a sentence that can be read otherwise.
- **A workflow [turned off](#deleting-a-run-turning-a-workflow-off)** starts none (P).
- **A fork's own workflows start none** until its harness turns [the switch](#the-switch) on for it, which stands for "You must enable GitHub Actions in the Actions tab of the forked repository" (P).
- **What a job does with its own token** starts none (P), but for [a dispatch](#dispatches). Its events are GitHub Actions' bot's, which is how they are known. A pull request that it opens, reopens or pushes to is the exception: those runs wait for [an approval](#a-run-that-isnt-started).
- **500 runs** at most come of one event, and the rest are blocked (P, "500 workflow runs / 10 seconds"). Runs of several events in ten seconds aren't counted (twin), as a harness's clock may stand still.

### Which activities

A `pull_request` without `types` is for `opened`, `synchronize` and `reopened` (P); with them, for any of the page's 21, as [the webhook of that name](webhooks.md#events) has them. A merge group has the one.

- **No run while the pull request conflicts** with its base (P), whatever the activity.
- **A new base commit is no activity**, so it starts nothing (P, by the list).
- **Pull requests into a repository run there**, and nothing in the fork they come from (P).
- **From a fork, of a public repository**: they run if the author and whoever did it have had a commit or a pull request merged there, can write, or are members of its organisation; else they wait for [an approval](#a-run-that-isnt-started). That is the default setting (P, "all first-time contributors require approval"; that members and writers aren't among them, believed). The [policy](#later) can't be changed.
- **From a fork, of a private one**: none, as "workflows only run when they are enabled" (P; that they aren't by default, believed).

### Filters

By the pages' words and examples, which are the tests ([`filter.go`](../internal/github/workflowfile/filter.go)).

| Filter | Rule (P, but for what is marked) |
| --- | --- |
| Patterns | `*` any but `/`; `**` any; `?` and `+` repeat the character before; `[]` letters, digits and their ranges; `\` before a character takes it as it is; the whole name, in its case. `**/` at the start or after a `/` may be nothing, by the examples |
| `!` | At a pattern's start, takes out what those before let in, and a later one may let it in again |
| `branches`, `tags` and their `-ignore` | Of a push, the ref's name. With only one of the two kinds given, the other kind of ref starts nothing; with neither, both do. Of a pull request and a merge group, the branch they are into |
| `paths` | One file that matches is enough. `paths-ignore`: one that doesn't. No file changed: no run. With `branches`, both have to be met. Not looked at for a tag |
| Which files changed | A push: between the branch's commits before and after. A new branch: since the parent of the first commit that it brings, along first parents (believed); none if it brings none (believed). A pull request: since its merge base |
| Limits | Over 1,000 commits pushed: it runs. Only the first 3,000 files are looked at, by path (believed). More than three tags at once start nothing, nor more than 5,000 branches. These are read as a git push's (believed for GraphQL's `updateRefs`) |

**A pattern whose meaning no page gives** is refused by name (`pattern-unclear`): a `?` or `+` with nothing before it or after a `*`, other characters in `[]`, a `!` among those to ignore. So is a renamed file whose old name decides (`rename-unclear`).

### Skipping by a commit message

`[skip ci]`, `[ci skip]`, `[no ci]`, `[skip actions]` or `[actions skip]` in the message, or `skip-checks:true` or `skip-checks: true` as its last line, the trailers after two empty lines (P). It is the pushed ref's last commit that counts, though it isn't the push's only one (believed: "that would be triggered by the commit that contains the skip instructions"), and a pull request's head. The texts are taken in this case only (believed, A49). A merge group's is not looked at (P). A required check of a workflow that didn't start [stays expected](domain-checks.md#derived-state) (P).

### Concurrency

Built, for a run (`concurrency` at the top of its file) and for a job (`jobs.<job_id>.concurrency`), in [`actions_concurrency.go`](../internal/eventlog/prdomain/actions_concurrency.go): `Arrive` says who holds a group and who has to go, and the domain and the projection both ask it.

**A group is a line.** It is its repository's, and its name is told apart without its case; whatever names it is in it, runs of any workflow and jobs (P). What comes first **holds** it until it is over. What comes after is `pending` until it is first.

| What comes says | Those that wait already | What holds the group | How sure |
| --- | --- | --- | --- |
| nothing more, or `queue: single` | Cancelled: "any existing pending job or workflow … will be canceled and the new queued job or workflow will take its place" | Goes on | P |
| `cancel-in-progress: true` | The same | Is cancelled, and the new one waits until it is over | P; that it waits, believed |
| `queue: max` | Stay, and it waits behind them. When 100 wait, it is cancelled itself | Goes on | P |

- **What comes decides**, whatever those before it asked for (believed, A65). `cancel-in-progress` may be an expression (P). With `queue: max` it can't be true: GitHub refuses the file (P), and one whose expression comes to true is refused by name (`value-unusable`).
- **When it comes.** A run, as it is requested or [run again](#re-running), before its jobs are looked at: so one all of whose jobs are skipped still cancels others (believed). A job, once what it needs is over, its `if` holds, its run has its own turn and `max-parallel` lets it. One that is skipped never comes.
- **Order** is that of coming (P, "first-in-first-out (FIFO) order according to the time each one started waiting"). GitHub promises none: "ordering is not guaranteed" (P). Of what one event brings on, the twin's is: runs as [an event starts them](#what-a-workflow-file-starts); then what follows of each run that goes on, the one requested first first, and of its jobs by the plan (twin). So of two workflows in one group that one push starts, the first runs and the second waits, or cancels it.

**A run that waits** is `pending` (P, "the queued job or workflow will be pending"). Its jobs that need nothing are there, each a check run that is `pending` (believed, A61): GitHub's page on checks has of that status that "The check run is at the front of the queue but the group-based concurrency limit has been reached", and doesn't say whether a run's own group counts. If it doesn't, such a commit has no check of the run on GitHub, and reads as if it had none. Jobs that will be skipped are made at its turn (twin).

- **Nothing merges past it.** A pending check that is required holds a merge as one in progress does, and [an older run](#re-running) of the workflow doesn't count, passed or not. One that isn't required leaves the merge state `UNSTABLE`, and the rollup is `PENDING`.
- **Its turn** queues its jobs, at the second the group is free. No runner gets one before: a report on a pending job is refused.
- **Cancelled before its turn**, by what came after it or by a person, it is over at once, and none of its jobs runs, though its `if` is `always()` (believed).

**What holds a group and is to end** ends as if somebody [had cancelled it](#cancelling), by an event of `github-actions[bot]`'s ([O](public-ci.md#actions) of runs that ended 33 to 45 seconds after the next was made; that a group did it is inferred, and the actor is the twin's). A run's queued jobs end at once, a running one when its runner says so or 5 minutes later, and one that runs `always()` goes on and keeps the group (believed, A64). Of a job that holds one, only that job ends, whatever its `if` says (believed, A64), and its run is then `cancelled` if nothing in it failed.

**A job in the group that its own run holds** would wait for good. It is made, and cancelled (believed, A62: GitHub's words are remembered as "Canceling since a deadlock for concurrency group … was detected between 'top level workflow' and …"). With `cancel-in-progress` its run is cancelled too, as the page on [reusing workflows](https://docs.github.com/en/actions/reference/workflows-and-actions/reusing-workflow-configurations) says of a called workflow with its caller's group. Two runs that each wait for the other's group wait until [their time is up](#what-the-clock-does).

**The jobs of a matrix** are each in the group they name. All in one, with nothing more said, the first runs, the last waits and those between are cancelled (P, by the rule). `max-parallel` is what runs them one after another.

**`max-parallel`** is how many jobs of a matrix are let at once (P). The others are there from the start, `pending`, and the plan's next is queued as one ends (twin for the order; believed for the status, A63).

**Not built**: a group of either level in a workflow that a job calls, with [the call itself](#why-a-file-isnt-planned). An `environment` is no group: [what it does](domain-deployments.md#a-jobs-environment) is its own.

#### Concurrency over REST

The three reads of [`concurrency-groups`](https://docs.github.com/en/rest/actions/concurrency-groups), in both versions, after their descriptions alone (D; the rest believed, A66).

| Operation | It has |
| --- | --- |
| `GET …/actions/concurrency_groups` | The groups that something is in, the one last acquired first, by `after` |
| `GET …/actions/concurrency_groups/{name}` | What is in it, in order: the holder `in_progress`, though no runner has it yet, and the others `pending`. 404 if nothing is. `ahead_of_run` and `ahead_of_job` cut it after the one named; one that isn't in the group is a 422, and so are both |
| `GET …/actions/runs/{id}/concurrency_groups` | Every group the run and its planned jobs name, by name, with what of the run is in it now and its `position`; by `after` and `before` |

A name goes in the path escaped, `CI-refs%2Fheads%2Fmain`. The first two are refused by name while [a run is missing](#a-run-that-isnt-started) from the repository, as the lists of runs are: it may be in any group.

### What the twin knows of a run

For [the expressions](#planning-a-run-from-a-file) of a file that starts by itself ([`actions_context.go`](../internal/eventlog/prdomain/actions_context.go)). What is left out isn't null but unknown, and a file whose outcome depends on it isn't started, by name.

- **`github`**: `actor`, `actor_id`, `event`, `event_name`, `ref`, `ref_name`, `ref_type`, `repository`, `repository_id`, `repository_owner`, `repository_owner_id`, `repositoryUrl`, `run_id`, `run_number`, `server_url`, `workflow`, `workflow_ref`; `head_ref` and `base_ref`, empty but for a pull request; `sha` and `workflow_sha`, but for an open pull request's, whose test merge the domain doesn't keep; `ref_protected` of a pushed branch. **Not `run_attempt` and `triggering_actor`**: a re-run has the first attempt's plan, where they would be another's.
- **`github.event`** has the webhook's members (D). Of a push: `ref`, `before`, `after`, `created`, `deleted`, `forced`, `head_commit`, `pusher`, and `commits` for a branch that was there, up to 250. Of a pull request: `action`, `number`, `pull_request` with its title, body, state, `draft`, `merged`, `user`, labels, assignees, milestone, `head` and `base`, and the `label`, `assignee`, `milestone` or reviewer of the activity. Of a merge group: `merge_group`. Of each: `repository`, `organization`, `sender`. The page says that the payload "is empty for merged pull requests and pull requests that come from forked repositories", against its own example of a job for merged ones: the example is followed. A member that the event doesn't have is null, so `github.event.pull_request.number || github.ref` works for a push.
- **`inputs`** is empty, unless the run was [dispatched](#inputs), and **`vars`** has the [configuration variables](actions-config.md#the-vars-context) as they are then.

### A run that isn't started

**The push goes through, and nothing breaks.** The run that GitHub makes, or may make, is listed in `GET /_twin/actions`, with the event, the file, who refuses it and why. Then:

- **A list that would have it is refused by name**: the repository's or the workflow's runs, over REST and GraphQL, unless a filter leaves it out (`branch`, `event`, `head_sha`, `actor`, `created`, `check_suite_id`). A filter by `status` doesn't, as its state isn't known. So are the list of workflows, and the workflow by its file, where no other run nor the default branch has named it.
- **Whoever reads the commit's checks is told**, beside the answer, which is as without the run: [a header over REST, `extensions` over GraphQL](checks.md#a-check-that-is-missing). A labeler that can't start doesn't make a pull request unreadable.
- **Nothing merges past it.** The checks its jobs would have, as far as the file tells their names, are expected: a required one of such a name waits, though a status or another run's job of the name passed. If the run would be the newest of its workflow on the commit, the older ones [count no more](#re-running). That is for a push, a pull request, `pull_request_target`, a review and a merge group, whose checks are the ones GitHub reads (P). A name that hangs on what isn't known, the jobs of a called workflow and those of a file that can't be read whole aren't told, so a required check of such a name waits only until something else reports it.
- **Tell the run** (`workflow_run_requested`, with the same path, event, commit and branch), and it is in its place, and no longer missing.
- **Or dismiss it**, if it doesn't matter to the test: `POST /_twin/actions/dismiss` with `{"repo": "acme/api"}` for all of a repository's, and `seq` (the event's), `path` or `reason` (a name of the table below) for some. A `reason` is of the runs that nothing else keeps from being started. It is an event, `workflow_runs_dismissed`, by the harness. Nothing says any more that they are missing, and no merge waits for them. Turning [the switch](#the-switch) off dismisses those of the repositories that it turns off.
- **Or dismiss them for good** (twin), those there and each to come, where every push would have one: add `"standing": true` to a `path`, a `reason` or both. The same with `"standing": false` ends it, and dismisses nothing. `GET /_twin/actions` lists them, `standing_dismissals`, with how many runs each has dismissed. From then on the lists lack those runs without a word, and a check of theirs that is required is expected all the same, as nothing reports it. A [dispatch](#what-a-dispatch-is-refused) is still refused by name.

```sh
curl localhost:8080/_twin/actions/dismiss -d '{"repo": "acme/api", "path": ".github/workflows/deploy.yml", "standing": true}'
curl localhost:8080/_twin/actions/dismiss -d '{"repo": "acme/api", "reason": "unplanned-group", "standing": true}'
```

| Reason | Whose | When |
| --- | --- | --- |
| [The reader's](#why-a-file-isnt-read) and [the planner's](#why-a-file-isnt-planned) | as there | The file can't be read whole or planned, and its `on:` is for the trigger, or can't be read. One that **GitHub refuses** is listed for every push that has it: gh shows a failed run without a job for such a file (gh's source, from memory), and for which events, under what name and with which conclusion isn't known (A30) |
| `approval-needed` | twin | GitHub makes the run and it waits to be approved: a first contribution from a fork, or a pull request by a job's token. `action_required` and an approval aren't modelled |
| `event-unbuilt` | twin | [An event](#other-events) that no run can be made for yet |
| `schedule-unclear` | twin | A [schedule](#schedules) in a time zone that the twin doesn't know |
| `schedules-too-many` | twin | What a schedule named while [the clock jumped](#schedules). No list is refused |
| `event-unclear` | twin | What the event is for GitHub isn't documented, by its open question in [webhooks](webhooks.md#open-questions) |
| `pattern-unclear`, `rename-unclear` | twin | [Above](#filters) |
| `run-refused` | twin | What [the request](#refusals) refuses: two jobs of one name |
| `runs-too-many` | GitHub | Over 500 of one event. No list is refused, as GitHub has none either |

### The switch

It is on by default, for every repository but a fork. The harness turns it off, or on, for the twin or for one repository, whose own word holds whichever came last:

```sh
curl localhost:8080/_twin/actions -d '{"start_runs": false}'
curl localhost:8080/_twin/actions -d '{"repo": "acme/api", "start_runs": true}'
```

- **It is an event**, `workflow_runs_set` (`start`, and `repo` or none), by the harness alone, so a seed and a saved log have it. It is about what comes after it, and turned off it [dismisses](#a-run-that-isnt-started) the runs that are missing.
- **`no_workflow_runs` in `repo_created` and `repo_generated`** is the same word at a repository's making. It takes no event of its own, so [a log of v0.0.8](releases/v0.0.9.md#saved-logs-and-seeds) is repaired by it without moving an ID.
- **Runs can be told either way.** While it is on, one that the twin has started, of the same workflow, event, commit and branch, is refused with its ID: a harness that told all runs itself would have each twice.
- **In a story**, `Repo(…).StartsRuns(false)`, and `Workflow(path, "").Started(sha, event)` is a run that the twin started, to play the runner of.

### Dispatches

Built, over REST in both versions ([`events_actions_dispatch.go`](../internal/eventlog/prdomain/events_actions_dispatch.go)). The request appends one event, and the run is [the next](event-log.md#an-event-the-twin-makes), by whoever asked, in the same second.

|  | `POST …/actions/workflows/{id or file}/dispatches` | `POST …/dispatches` |
| --- | --- | --- |
| Which workflows | The one named | Each file of the default branch on `repository_dispatch` whose `types` has the `event_type`, or that has none (P) |
| Its commit and branch | The branch or tag asked, by its short or full name, and its last commit (P) | The default branch's last (P) |
| Whose file | That commit's: it has to have the trigger (P, "Last commit on the `GITHUB_REF` branch or tag") | The same commit's |
| Who may | Who can write (P), an App or a job's token with `actions: write` (P) | Who can write, an App or a job's token with `contents: write` (P) |
| The answer | 204. 200 with the run's ID and addresses if `return_run_details` is true, and always under `2026-03-10` (D) | 204, whether anything listens or not (D; the second, believed) |
| The title, without a `run-name` | The workflow's name, or its path (remembered, A72) | The `event_type` (remembered, A72) |

- **"`workflow_dispatch` and `repository_dispatch` events always create workflow runs"** (P), so [a job's own token](#job-tokens) starts them. Such a run's actor is `github-actions[bot]` (believed).
- **Which workflow can be dispatched.** One whose file is on the default branch (P: "This event will only trigger a workflow run if the workflow file exists on the default branch"), or that has run (P: "Once a workflow has run at least once, you can dispatch it against any branch or tag via the GitHub API"). Another is a 404. Whether the default branch's file needs the trigger too isn't said: it doesn't (believed, A73).
- **A commit's `[skip ci]`** and the event's `branches` have no say (P, they are of other events).
- **In a [concurrency group](#concurrency)** it is as any other run: it waits, `pending`, and the answer names it all the same, or cancels what is there. Which group that is hangs on what a dispatch has: its `github.ref` is the branch's, as a push's is and a pull request's `refs/pull/N/merge` isn't, and its `github.head_ref` is empty (P). So `${{ github.workflow }}-${{ github.ref }}` is shared with the branch's pushes and not with its pull request, and `${{ github.head_ref || github.ref_name }}` with both: there a dispatch with `cancel-in-progress` ends the pull request's own run, whose checks are the ones that count.
- **Nobody runs it** but a runner: it stays queued until one reports.
- **[The switch](#the-switch) off**, the event is recorded and its webhook sent, and no run is made: the harness tells it. A request that has to name the run is refused by name. A fork's workflows can't be dispatched until the switch is on for it (A33).

#### Inputs

What the file declares under `workflow_dispatch`, at most 25 (P). The rule is one function, [`workflowplan.Dispatch`](../internal/github/workflowplan/inputs.go).

|  | `inputs` | `github.event.inputs` |
| --- | --- | --- |
| A `boolean` | true or false (P) | The text (P) |
| `string`, `choice`, `number`, `environment` | The text: a `number` too (P) | The text (P) |
| One that wasn't sent, with a `default` | The default (P) | The same (believed) |
| With neither | false, or the empty text (believed, A71: P says so of a called workflow's) | Not there (believed, A71) |
| None at all | Empty | null (believed) |

- **Over REST** a JSON boolean, or a number written as the twin would write it, is taken as its text (believed; the description allows any value). A list, a map, a null or `1.10` is refused by name (A71).
- **`environment`** is any text: the twin has no environments to look it up in.

#### What a dispatch is refused

Before anything is recorded. **The words are remembered, and none is captured** (A70), but for the 403s and 404s that other writes have.

| Case | Answer |
| --- | --- |
| Who can't see the repository, or a workflow there isn't | 404 |
| A reader, or a token without `repo` | 403 "Must have admin rights to Repository."; for an event of their own 404, as the description lists no 403 (believed, A75) |
| An App or a job's token without the permission | 403 "Resource not accessible by integration" |
| No `ref`, or no `event_type` | 422 `Invalid request.` and `"ref" wasn't supplied.` |
| No branch or tag of the name, a commit's SHA too | 422 `No ref found for: x` |
| No file at that commit, or one without the trigger | 422 `Workflow does not have 'workflow_dispatch' trigger` |
| A workflow that is [turned off](#deleting-a-run-turning-a-workflow-off) | 422 `Cannot trigger a 'workflow_dispatch' on a disabled workflow` |
| A file that [GitHub refuses](#why-a-file-isnt-read) | 422 `failed to parse workflow: `, and then the twin's own words |
| An input that is `required` and isn't sent, or is empty, and has no default if it isn't sent | 422 `Required input 'x' not provided` |
| Inputs the file doesn't have | 422 `Unexpected inputs provided: ["x", "y"]`, by name (twin) |
| No option of a `choice` | 422 `Provided value 'x' for input 'y' not in the list of allowed values` |
| Not `true` or `false`; no number | 422, in words of the twin's (believed that it is refused). `True`, an empty one and `.5` are refused by name (A71) |
| Over 25 inputs, or 65,535 characters of them (P for the limits) | 422 `No more than 25 properties are allowed; 26 were supplied.`; `inputs are too large.` |
| An `event_type` that is empty or over 100 characters, a `client_payload` with over 10 members or 65,535 characters (P) | 422, in the words of GitHub's schema check; `client_payload is too large.` in the twin's |
| A workflow whose file is [gone from the default branch](#which-workflows-there-are) (A31), and a run that [the twin can't make](#why-a-file-isnt-planned) | By name, 501 |

An event of somebody's own refuses nothing for what a workflow is: one that the twin can't start is [listed as missing](#a-run-that-isnt-started).

#### Webhooks of a dispatch

`workflow_dispatch` and `repository_dispatch`, to Apps alone, with Contents: read (P). They come before the run's own (twin).

- **`workflow_dispatch`** has no action. `ref` is the full name and `workflow` the file's path, and `inputs` is as `github.event.inputs` (believed for the three, A72).
- **`repository_dispatch`** has the `event_type` as its `action` and the `client_payload` as it was sent (P), null for none, and the default branch's name as `branch` (believed).

### Other events

Every event of the page's that the twin has starts its runs ([`actions_triggers_other.go`](../internal/eventlog/prdomain/actions_triggers_other.go)), by what an event did: the same as its [webhook](webhooks.md#events), and by the same open questions. What a job does with [its own token](#job-tokens) starts none.

| Event | The run's commit and branch (P, but where marked) | The file is read from | Its title, without a `run-name` (believed, A76) |
| --- | --- | --- | --- |
| `issues`, `issue_comment` | The default branch's last | The same commit | The issue's or pull request's |
| `label`, `milestone`, `status`, `check_run`, `check_suite`, `branch_protection_rule`, `watch`, `fork`, `public`, `delete`, `schedule`, `workflow_run` | The default branch's last | The same commit | The workflow's name |
| `create` | The branch's or tag's that was made | The same commit | The workflow's name |
| `release` | "Last commit in the tagged release"; its tag, and `github.ref` is `refs/tags/<tag_name>` | The same commit (believed, by [the rule for every event](#what-a-workflow-file-starts)) | The release's tag (believed, A79) |
| `pull_request_target` | The head's; its branch (O). `github.sha` is the default branch's last | The default branch | The pull request's |
| `pull_request_review`, `pull_request_review_comment` | The head's; its branch (O) | The test merge | The pull request's |

- **`watch` is a star** (P, "when the workflow's repository is starred"), and `fork` is in the repository that was forked. `public` is a private repository made public.
- **`issues` has a run more when the issue's status moves**: opened, closed, reopened, and an assignment that changes it are `status_changed` too (P, "They also run an extra time"), so a workflow on `issues` without `types` runs twice for each. What a status is, and which change moves it, are [the twin's](domain-issues.md) (captured, but for the last).
- **`issue_comment` is for issues and pull requests** (P): `github.event.issue.pull_request` is null for a plain issue. A pull request's labels, assignees and the rest are `pull_request`'s, and not `issues`'.
- **`pull_request_target`** runs whoever contributes (P, "will always run, regardless of approval settings") and with a conflict (P), with a token that [can write](#job-tokens). `branches` and `paths` are asked of the pull request (P). Into a private repository from a fork it runs none, as [`pull_request`](#which-activities).
- **A review** of a fork's pull request waits for [an approval](#a-run-that-isnt-started) as `pull_request` does (P). Each comment of a review is a `created` of its own (believed). With a conflict there is no test merge, and what runs isn't known: `event-unclear`.
- **`check_run` and `check_suite`** are another App's, on a commit that no workflow run is of (P: they don't start "if the check suite's head SHA is associated with GitHub Actions"; that this means a run on the commit is believed). A repository with CI on `push` has such a run on every commit, so there they start nothing.
- **`create` and `delete`** are one for each branch and tag, with `push`'s [limits](#filters) (P for tags). A renamed branch is `event-unclear` (W110), and a new repository's first branches and a merge queue's aren't seen.
- <a id="releases"></a>**`release`** is for [a release](domain-releases.md) that is published, and never for a draft: "Workflows are not triggered for the `created`, `edited`, or `deleted` activity types for draft releases" (P) ([`actions_triggers_release.go`](../internal/eventlog/prdomain/actions_triggers_release.go)). One made published is `created`, `published`, and `released` or, as a pre-release, `prereleased` (P, by the webhook's words for each: `created` is "a release or pre-release … published without previously being saved as a draft"). A draft that is published is `published` and `released`, and as a pre-release `published` alone: "The `prereleased` type will not trigger for pre-releases published from draft releases" (P). An edit is `edited`, and `released` too for "a pre-release [that] was changed to a release" (P); whether a release changed into a pre-release is `prereleased` isn't said, so that run is `event-unclear` (A78). A deletion is `deleted`, for the tag, which stays. Each activity is a run of its own (believed). **A release that a job makes with its own token starts none** (P, [as all it does](#job-tokens)), which is what keeps a workflow that releases from running the one that announces. `github.event.release` has its `id`, `tag_name`, `draft` and `prerelease`, and the rest isn't known. The activities are those of [the release's webhook](domain-releases.md#webhooks), which is told of a draft too, and sends `edited` alone for a release that becomes a pre-release.
- **`workflow_run`** is `requested` (not of [a re-run](#re-running), P), `in_progress` as a runner takes the first job, and `completed`, whatever the conclusion (P). `workflows` are names, and `branches` the other run's (P). Its actor is who asked for the other run's attempt (believed). **Three in a row** at most (P, "You can't use `workflow_run` to chain together more than three levels of workflows"): `by_run` in `workflow_run_requested` says which run began it, and one told without it counts as the first.
- **What `github.event` has** is in [`actions_payloads.go`](../internal/eventlog/prdomain/actions_payloads.go), part of the webhook's payload. A member that isn't there is unknown, and [a file that hangs on it](#what-the-twin-knows-of-a-run) isn't started, by name: `author_association`, `changes` but for a status', and the IDs of issues, say. That every member of [the schemas](webhooks.md#payloads) is one or the other is a test's (`TestPayloadsAreWhole`).

**Listed by name** as `event-unbuilt`: `registry_package`, whose commit isn't known. **Not seen, so neither started nor listed**, as the twin doesn't have the event itself: `deployment`, `deployment_status`, `discussion`, `discussion_comment`, `gollum`, `image_version` and `page_build`; an issue's `field_added` and `field_removed`; what an assignee loses with [their access](webhooks.md#open-questions) (W205); a pull request whose head branch is deleted, which GitHub closes (W24).

#### Schedules

The clock brings a schedule on, by an event, `workflow_schedule_due`, that the run follows ([`actions_schedules.go`](../internal/eventlog/prdomain/actions_schedules.go), [`cron.go`](../internal/github/workflowfile/cron.go)). `next_due` in `GET /_twin/status` is when the next one is, and [a rule](#rules-that-run-jobs) runs its jobs.

- **On the minute** (twin). GitHub "can be delayed", and "some queued jobs may be dropped" (P).
- **Cron** is POSIX's, in UTC or the `timezone` given (P). Where a day of the month and one of the week are both given, either will do (POSIX). In an hour that the clocks skip it "advance[s] to the next valid time" (P); in one that comes twice it is the first (believed). Two times nearer than 5 minutes are one (P, "The shortest interval … is once every 5 minutes"; which is dropped, believed). A zone that the twin doesn't know is `schedule-unclear`, and its runs are missing.
- **A schedule begins** as the default branch gets it, and is by whoever brought it there (P, of who changes the default branch, or the `cron` of one that was off). It ends with its line, its file, the workflow [turned off](#deleting-a-run-turning-a-workflow-off), the repository archived or deleted, or [the switch](#the-switch), and starts anew after that. Its actor needs no access any more (P, "removing a user from an organization will not prevent scheduled workflows").
- **500 at most come of one move of the clock** (twin), of all repositories together: the latest. The rest are left out by an event, `workflow_schedules_left_out`, with each schedule and from when to when, before any of the others; `GET /_twin/actions` lists it as `schedules-too-many`. No list of runs is refused for it. To have every run, move the clock in shorter steps.
- **Not built**: "In a public repository, scheduled workflows are automatically disabled when no repository activity has occurred in 60 days" (P). What activity is isn't said, so here they go on (A18).

## Refusals

By name, before anything is recorded, as elsewhere.

| Case | Until |
| --- | --- |
| Statuses `waiting`, `requested`; conclusions `startup_failure`, `action_required`, `neutral`, `stale` of a job | environments, fork approvals |
| A report on a job that is `pending`, or that says one is | (twin): only its turn queues it |
| A run without a job | A capture |
| Two jobs of one name in a run: both are listed (O), but what the rollup and a required check make of them isn't known (A10) | A capture |
| An event that has a matrix of several jobs skipped, when the plan gives no [`matrix_name`](#causes) | (twin) |
| A run told of as started by what a job did with its own token | [GitHub makes none](#job-tokens), but for the dispatches |
| A job's token approving, merging what changes a workflow, making a check run on another commit, or changing a job's | A capture (A53 to A55) |
| A run told that [the twin has started](#the-switch) | (twin) |
| [A dispatch](#what-a-dispatch-is-refused) of a workflow whose file is gone, of a fork's, with a value nobody knows the fate of, or of a run that can't be made | A31, A33, A71; their cards |
| Reusable workflows, a group of runners, a matrix from another job's output | later |
| A pull request's run with a job whose `environment` has a policy of refs | [not built](domain-deployments.md#with-a-protection): the run isn't started |
| [Outputs nobody told](#outputs-of-a-job) that an `if` reads, or an `if` that fails on what a report says | (twin); A44 |
| Outputs over 1 MB of a job, or 50 MB of a run | A capture (A46) |
| A second report of a finished job; a report for an attempt that isn't the latest | (twin) |
| Re-running a job of an earlier attempt; rerequesting a job's check run (A4) | A capture |
| Deleting a run that isn't over, nor more than two weeks old | A capture (A11) |
| Logs that no runner told; deleting those of a run that goes on; an archive with two jobs of [one file name](#logs) | (twin); a capture (A38, A37) |
| A run of a workflow that is [turned off](#deleting-a-run-turning-a-workflow-off) | (twin): GitHub makes none |
| `workflows` and `required_deployments` in a [ruleset](rulesets.md#rules) | later |

**What a file can't start is said, and refuses no event**: [a run that isn't started](#a-run-that-isnt-started).

## Where other things meet it

- **A runner** that is [a rule](#rules-that-run-jobs) needs nothing. One that is a program needs five things of the twin: to hear of a queued job (webhooks, or the jobs API), to report (`/_twin/events`), a token to act with, somewhere to put logs and artifacts (the [blob store](packages.md#the-blob-store)), and, if it runs the steps, [the job's contexts](#handing-a-job-to-a-runner). All are built, and a [program in a test](../internal/server/actions_starts_workflow_test.go) (`TestRunnerRunsAPushedWorkflow`) uses nothing else but the token. [Another](../internal/server/job_token_workflow_test.go) works with [the token](#job-tokens).
- **A Buildkite twin** reaches GitHub as any CI does: it hears `push` and `pull_request`, and reports statuses or an App's checks. It never uses anything on this page. [What the two share](ci-plan.md#the-overlap) is in the engine, and the plan of jobs isn't among it.
- **The merge queue** lands on the checks of a workflow on `merge_group`, which [runs for each group](#what-a-workflow-file-starts).

## Later

- **Environments and deployments**: [a domain of its own](domain-deployments.md), with deployments and environments built. A job's `environment:` [makes its deployment](domain-deployments.md#a-jobs-environment), and [waits for its reviewers and its timer](domain-deployments.md#with-a-protection).
- **Approving a run** (`action_required`), of a fork's pull request or of what a job's token did, with the setting that asks for it.
- **Settings**, but for [a token's defaults](#job-tokens) and what [Actions configuration](actions-config.md) has built: whether Actions is on, for how long [artifacts](#artifacts) and logs are kept, secrets, runners, caches, OIDC. Each is stored and read back; only the first two would change a rule above.

## Open questions

**O** and **P** are the [labels above](#github-actions-domain); O's files are in [what public repositories show](public-ci.md#actions). Until a question is settled, the last column holds. **Where an answer contradicts a rule above, the answer holds**, until the card that builds the rule corrects it: A3, next.

|  | Question | Answer so far | What settles it, and until then |
| --- | --- | --- | --- |
| A1 | Does a re-run keep its check suite's ID? (C12) | **O: it does**, and its run's ID. The suite then reads the latest attempt | Capture confirms: sitting C |
| A2 | A run's conclusion from its jobs; and is its suite's the same? (C1) | **O: the order as listed**: `cancelled` when it was asked to stop, though a job failed afterwards; else `failure`, with 21 jobs cancelled beside 2 failed; `skipped`; `success`. A suite read as its run in all five compared, so C1's order for other Apps' suites isn't Actions'. P: a job's `continue-on-error` keeps the run from failing. **Open**: a lone `timed_out`, a lone `cancelled` | Capture; until then as listed |
| A3 | After re-running failed jobs, are the others in the new attempt, with which IDs and `run_attempt`? | **O: yes, as copies**: a new ID, the new `run_attempt` and `created_at`, and the old `started_at`, `completed_at` and runner. So "as they were" was wrong | Capture confirms, and says what the rollup shows |
| A4 | Does rerequesting an Actions suite or job, over either API, re-run it? Who may? | O: a finished suite says `rerequestable: true` and `runs_rerequestable: false`. P: a check run that isn't rerequestable is a 403 or a 422. **Open**: whether a suite's runs all jobs or the failed ones | Capture. A suite's runs all of them, for who can write; a job's is refused by name |
| A5 | Which `workflow_run` actions does a re-run send? | P: not `requested`, said of the workflow trigger of that name, whose activity types are the webhook's actions. The other two aren't named | Capture. `in_progress` and `completed`, once an attempt |
| A6 | What a skipped job sends, and when a job that waits for its needs first exists | **O: when its needs are done**, a skipped one too. What is sent can't be read by others. D: `queued` is for a job that "was created", which a skipped one is too; `in_progress` for one "processing on a runner", which it isn't; `completed` whatever the outcome. **Open**: whether a skipped one sends `queued`; which waiting jobs are `cancelled` and which `skipped` when a run is stopped; whether one with `failure()` goes on past a failure | Capture: cancel a run with a job of each `if:`, and one that calls a workflow, waiting, and with one on `failure()` running and one waiting past a failure. `completed` alone; [as above](#cancelling) |
| A7 | `sender` of both webhooks, for each action | Open: a delivery isn't public, and the page says "a GitHub user" | Capture. Who triggered the attempt |
| A8 | `started_at` of a queued job, and of a skipped one | **O: a skipped one's is its `created_at`**, and `completed_at` that second or the one before. **Open**: a queued one's | [Two requests](public-ci.md#what-is-left). Its `created_at` |
| A9 | Whose file does `pull_request_target` use? GitHub has changed this | **P: the default branch's**, whichever branch the pull request targets; `GITHUB_SHA` is its last commit | Settled |
| A10 | Two jobs of one name in a run: what do the rollup and a required check see? | O: it happens, and the jobs list has both, each a check run. The rest is open | Capture. Refused by name |
| A11 | Which runs can be deleted, and do their check runs go too? | **P: one that is completed, or over two weeks old**, by who can write. The check runs aren't mentioned, nor what the API answers for another run | Capture. They go, and another run is refused by name |
| A12 | Is the status in `requested`'s payload `queued` or `requested`? The schema allows both | Open: a delivery isn't public | Capture. `queued` |
| A13 | Does `path` end in `@main`? The description's example does | **O: it doesn't**, in 718 runs | Settled, but for a reusable or required workflow |
| A14 | What ends a job that no runner takes, or that runs too long, and with which conclusion? Does the [14-day rule](domain-checks.md#derived-state) for check runs hold for jobs? | P: [the limits](#what-the-clock-does), but the pages disagree on whether such a job is cancelled or fails. O: no run of two large repositories is `timed_out`; runs two months old still read `queued`, so not everything is ended | A capture, of a short `timeout-minutes`. `cancelled`, and no job goes stale |
| A15 | A runner's ID, name and group when GitHub hosts it | **O**: any ID, the name `GitHub Actions <ID>`, the group 0, `GitHub Actions` | Settled |
| A16 | The words of the 409s and 403s for cancelling, re-running and dispatching | Open: they are writes | Capture. The code, with words labelled believed |
| A17 | Prefixes of the node IDs of a job and a workflow file (C11 has the run's) | **O: a job's is its check run's, `CR_`**, and a run's `WFR_`, whose array starts with 2 where the others have 0. A file's is GraphQL's alone, which refuses anonymous callers | Capture, for the file's |
| A18 | When a schedule fires late, and as whom it runs | P: it can be delayed or dropped under load, by how much isn't said. UTC, or the `timezone` given; at most every 5 minutes; off after 60 days without activity in a public repository. Its actor can be who last changed the `cron` of a deactivated one, or changed the default branch, and leaving the organisation doesn't stop it | Capture, of when it is off and what turns it on. [On the minute](#schedules), and it goes on |
| A19 | A dispatch's inputs: which are refused, and how | P: at most 25, of 65,535 characters; types `boolean`, `choice`, `number`, `environment`, `string`; `required` and `default`. What the API refuses, and its words, aren't said | [A70 and A71](#inputs) have what is left |
| A20 | `updated_at` of a run: does each job's report move it? | **O: it does**: a finished run's is its last job's end, one in progress moves as jobs start | Settled |
| A21 | What does a skipped or cancelled matrix of several jobs look like? | **O: one job**, named with its raw `${{ matrix.x }}` text. P: a job's `if` is asked before its matrix is applied. **Open**: its labels, when they name the matrix too | Capture. [As built](#derived-state), and as the file has them |
| A22 | A run's status while some of its jobs are queued, some in progress and some over | O: one with 26 jobs running and none queued read `queued` 66 seconds later, too soon for them to have ended, so a queued job very probably counts first. Not seen side by side | [Two requests](public-ci.md#what-is-left). As in the [table](#derived-state), believed |
| A23 | In what order do `workflow_run`, `workflow_job`, `check_run` and `check_suite` come for one change, and how far apart? | Open: a delivery isn't public. P: GitHub [promises no order](webhooks.md#time-and-failure) | Capture. [As above](#webhooks), in one second |
| A24 | What does a repository's or an organisation's own webhook say of a private fork that a run comes from, or that a run's branch has a pull request into? | Open | Capture, with a private fork. The run is withheld, the pull request left out |
| A25 | Is a run's status in `in_progress`'s payload `in_progress` when other jobs are still queued? | D: the schema allows `queued` there | Capture. What REST reads then, by A22 |
| A26 | What is after the 1,000th run of a list with a filter? | P: "up to 1,000 results for each search". O: the count and the last page's link go on to 2,500, which the page doesn't say | [One request](public-ci.md#what-is-left). Empty pages |
| A30 | What does GitHub make of a file it refuses: which run, with which name, status and conclusion, and what is the workflow called? | P: it "fails to run". O: nothing. None of the 721 runs seen is named by its path. The one that failed without a job is called `Release`, went on for three hours and names the workflows it calls, so its file was read | Capture: push one with a syntax error, one with an unknown key and one that is over 500 KB, then list runs and workflows. The path is its name, and the run is [listed as missing](#a-run-that-isnt-started) |
| A31 | Is a workflow whose file is deleted or renamed still listed, as `deleted` and with a `deleted_at`? Does a file that comes back have its old ID? What does one that was turned off read, gone and back? | D: the state and the field are there | Capture, in the same repository. Yes to both; `deleted`, then off again |
| A32 | Is a run's `name` over REST its `run-name`, and what is it without one? | O: two runs of one workflow have names of their own, and `display_title` was reduced to its length | Capture. The workflow's name |
| A33 | What state are a fork's workflows in before somebody turns them on? Are they listed? | D: `disabled_fork` is a state. P: a fork's scheduled workflows are disabled by default | Capture. Refused by name |
| A34 | Which YAML does GitHub read: is `1.10` in a text `1.1`, and what of an unknown key, a key twice, `<<`? | P: links to the specification of 1.2 | Capture, with A30. By 1.2's core schema, and the rest refused by name |
| A35 | Is a job that a re-run copies announced, by `workflow_job` or `check_run`? | Open: a delivery isn't public | Capture. Both are withheld |
| A36 | Of several runs of a workflow on a commit, is one that is run again the latest? Do its runs for a push and for a pull request count apart for a required check? Does the rollup leave the older out? | P: only the latest suite of each workflow counts, and an older run's check is still in REST's list. Nothing on these, nor on what `isRequired` says of an older run's | Capture. No to all three; false |
| A37 | In the archive: which characters does a name lose, where is a step's cut, what is added to one of two alike, in what order are the jobs, and what is in `system.txt`? | gh's source: `/` and `:`, a job's at 90 UTF-16 units, "collision deduplicating numbers", an ordinal. P: that there is a `system.txt`, with the job's `if:` | Capture. [As above](#logs), and two alike refused by name |
| A38 | What do the logs answer of a job that goes on, one that was skipped or never had a runner, a run whose logs were deleted, and one past its 90 days? What does deleting answer for a run that goes on, and twice? | P: only the 302, and the 204, 403 and 500 of a deletion | Capture, all but the last of the first four. 404, and 410; by name, and 204 |
| A39 | A line's form: the time's digits, the markers, whether the text begins with a byte order mark and how its lines end | D: the service writes a time with seven digits, in a link | Capture, of a job and of a step in the archive. [As above](#logs), with no mark unless one was told |
| A40 | What is a matrix's job called without a name of its own: are values inside others there, those that `include` adds, false and empty ones; where is it cut; and what of a `name` whose expression doesn't read the matrix, or comes to nothing? | O: `test (default, 5, 10, large)`, and the longest seen has 73 characters | Capture. [As above](#a-matrix-from-a-file) |
| A41 | What is `needs.x.result` of a job that failed under `continue-on-error`, and of a matrix whose jobs ended otherwise? | P: the four values it can have | Capture. `success`; `failure`, else `cancelled`, else `success` |
| A42 | How are large and small numbers written, how is `toJSON` laid out, does `'01' == 1`, and how are two texts ordered? | P: "exponential for large numbers"; a text is a number in "any legal JSON number format" | Capture. .NET's `G15`, two spaces, no, by their characters without their case |
| A43 | In `exclude` and `include`, does `'16'` match 16, `X` match `x`, a map one that has more? What of an `exclude` of no variable, and a matrix with nothing in it? | P: "a partial match" of a configuration, by the page's examples a part of its variables | Capture. Refused by name |
| A44 | What is an `if` that has a text beside its `${{ }}`, or only a line's end? What becomes of a run whose expression fails, as an `if` with `fromJSON` of an output that was never set does? | P: the braces can be left out | Capture. Refused by name |
| A45 | Who may read the logs of a public repository's jobs without a credential? | P: nobody, by one page, and anybody, by another | One request without a credential. A 403, "Must have admin rights to Repository." |
| A46 | What becomes of outputs over 1 MB: is the job failed, or are they left out? Are they those of the last of a matrix's jobs to end, or to start? | P: the two limits, "approximated based on UTF-16 encoding", and "the last matrix job that runs and sets the output" | Capture. Refused by name; to end |
| A47 | Does deleting a branch or a tag start `push` workflows? | P: "When you delete a branch, the SHA in the workflow run (and its associated refs) reverts to the default branch of the repository", which reads as if it did. O: of 48 push runs seen, no two are of one workflow and commit, as a merge that deletes its branch would give | Capture. No |
| A48 | Who is the `actor` of a run for a merge group, for the push of its branch and for its landing, and what is such a run's title? | Open. The twin's webhooks have the queue's bot as `sender` of all three | Capture. The bot; the commit's first line |
| A49 | Do the skip texts count in another case, or in a commit of a push that isn't its last? | P: "the commit message in a push" | Capture. Neither |
| A50 | What is compared for a new branch that brings no commit, or whose commits come by a merge? | P: "against the parent of the ancestor of the deepest commit pushed" | Capture. No file; along first parents |
| A51 | Does a renamed file count for `paths` under its old name? Which 3,000 files are the first? | Open | Capture. Refused where it decides; by path |
| A52 | Is a member of the organisation, or who can write, a first-time contributor? | P: "some outside contributors", and "Only users who have never had a commit or pull request merged" | Capture, with an account of each kind. No |
| A53 | Which check suite is a check run in that a job makes with its token, on its run's commit and on another? Can the token change a job's own check run? Does it move the run's conclusion? Does it still meet a required check once its job, or its run, is run again? | P: `checks: write` "permits an action to create a check run", which "can be added to any existing GitHub Actions check suite on the commit" | Capture. Its run's; refused by name for the other two; no; not until its job makes it again |
| A54 | What does an approval by `github-actions[bot]` count for, and what is answered where the setting doesn't allow one? | P: the setting, off by default | Capture, with someone who can change the setting. Refused by name |
| A55 | Can a job's token give a branch a change of a workflow file that somebody else committed: by a merge, an update of a branch, or a push? | Remembered: it can't | Capture, with a push that moves a branch to commits that are there. [Refused by name](#workflow-files), but for a new branch or a tag at such a commit |
| A56 | What exactly has the permissive default: `id-token`, `copilot-requests`? Is `metadata` there with `permissions: {}`? | P: "read and write access for all permissions" | Capture: a run's log lists them, under "GITHUB_TOKEN Permissions". All but `id-token`; it is |
| A57 | How soon after a job's end is its token no good, and what is the answer? | P: "expires when the job finishes" | Capture. At once, a 401 |
| A58 | Which artifacts does a run's list have after a re-run, in what order, and may two have one name: of two jobs, of two attempts, after one was deleted? Does the name's case count? | P: they are immutable, so one name isn't used twice. gh's source takes the first of each name | Capture: a workflow whose matrix uploads one name, run again. All attempts', newest first; no, yes and yes; it does |
| A59 | What does a download answer without a credential, to a token without `repo`, of an expired artifact and of one there isn't? How long is an expired one listed? | D: 410 for an expired one, and the operation asks for `repo`. Remembered: "You must have the actions scope to download artifacts.", "Artifact has expired" | One request without a credential, and one with a token without scopes. 401, 403, 410, 404; for good |
| A60 | Can an artifact be a file that isn't zipped, and what are its size, digest and type then? | P: the format "must be `zip`" | A capture, with the newest `upload-artifact`. Refused by name |
| A61 | What is there of a run that waits for its concurrency group: its jobs, `pending`, or none? What do the rollup and a required check read, is a `workflow_job` sent, and are there jobs of one that was cancelled as it waited? | P: a run is "pending", and so is a check run "at the front of the queue" whose "group-based concurrency limit has been reached". O: no run seen is `pending` | Capture. Those that need nothing, `pending`; `queued` is sent at its turn; cancelled |
| A62 | What becomes of a job, or a called workflow, in the group its own run holds? | P: with `cancel-in-progress`, the caller is cancelled. Remembered: "a deadlock … was detected" | Capture. The job is cancelled, and with `cancel-in-progress` its run |
| A63 | What status have the jobs that `max-parallel` holds back, and which is next? | Open | Capture. `pending`; by the plan |
| A64 | Does a running job on `always()` keep the group of a run that is cancelled by a newer one, and is one that holds a group itself spared? | P: "the job will not get canceled", of a run that is cancelled | Capture. Yes; no |
| A65 | A member with `queue: max` waits, and one without comes: is it cancelled? Does a re-run come into its group as a new run does? | P: "any existing pending job or workflow", of `single` | Capture. Yes to both |
| A66 | The groups' operations: their order, the words of the 422s, which spelling a name has, `run_name`, `total_count` with `ahead_of_run`, and whether a run that holds its group with no job started is `in_progress` | D: "0 means the item holds the concurrency lease (in_progress)" | Capture. [As above](#concurrency-over-rest) |
| A70 | What does a refused dispatch answer, in which words, and which refusal comes first of several? | Remembered: [the table](#what-a-dispatch-is-refused) | Capture. As there; the workflow, then the body, the switch, the ref, the file, the inputs |
| A71 | What does an input become that wasn't sent and has no default, in each context? Which values are refused: `True`, an empty text, `.5`, a JSON number, list or null, a name in another case? | P: the types, and that a called workflow's is false, 0 or empty | Capture, of a workflow that prints both contexts. [As above](#inputs), and the rest by name |
| A72 | What is the title of a dispatched run without a `run-name`, and what do both webhooks have as `inputs`, `ref`, `workflow` and `branch`? | D: texts, and `inputs` and `client_payload` can be null | Capture. [As above](#dispatches) |
| A73 | Does the default branch's file need the trigger too? Can a workflow be dispatched whose file only another branch has, and that has run there? Of a branch and a tag of one name, which is it? | P: the file has to exist there; once it has run, any branch or tag will do. The two pages don't agree on one that only another branch has | Capture. No; yes; the branch |
| A74 | Do a dispatched run's checks meet a required check of branch protection? Are they in the rollup, do they leave a pull request `UNSTABLE`, and do they hide an older run's? | P: they "do not appear in the pull request's checks section", nor satisfy a ruleset's | Capture, with an admin. No; yes; yes; no |
| A75 | What does a reader's `repository_dispatch` answer? | D: 204, 404 and 422 | Capture. 404 |
| A76 | What is the title of a run without a `run-name` for an event that is no push, pull request or dispatch? What is `github.event` of a schedule, but for `schedule`? Who is the actor of a run for `workflow_run`? | P: "event-specific information" | Capture. [As above](#other-events); the rest of a schedule's isn't known |
| A77 | Does `check_run` start a workflow on a commit whose only workflow run was deleted, or is of another event? | P: "if the check suite's head SHA is associated with GitHub Actions" | Capture. By whether the commit has a run |
| A78 | Is a release that is edited into a pre-release `prereleased`? Are the activities of one event one run each, or one run? | P: `prereleased` is "a release was created and identified as a pre-release", and `released` has "a pre-release was changed to a release" | Capture: a workflow on every type of `release`, a release made, edited both ways, published from a draft and deleted. `event-unclear`; one each |
| A79 | What is the title of a run for `release` without a `run-name`? | Remembered: the release's name | Capture, with A78. Its tag |

**A repository in the test org, with alpha's `workflow` scope, settles most of what is open.** No admin is needed but for webhooks, which take someone who can make one: A5 to A7, A12 and A23 to A25.

## Sources

- **spec, schema**: `specs/github/`, both REST versions with their webhook schemas, and the GraphQL schema.
- **P**, read 2026-12-26 for what is built, beside [the pages](public-ci.md#sources) the questions were answered from, under `docs.github.com/en/actions/reference/workflows-and-actions`: `workflow-syntax` (`jobs.<job_id>`, `needs`, `if`, `continue-on-error`, `fail-fast`), `expressions` (the status check functions), `contexts` (`run_number`), `workflow-cancellation`; and "About status checks" and "Troubleshooting required status checks" (a skipped job passes a required check). Under `docs.github.com/en/rest`: `actions/workflow-runs`, `actions/workflow-jobs` and `actions/workflows` (each "Get a …" and "List …", its token and its permission, and the limit on filtered runs), `search-github/…/understanding-the-search-syntax` (dates), and `authentication/permissions-required-for-github-apps`.
- **P**, read 2026-12-27 for the [webhooks](#webhooks): "Webhook events and payloads" (`workflow_job`, `workflow_run`: the permission, who can subscribe, and the words for `completed`; those for the other actions are the description's), and "Events that trigger workflows" (`workflow_run`).
- **P**, read 2026-12-27 for [cancelling](#cancelling), [the clock](#what-the-clock-does) and [deleting](#deleting-a-run-turning-a-workflow-off): `workflow-cancellation`, `workflow-syntax` (`timeout-minutes`, `strategy.matrix`, `strategy.fail-fast`), `expressions` (the status check functions) and `reference/limits`; "Self-hosted runners reference" (routing); "Canceling a workflow run", "Deleting a workflow run" and "Disabling and enabling a workflow"; "Using the REST API to interact with checks" (stale); `rest/actions/workflow-runs` ("Cancel …", "Force cancel …", "Delete …") and `rest/actions/workflows` ("Disable …", "Enable …").
- **P**, read 2026-12-27 for [workflow files](#reading-a-workflow-file), under `docs.github.com/en/actions`: `reference/workflows-and-actions/workflow-syntax` (all of it), `…/events-that-trigger-workflows` (all of it), `…/reusing-workflow-configurations` (what a calling job may have; anchors and aliases), `…/expressions` (literals; how a number is written), `…/contexts` (where each may be used); `reference/limits` (a file's size, a matrix's); `concepts/workflows-and-actions/workflows` (what a workflow must contain, and whose file runs); `how-tos/troubleshoot-workflows`, `how-tos/manage-workflow-runs/disable-and-enable-workflows`. Also `docs.github.com/en/rest/actions/workflows`.
- **P**, read 2026-12-27 for [planning a run](#planning-a-run-from-a-file), under `docs.github.com/en/actions`: `reference/workflows-and-actions/expressions` and `…/contexts` (all of both), `…/workflow-syntax` (`run-name`, `jobs.<job_id>.if`, `name`, `runs-on`, `strategy`, `continue-on-error`), `…/events-that-trigger-workflows` and `…/variables` (their expressions), `reference/limits`; `how-tos/write-workflows/choose-what-workflows-do/run-job-variations` and `…/use-jobs`, `…/choose-when-workflows-run/control-jobs-with-conditions` and `…/trigger-a-workflow`; `how-tos/monitor-workflows/view-job-condition-logs`, which shows `success() && (…)`; `how-tos/troubleshoot-workflows`.
- **P**, read 2026-12-27 for [logs](#logs): `rest/actions/workflow-jobs` and `rest/actions/workflow-runs` (each "Download …", "Delete workflow run logs"), `rest/actions/artifacts` (the 410); under `docs.github.com/en/actions`: `how-tos/monitor-workflows/use-workflow-run-logs`, `…/enable-debug-logging` and `…/view-job-condition-logs`, `reference/workflows-and-actions/workflow-commands`, `reference/runners/self-hosted-runners` (the hosts); and "Managing GitHub Actions settings for a repository" (retention). gh's source is `pkg/cmd/run/view/logs.go` and `logs_test.go` of `cli/cli` at `0c8853fe`.
- **P**, read 2026-12-27 for which run a required check is read from: "Troubleshooting required status checks", under `docs.github.com/en/pull-requests`.
- **P**, read 2026-12-27 for [conditions](#conditions-a-plan-has-no-word-for) and [outputs](#outputs-of-a-job), under `docs.github.com/en/actions/reference/workflows-and-actions`: `workflow-syntax` (`jobs.<job_id>.outputs`), `contexts` (`needs`), `expressions` (the status check functions) and `workflow-cancellation`.
- **P**, read 2026-12-27 for [re-running](#re-running): `how-tos/manage-workflow-runs/re-run-workflows-and-jobs` and `reference/limits`; "Events that trigger workflows" (`workflow_run`); `rest/actions/workflow-runs` (the three "Re-run …", "Get a workflow run attempt") and `rest/actions/workflow-jobs`; `rest/checks/runs` and `rest/checks/suites` ("Rerequest …").
- **P**, read 2026-12-27 for [what a file starts](#what-a-workflow-file-starts): under `docs.github.com/en/actions`: `reference/workflows-and-actions/events-that-trigger-workflows` (`push`, `pull_request`, `merge_group`), `…/workflow-syntax` (`on`, its filters, "Git diff comparisons", the filter pattern cheat sheet, `concurrency`, `run-name`), `…/contexts` (`github`), `reference/limits` (runs queued); `concepts/workflows-and-actions/workflows`, `concepts/security/github_token`; `how-tos/manage-workflow-runs/skip-workflow-runs` and `…/approve-runs-from-forks`, `how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow` and `…/control-workflow-concurrency`, `how-tos/troubleshoot-workflows`; and "Managing GitHub Actions settings for a repository" (forks), "Troubleshooting required status checks", "Managing a merge queue".
- **P**, read 2026-12-27 for [job tokens](#job-tokens), under `docs.github.com/en`: `actions/concepts/security/github_token`, `actions/tutorials/authenticate-with-github_token`, `actions/how-tos/write-workflows/choose-when-workflows-run/trigger-a-workflow`; `actions/reference/workflows-and-actions/workflow-syntax` (`permissions`, `jobs.<job_id>.permissions`, "How permissions are calculated for a workflow job"); "Managing GitHub Actions settings for a repository" and "Disabling or limiting GitHub Actions for your organization" (the workflow permissions); `rest/actions/permissions` (the four "… default workflow permissions …"); "Rate limits for the REST API" and "Rate limits and query limits for the GraphQL API"; "Publishing and installing a package with GitHub Actions".
- **P**, read 2026-12-27 for [artifacts](#artifacts), under `docs.github.com/en`: `rest/actions/artifacts` (all of it); `actions/concepts/workflows-and-actions/workflow-artifacts`, `actions/tutorials/store-and-share-data`, `actions/how-tos/manage-workflow-runs/download-workflow-artifacts` and `…/remove-workflow-artifacts`; "Managing GitHub Actions settings for a repository" and "Configuring the retention period for checks, workflow runs, commit statuses, artifacts, and logs in your organization". gh's source is `pkg/cmd/run/download/download.go` and `pkg/cmd/run/shared/artifacts.go` of `cli/cli` at `v2.106.0`. The page of `actions/upload-artifact` itself wasn't read.
- **P**, read 2026-12-27 for [concurrency](#concurrency), under `docs.github.com/en`: `actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency`, `actions/concepts/workflows-and-actions/concurrency`, `actions/reference/workflows-and-actions/workflow-syntax` (`concurrency`, `jobs.<job_id>.concurrency`, `strategy.max-parallel`), `…/contexts` (where each may be used), `…/reusing-workflow-configurations` ("Limitations", for a group of the caller's), `actions/reference/limits` (the queue, a run's time); `pull-requests/reference/status-checks` ("Check statuses and conclusions"); `rest/actions/concurrency-groups`.
- **P**, read 2026-12-27 for [dispatches](#dispatches), under `docs.github.com/en`: `rest/actions/workflows` ("Create a workflow dispatch event", in both versions) and `rest/repos/repos` ("Create a repository dispatch event"); `actions/reference/workflows-and-actions/events-that-trigger-workflows` (`workflow_dispatch`, `repository_dispatch`), `…/workflow-syntax` (`on.workflow_dispatch`, `run-name`), `…/contexts` (`inputs`); `actions/how-tos/manage-workflow-runs/manually-run-a-workflow`, `actions/concepts/security/github_token`; "Webhook events and payloads" (both); "Troubleshooting required status checks". gh's source is `pkg/cmd/workflow/run/run.go` of `cli/cli` at `v2.106.0`.
- **P**, read 2026-12-27 for [the other events](#other-events), under `docs.github.com/en`: `actions/reference/workflows-and-actions/events-that-trigger-workflows` (all of it), and "Managing GitHub Actions settings for a repository" (which events an approval is for).
