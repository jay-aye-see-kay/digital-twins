# GitHub checks and statuses domain

> What the twin models of GitHub's commit statuses, check runs and check suites (milestone 5): the entities, the causes as writes and who may cause them, derived state (the combined status, the rollup, a suite's status and conclusion, `isRequired`, the merge gate), REST against GraphQL, visibility, `updatedAt`, ordering and pagination, and the open questions. It builds on [pull requests](domain-pull-requests.md) and the [git domain](domain-git.md).

## How to read this

The terms are those of [domain.md](domain.md#how-to-read-this): **known** (a recording settled it), **observed** (seen by hand) and **believed** (from GitHub's pinned specs in `specs/github/` and its docs, or inferred). Nothing here is known yet: `captures/` holds no exchange of this domain, only the `statuses_url` of every pull request body and `mergeStateStatus` reads under review rules (`CLEAN`, `BLOCKED`, `DIRTY`, `UNKNOWN`; [mergeability](domain-pull-requests.md#mergeability)). One fact is observed: in the test org, with Actions on and no workflows, commits made in the web UI get no check suite ([test org](test-org.md)). So every rule below is **believed** until card 147's recordings, and each implementation card labels its rules so.

The scope, operation by operation, is [milestone 5](milestones-scope.md#milestone-5-checks-and-statuses) in `docs/scope/`.

**Consumers.** gh's default `pr view` reads `statusCheckRollup { contexts { checkRunCount checkRunCountsByState { state count } statusContextCount statusContextCountsByState { state count } } }` of the last commit; `pr checks` reads the contexts themselves, each `StatusContext { context state targetUrl createdAt description isRequired(pullRequestId:) }` and `CheckRun { name checkSuite { workflowRun { event workflow { name } } } status conclusion startedAt completedAt detailsUrl isRequired(pullRequestId:) }`; `pr status` reads the rollup and the base's `branchProtectionRule { requiresStrictStatusChecks requiredApprovingReviewCount }` (strings in gh 2.106.1's binary). A pipeline that gates on CI reads `GET /commits/{ref}/status` and `/check-runs`, or the rollup's `state`, and a CI system without an App posts `POST /statuses/{sha}`.

## Overview

```mermaid
erDiagram
    COMMIT ||--o{ STATUS : "has, per context a history"
    COMMIT ||--o{ CHECK_SUITE : "has, one per App per push"
    APP ||--o{ CHECK_SUITE : owns
    CHECK_SUITE ||--o{ CHECK_RUN : contains
    CHECK_RUN ||--o{ ANNOTATION : "output annotations"
    CHECK_RUN ||--o{ CHECK_STEP : "steps (Actions jobs)"
    CHECK_SUITE |o--o| WORKFLOW_RUN : "made by GitHub Actions"
    WORKFLOW_RUN }o--|| WORKFLOW : "runs"
    BRANCH ||--o| BRANCH_RULE : "required checks, review rule"
    PULL_REQUEST }o--|| COMMIT : "head"
```

A **commit status** is a row a user or an App posts against a SHA: a state (`error`, `failure`, `pending`, `success`), a `context` (default `default`), a description and a target URL. Statuses are immutable; a new one for the same context supersedes the old one, which stays in the list.

A **check run** is one check an App runs on a SHA, inside that App's **check suite** for the SHA. It has a status (`queued`, `in_progress`, `completed`; `waiting`, `requested` and `pending` are Actions' own), a conclusion once completed, times, an output (title, summary, text, annotations, images) and an external ID. GitHub Actions is an App like any other: its suite is a **workflow run** and its check runs are the run's jobs ([the model](actions.md)).

The **rollup** of a commit is the latest status of each context and the latest check run of each name in each suite, with one state. It is what gh, the pull request page and the merge gate read.

## Identifiers

- **Database IDs** come from the write's sequence, as elsewhere ([identifiers](writes.md#identifiers)): a status and a check run have their write's sequence; explicit and implicit suites use `ids.Child(seq, 1)` of the suite or first run creation. A push uses `ids.Child(seq, i+1)` for the zero-based position of each checks writer in App ID order, before skipping disabled Apps and existing suites; annotations use `ids.Child(seq, i+1)` of the create or update that supplied them and keep a separate position within their run.
- **Node IDs** (believed prefixes, from GitHub's next-generation IDs, to confirm by capture): `SC_` a status context, `CR_` a check run, `CS_` a check suite, `WFR_` a workflow run ([observed](public-ci.md#actions), and the one whose array starts with 2), `W_` a workflow, `BPR_` a branch protection rule, all in the repository (`ids.NodeInRepo`). `Status` and `StatusCheckRollup` are keyed by the commit, with believed prefixes `S_` and `SCR_` (C11).
- **GitHub Actions** is a built-in App: slug `github-actions`, ID 15368, owner `github` (9919), name "GitHub Actions" (believed from `GET /apps/github-actions`). The twin knows it in every world without a registration event (`orgdomain.ActionsApp`, rows `orgdb` starts with), as [`web-flow`](domain-git.md#history) is an account. An event that would make an account with ID 15368 is refused. Its bot shares its ID, as every App's bot does in the twin (GitHub's `github-actions[bot]` has its own, believed 41898282).
- A workflow is keyed by its path (`.github/workflows/ci.yml`) in the repository, with `ids.Child(seq, 3)` of the first write naming it; a workflow run is its suite's write's `ids.Child(seq, 2)`; its run number counts up per workflow.

## Causes

The actor is always recorded. A repository the actor can't see is unknown (`ErrReference`); an archived repository refuses every write. Who may cause each, believed from the operations' descriptions:

| Write | Actor needs | Notes |
| --- | --- | --- |
| `status_posted` (repo, sha, state, context, description, target URL) | write (a user, or an App with `statuses:write`) | **Built** (in `prdomain`: it needs the git store; [checks](checks.md)). The SHA must be a commit of the repository (422 otherwise), or a pull request's test merge, as for a check suite, a check run or a deployment (**believed**: [capture](../tasks/backlog/capture-pull-extras.md)); at most 1000 statuses per SHA and context, contexts ignoring case (the 1001st is a 422) |
| `check_suite_created` (repo, head SHA, App) | an App installation with `checks:write` | **Built**. One per App per head SHA in a repository. The twin returns the existing suite on a duplicate request; whether GitHub ever creates a second suite remains open (C4) |
| `workflow_run_requested` (repo, workflow path and name, event, SHA, branch, title, jobs) | who triggered it: anyone who can read the repository; through a story only | **Built**. A suite of Actions', one per run. [Its model](actions.md#causes) |
| `workflow_run_cancel_requested` (run, force) | a user with write, an App with `actions:write`; the twin when [the run is out of time](actions.md#what-the-clock-does) | **Built**. The jobs it ends are [writes of the twin's](actions.md#cancelling) |
| `workflow_run_rerequested` (run, and failed or a job) | a user with write, an App with `actions:write` | **Built**. [A new attempt](actions.md#re-running) in the same suite; its jobs are the twin's writes |
| `workflow_run_deleted` (run), `workflow_disabled`, `workflow_enabled` (path) | a user with write, an App with `actions:write` | **Built**. A run's [suite and check runs go with it](actions.md#deleting-a-run-turning-a-workflow-off) |
| `check_run_created` (repo, head SHA, name, status, conclusion, times, details URL, external ID, output, actions; for an Actions job its suite and its place in the plan) | an App installation with `checks:write`; Actions' jobs are [made by the twin](actions.md#derived-state), and a job's token with `checks: write` makes [one that is no job](actions.md#job-tokens) | **Built** (in `prdomain`: [writes_check.go](../internal/github/prdomain/writes_check.go)). Joins the App's suite for the SHA, making it if there is none (`auto_trigger_checks` doesn't matter here). A conclusion makes it `completed`; `completed` or a `completed_at` needs a conclusion (`ErrCheckIncomplete`); `stale` is refused (`ErrCheckConclusionStale`); at most 50 annotations a request (`ErrCheckTooManyAnnotations`); the SHA must be a commit of the repository. Started at its creation unless told (believed) |
| `check_run_updated` (run, the fields given, more annotations; an Actions job's runner and its steps, replaced) | the App that made it; Actions through the control plane only | **Built**. Fields not given are kept; annotations and images are appended; an output's title and text left out keep the run's (believed); a completed run can take a new conclusion or output (believed); `completed_at`, unless given, is when it completed |
| `check_run_rerequested`, `check_suite_rerequested` | the App, or a user with write | **Built**. The suite goes back to `queued` with no conclusion; runs are unchanged. The twin accepts completed targets only. Its App is told by [webhook](webhooks.md#events). Actions' suites and jobs aren't told so: [a re-run](actions.md#re-running) is a write of its own |
| `check_run_action_requested` (repo, run, identifier) | a user with write | **Built**. A press of one of the run's buttons on github.com, which no API has: [the control plane](server.md#control-plane) presses it. The run must be completed by its App and have the action now, else `ErrCheckNoAction` (believed: the buttons show once a run completes). It changes no check; its App is told by [webhook](webhooks.md#events) |
| `check_suite_preferences_set` (repo, auto-trigger per App) | admin | **Built**. Whether a push makes a queued suite for that App (on by default) |
| `branch_protection_rule_created`, `_edited` (repo, pattern, the rule: in `checks`, the required contexts each with an optional App, and strict), `_deleted` | admin | **Built**. [Branch protection](domain-branch-protection.md#causes) has the writes; what the rule asks of checks is [required checks](checks.md#required-checks) |

A **push** (`commits_pushed`, a merge, a contents write) is also a cause here: for each App installed on the repository with `checks:write` whose auto-trigger preference is on, GitHub makes a `queued` suite for the new head (believed; this is how an App learns of the push, by the [`check_suite` webhook](webhooks.md#events)). The twin does it with the push's own write (`prdomain.PushOf` says which types are pushes, a merge among them).

The twin plays GitHub's half of Actions and never a runner's. A story says that a workflow ran, with its jobs planned, and what its runner did: `w.Repo("acme/api").Workflow(".github/workflows/ci.yml", "CI").By("alice").Plans("build").Run(sha, "pull_request").Job("build").Succeeds()`. A harness plays CI with [rules](runners.md), or a job at a time with [`/__control/runner/job`](server.md#control-plane); an API request acts as Actions only with [a job's token](actions.md#job-tokens), which can't report on a job. See [checks: GitHub Actions](checks.md#github-actions).

**Refusals by name.** A user's token is `ErrCheckNeedsApp`, before anything about the repository; an App without `checks:write` on it `ErrCheckPermission`; another App's run `ErrCheckRunApp` (an unknown reference). What no capture or document settles is `ErrCheckUnmodelled`, wrapped in `ErrInvalid`: Actions' `waiting`, `requested` and `pending` statuses (even Actions', but for `pending`, which the twin itself gives a job that [waits for its turn](actions.md#concurrency)), a suite's 1001st run of one name (GitHub deletes the oldest, believed), reopening a completed run (a `queued` or `in_progress` status with no conclusion), updating a run once it is stale, and annotations outside the documented shape (columns across lines, lines out of order, over-long text).

## Derived state

All computed with the write, never stored in writes.

- **A suite's status** uses the latest run of each name (`prdomain.SuiteState`). It is `queued` while no run has started, `in_progress` while any run hasn't completed, else `completed`, and its conclusion is then the most severe of its runs' by `action_required`, `cancelled`, `timed_out`, `failure`, `neutral`, `success`, `skipped`, `stale` (believed: the order of GitHub's check suite webhook docs; open question C1). A rerequest overrides it to `queued` until a run changes. A suite of GitHub Actions' has its [workflow run's state](actions.md#derived-state) instead, which knows the jobs still to come and puts `failure` first.
- **A stale run.** A run not completed 14 days after it was made reads conclusion `stale` and status `completed` (GitHub's docs), and `completed_at` the moment it went stale (believed). A visibility rule on the simulated clock, not a background job, like `mergeable`'s delay: the run's row keeps `stale_at` and reads compare it with the read clock ([read_check.go](../internal/github/prdb/read_check.go)); listings filter by the status as read. A job of GitHub Actions' never goes stale: [the clock ends it](actions.md#what-the-clock-does), by a write.
- **Latest runs** (`filter=latest`, REST's default): the newest run of each name in each suite, taken before the name, status and App filters, so a rerun hides the run it replaced (believed, C10). Of a workflow run, only [its latest attempt's jobs](actions.md#re-running).
- **The combined status** (REST; `prdb.Combine`, also `Commit.status`): the latest status of each context, contexts compared ignoring case, and `failure` if any is `error` or `failure`, else `pending` if any is `pending` or there are none, else `success` (the operation's description).
- **The rollup** (GraphQL `StatusCheckRollup`): its contexts are the latest status per context and the latest run per name per suite (a rerun hides the run it replaced); its `state` is `FAILURE` or `ERROR` if a status is, or a completed run's conclusion is `failure`, `timed_out`, `cancelled`, `action_required` or `startup_failure`; else `PENDING` if a status is pending or a run isn't completed; else `SUCCESS` (`neutral` and `skipped` pass). `EXPECTED` is a required context that hasn't reported (believed; C2): not derived yet, so the rollup's state ignores rules. A commit with no status and no run has a null rollup, and a null `Commit.status` (C3). The twin refuses `state` if resolving a stale run would change the verdict or if an error competes with a failure (C2); the counts and contexts remain readable.
- **Counts by state** (`checkRunCountsByState`, `statusContextCountsByState`): over the rollup's contexts, a run counted by its conclusion when completed and by its status otherwise; states with no context are left out (believed; C5).
- **`isRequired`** (`pullRequestId` or `pullRequestNumber`; built): whether the pull request's base branch, by its rule or [a ruleset](rulesets.md#graphql), requires this context (a status's `context`, ignoring case; a run's `name`, exactly), and if the rule names an App, whether this run is that App's (or the status its bot's). A check run in the suite of [an older run of its workflow](actions.md#re-running) isn't required (believed). Without a pull request argument it is false (believed). REST's combined status entries carry `required` when the ref is a branch with a rule, by the same test, and leave it out otherwise (believed, C6).
- **The merge gate** (`prdomain.Gate`; [mergeability](domain-pull-requests.md#mergeability) gains three states): `BLOCKED` while a required context is missing, pending or failing; `BEHIND` under a strict rule while the head doesn't contain the base's head; `UNSTABLE` when every required context passes but another report isn't passing, failing or pending (the enum's "Mergeable with non-passing commit status"); else what milestone 4 says, in that order after `UNKNOWN` and `DIRTY`. A required context is every report that matches it, so a status and a run of one name are both required (GitHub's "Troubleshooting required status checks"), but of a workflow of GitHub Actions' only [its newest run's](actions.md#re-running) (the same page); a run passes with `success`, `neutral` or `skipped`, and a stale one doesn't. REST's `mergeable_state` in lower case. A merge against a blocking context is refused after the review rule: REST 405 `Required status check "build" is expected.`, `... is in progress.` or `... has failed.` for the first in the rule's order, then `Head branch is not up to date with the base branch` (believed wording, C7), GraphQL `UNPROCESSABLE` with the same words; an admin merges past it as past the review rule.
- **A check run's `pull_requests`** (REST) and a suite's `matchingPullRequests`: the open pull requests of the same repository whose head is the run's SHA on its branch (a fork's head is not detected, as the operations say).

## REST against GraphQL

| Thing | REST | GraphQL |
| --- | --- | --- |
| Combined state | `GET /commits/{ref}/status`: statuses only, `pending` when there are none | `Commit.status.state` (statuses only, null when none); `statusCheckRollup.state` (statuses and runs) |
| Statuses | `GET /commits/{ref}/statuses`, newest first, every one; `POST /statuses/{sha}` | `Status.contexts` (latest per context), `Status.context(name:)`; no mutation |
| Check runs | `/check-runs/{id}`, `/commits/{ref}/check-runs` (`check_name`, `status`, `filter=latest | all`, `app_id`), `/check-suites/{id}/check-runs`; `POST`, `PATCH` | `CheckSuite.checkRuns`, the rollup's contexts; `createCheckRun`, `updateCheckRun` |
| Suites | `/check-suites/{id}`, `/commits/{ref}/check-suites`; `POST`, rerequest, preferences | `Commit.checkSuites`; `createCheckSuite`, `rerequestCheckSuite`, `updateCheckSuitePreferences` |
| Workflow run | not milestone 5's (Actions); a job's `html_url` and `details_url` are its page under the run | `CheckSuite.workflowRun` (null for a suite not made by Actions), `WorkflowRun`, `Workflow`, `CheckRun.steps` |
| Required | `required` on a combined status entry (C6) | `isRequired(pullRequestId:)`; `Ref.branchProtectionRule` |

A `ref` in REST is a SHA, a branch or a tag, resolved as the commits API does ([git domain](domain-git.md)); an unknown one is 422 `No commit found for SHA: x` (believed, C8).

## Visibility and errors

Reads need read on the repository: anonymous on a public one, and a 404 on a private one the viewer can't see, as for commits. An App's token needs `checks:read` for checks and `statuses:read` for statuses. For mixed reads (`statusCheckRollup` and `Status.combinedContexts`) the twin requires both permissions. It returns `FORBIDDEN` when the token has neither and `NOT_IMPLEMENTED` when it has only one until GitHub's behaviour is recorded. This gate precedes presence checks, counts and state evaluation. Writes:

- **A status** needs write; read-only gets 404 on a private repository and 403 on a public one (believed, as other writes). Built: the 404; the public repository's 403 is a named 501 until card 147 records its wording.
- **A check run or suite** from a user's token is 403 `You must authenticate via a GitHub App.` (believed wording); from an App without `checks:write`, 403 `Resource not accessible by integration`; updating another App's run is 404 (believed). GraphQL's mutations answer the same cases `FORBIDDEN`, `FORBIDDEN` and `NOT_FOUND` ([checks](checks.md#check-mutations-over-graphql)).
- **Preferences** need admin.

## updatedAt

A status (built) or a check run does not bump its pull request's `updatedAt` (believed; [updatedAt](domain-pull-requests.md#updatedat), C9). A status's `updated_at` is its `created_at`. A suite's `updated_at` moves with its runs (believed). A check run has no `updated_at`.

## Ordering and pagination

REST lists page with `Link` and `per_page` up to 100, as elsewhere. Statuses come newest first (documented); the combined status lists one per context, in an order C10 settles (the twin: by context's latest status ID, newest first). Check runs for a ref and suites order by ID descending (believed, C10). GraphQL connections are positional over the same orders; the rollup's contexts list statuses then runs (believed, C10). `GET /commits/{ref}/check-runs` looks at the 1000 newest suites only.

## Not modelled

A check suite for a branch made or moved by the refs API or a revert ([W36](webhooks.md#open-questions)). Actions itself: running workflows, reading workflow files (a run's file isn't checked to exist), job steps' timing beyond what a story gives, waiting jobs and `startup_failure`, and the rest of the Actions API: [what is built](actions.md#what-is-built). Deployments, a run's `deployment`. Commit statuses' 1000-per-context cleanup is a 422, not deletion; the 1000-runs-per-name rule deletes the oldest (believed) and is left as a refusal by name until captured.

## Open questions

C1. A suite's conclusion precedence across its runs, and a suite with no runs once rerequested. C2. When the rollup's state is `EXPECTED`, and whether a missing required context is a rollup context at all. C3. Whether a commit with nothing reported has a null rollup and a null `Commit.status`, or empty ones. C4. Whether a rerequested or a second `POST /check-suites` makes a new suite for the same App and SHA, and what the rollup then shows. C5. Counts by state: a run in progress counted as `IN_PROGRESS`, `QUEUED` or `PENDING`; empty states left out. C6. When a combined status entry's `required` is non-null (the twin: by a branch with a rule). C7. The merge refusal's wording per blocking state and with several blocking contexts, over REST and GraphQL, a strict rule's refusal, the order of the review and the checks refusals, `mergeStateStatus` for a pending required check and a pending optional one, and the order of `BLOCKED`, `BEHIND` and `UNSTABLE` when several apply. C8. A status on an unknown or abbreviated SHA; a ref that is a branch. C9. Whether a status or a run bumps a pull request's `updatedAt` (a check of [P1](domain-pull-requests.md#open-questions)). C10. The orders: the combined status's contexts, the rollup's contexts, runs and suites for a ref, ties in the same second. C11. Node ID prefixes of `Status` and `StatusCheckRollup` (and `WFR_`, `W_`); the `details_url` of a run made without one. C12. A workflow re-run: a new check suite per attempt or the run's own, and what the rollup and `CheckSuite.workflowRun` show. C13. The built-in App's body (client ID, logo colour, permissions, writes, `updated_at`) and its node ID's format; an Actions job's and step's external IDs; a workflow run's `displayTitle` rule and its times.
