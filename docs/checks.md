# Checks and statuses over REST and GraphQL

> How the twin serves milestone 5 over both APIs: the operations, fields and mutations built so far, where each value comes from, who may read and write, what is believed and what is refused. [domain-checks.md](domain-checks.md) is the model.

Checks and statuses are an API surface, independent of who produces them: nothing but the [GitHub Actions section](#github-actions) assumes GitHub Actions or any CI. A CI system (Buildkite, an Actions runner, a script) produces the same events by calling the same API a consumer reads. Nothing is captured yet: every rule below is **believed** from GitHub's pinned descriptions in `specs/github/` and its docs, until card 147 records them.

```mermaid
flowchart LR
  ci["any CI: a user's token,<br/>or an App with statuses:write"] -- "POST /statuses/{sha}" --> cmd[command handler]
  seed["seed / story builder<br/>w.Repo(..).Status(sha, ctx)"] --> ap[append]
  cmd --> ap["append status_posted"]
  ap --> proj["prproj: commit_statuses"]
  proj --> comb["prproj.Combine<br/>latest per context, state"]
  comb --> rest["GET /commits/{ref}/status"]
  comb --> gql["Commit.status"]
  proj --> list["GET /commits/{ref}/statuses<br/>newest first"]
```

## GitHub Actions

The twin plays GitHub's half of Actions: a push, a pull request or a merge group [starts the runs](actions.md#what-a-workflow-file-starts) of the repository's workflow files, or a story or a harness says that a workflow ran, and with which jobs, through the seed or `/__control/events`; and the twin queues and skips the jobs. It never runs one: a runner's reports are told too, as the built-in App's bot `github-actions[bot]`. The App is in every world without a registration event; it can't be installed, and the only tokens that act as it are [its jobs' own](actions.md#job-tokens). A harness can have [rules](actions.md#rules-that-run-jobs) run every job, or play CI in real time itself, and card 147's recorded runs can be replayed the same way. No rule here is captured: each is **believed**, from GitHub's docs and the pinned schema, unless [its design](actions.md) says it is documented or observed.

```mermaid
flowchart LR
  story["story: w.Repo(..).Workflow(path, name)<br/>.Run(sha, event).Job(name).Succeeds()"] --> ap[append]
  harness["harness: POST /__control/events<br/>as github-actions[bot]"] --> ap
  story --> suite["workflow_run_requested<br/>(a workflow run = an Actions suite)"]
  suite -->|"the twin queues and skips"| made["check_run_created (a job)"]
  ap --> job["check_run_updated<br/>+ runner, steps"]
  suite --> proj["prproj: workflows, workflow_runs"]
  job --> steps["prproj: check_runs, check_steps"]
  proj --> gql["CheckSuite.workflowRun, WorkflowRun, Workflow"]
  steps --> gql2["CheckRun.steps; job pages"]
  proj --> rest["REST suites and runs: app github-actions"]
```

**The events.** The model, its rules and how sure each is are in [GitHub Actions](actions.md#the-model); this is what the twin takes.

- `workflow_run_requested`, by who triggered it: `repo`, `path` (directly in `.github/workflows`, `.yml` or `.yaml`), `name`, `event`, `sha`, `branch`, `title`, `jobs` ([each](actions.md#causes) with `key`, `name`, `labels`, and optionally `needs`, `when` or [`if`](actions.md#conditions-a-plan-has-no-word-for), `continue_on_error`, `matrix_name`, `matrix_labels`, `fail_fast`, `timeout_minutes`, `permissions`, `max_parallel` and `concurrency`), `concurrency` for the [group](actions.md#concurrency) it waits its turn in, and `run_number` only to replay a real run's. One that [the twin started itself](actions.md#the-switch) is refused. A commit can have many, unlike another App's one suite.
- `workflow_runs_set`, by the harness: `start`, and `repo` or none for the whole twin. [The switch](actions.md#the-switch) of the runs that the twin starts itself, which `PUT /__control/actions` appends too.
- `workflow_run_cancel_requested`, by who can write: `repo`, `run` (its ID, as in the API) and optionally `force`. It is what [cancelling](actions.md#cancelling) over REST appends.
- `workflow_run_rerequested`, by who can write: `repo`, `run`, and `failed` for the jobs that failed or `job` for one, by its ID; without either, all. `debug` says that it was asked for [with debug logging](actions.md#logs). It is what [re-running](actions.md#re-running) appends. The jobs of the new attempt, those that are copied too (`copy_of`), are the twin's own.
- `workflow_dispatched`, by who can write: `repo`, `path`, `ref` (whole: `refs/heads/main`), `inputs` (each a text) and `return_run_details`; and `repository_dispatched`: `repo`, `event_type` and `client_payload`. They are what [the two dispatches](actions.md#dispatches) append, and the twin starts the run.
- `workflow_schedule_due` and `workflow_schedules_left_out`, by `github-actions[bot]`, are the twin's own, for [schedules](actions.md#schedules), and `workflow_runs_due` for [runs that come late](consistency.md#workflow-runs).
- `workflow_run_logs_deleted` (`repo`, `run`), by who can write: its [logs](actions.md#logs) deleted, and not the run. `workflow_artifact_deleted` (`repo`, `artifact`): one of its [artifacts](actions.md#artifacts).
- `workflow_run_deleted` (`repo`, `run`), and `workflow_disabled` and `workflow_enabled` (`repo`, `path`), by who can write: what [deleting a run and turning a workflow off](actions.md#deleting-a-run-turning-a-workflow-off) append. A `workflow_run_requested` for one that is off is refused.
- `job_token_issued` (`repo`, `job`, `token`), by `github-actions[bot]`, gives a running job [its token](actions.md#job-tokens), and what that then does has the job's ID as the event's `job`. A `check_run_created` and `check_run_updated` with it are of a check run that is no job.
- `check_run_created` by `github-actions[bot]`, a job queued, skipped or cancelled, is the twin's own: `/__control/events` answers a workflow run with the run alone, and the jobs are in the log after it.
- `check_run_updated` by `github-actions[bot]` is a runner's report on a job: `status` `in_progress` with `runner` (`id`, `name`, `group_id`, `group_name`) as it starts, `steps` (name, number from 1 in order, status, conclusion, times, optional external ID; each report replaces them), and once a `conclusion`, with the [`outputs`](actions.md#outputs-of-a-job) that other jobs read. A `log`, in each step or once beside them, is [what the job wrote](actions.md#logs), and `artifacts` are [what it left](actions.md#artifacts), added to those of the reports before. A job reported finished without having started says its runner then. The job's ID is its check run's, from any read of the commit's check runs. **A job that nobody reports on is ended by [the clock](actions.md#what-the-clock-does)**: one queued for a self-hosted runner after 24 hours, one running after 6, and whatever is left with its run after 35 days.

A run keeps the name it was told; [what its workflow is called](actions.md#which-workflows-there-are) is another matter. The title is told; the builder takes the open pull request's for `pull_request` and `pull_request_target` runs and the commit's subject otherwise (`prdomain.DefaultDisplayTitle`, GitHub's rule without a `run-name`). Whether the commit has the workflow file isn't checked, nor whether Actions is on. An archived repository takes neither a run nor a report. The [refusals](actions.md#refusals) are by name. A `check_suite_rerequested` or `check_run_rerequested` of an Actions suite or job is refused: it is told as a re-run.

**GraphQL.** `CheckSuite.workflowRun` is the run an Actions suite is, null for another App's: `id` (`WFR_`, [its form observed](public-ci.md#actions)), `databaseId` (`ids.Child` 2 of its event), `runNumber`, `runAttempt` (the latest), `event`, `displayTitle`, `createdAt` and `updatedAt` (the suite's), `url` and `resourcePath` (`/{owner}/{repo}/actions/runs/{id}`), `checkSuite` and `workflow`. `Workflow`: `id` (`W_`), `databaseId` (`ids.Child` 3 of the run that first named its path, or a child of the event that first put its file on the default branch), `name`, `state`, `createdAt` and `updatedAt` as [REST has them](actions.md#which-workflows-there-are), `url` and `resourcePath` (`/{owner}/{repo}/actions/workflows/{file}`). The workflow filename is escaped as a single URL path segment. Both types resolve with `node(id:)`; installation tokens need `checks:read` and must cover a private repository. `Workflow.runs` is [with the lists](actions.md#the-lists). `WorkflowRun.file` is [there](actions.md#a-run-a-job-and-a-workflow) too. `WorkflowRun`'s `deploymentReviews` and `pendingDeploymentRequests` are the Actions milestone's and answer "not implemented". The suite's `creator` is who triggered the run (believed; an App's is refused, as for any suite). `CheckRun.steps` lists a job's steps (filtered by `number`), each with `secondsToCompletion` from its start to its completion; another App's run has none. A job's `url`, `permalink` and `resourcePath` are its page under its run, `/{owner}/{repo}/actions/runs/{run}/job/{id}`, and `detailsUrl` is that page unless told.

**REST.** Check runs and suites show the App `github-actions` (ID 15368, owner `github`, ID 9919), a job's `html_url` and `details_url` its page as above. Nothing else in the bodies changes; the Actions API is [its own](actions.md#a-run-a-job-and-a-workflow). `GET /apps/github-actions` answers anyone, as for any public App.

**The built-in App's values** are believed, from GitHub's public App: name "GitHub Actions", the description, `external_url`, `created_at` 2018-07-30, `updated_at`, the permissions and the events it subscribes to, and a legacy node ID (`MDM6QXBwMTUzNjg=`, as accounts made before 2021 have), which resolves through GraphQL `node(id:)`. Its client ID and badge colour aren't known: REST leaves `client_id` out and GraphQL's `App.clientId` and `logoBackgroundColor` answer "not implemented" for it alone. The twin's `GET /users/github-actions[bot]` exposes the bot with the App's numeric ID, 15368. `GET /user/{account_id}` and `GET /users` exclude bots. GitHub's separate bot account ID (believed 41898282) is not modelled. A job's or step's external ID is as told, null if not.

**Consumers.** `TestActionsRunGatesAutoMerge` merges on a required job that needs another. `TestConsumerSeesActionsChecks` plays a run on `acme/api#11`'s new head and reads it with gh's own pinned queries (`pr view --json statusCheckRollup`, `pr checks`) and REST. `TestGhCLI` runs the pinned gh against the base world's jobs (`pr view 11 --json statusCheckRollup` and `pr checks 11` with JSON workflow names and events). `TestConsumerRunsGhPrChecks` also uses `--required` to select the Actions build job of the newer of two runs under an App-bound branch rule.

**For card 147 to capture:** a check run and suite of a real Actions run (the App's whole body, its `client_id`, permissions and events, `html_url` and `details_url`, a job's `external_id`), `CheckSuite.workflowRun` and `Workflow` (IDs and prefixes, URLs, `displayTitle`, times), `CheckRun.steps` (`externalId`, `secondsToCompletion`), a re-run's suite and attempt, and `App.logoBackgroundColor`. The lab world gets its Actions chapter from those recordings, not before.

## A check that is missing

Read this before trusting a green commit in a twin whose repositories have workflow files. GitHub may have a workflow run on a commit that the twin [couldn't start](actions.md#a-run-that-isnt-started): one with an environment, one whose job calls another workflow, one that waits for an approval. The commit then has no check of it, and without any other its rollup is null and its merge state clean, which on GitHub it isn't. The answer stays so, and says beside it what is missing (twin):

- **REST**: `X-Twin-Missing-Runs: .github/workflows/ci.yml for pull_request at 9f3c…; see GET /__control/actions`, ten runs at most by name and then how many more. It is on a commit's check runs, check suites, statuses and combined status, a suite and its runs, and a pull request by its number.
- **GraphQL**: `"extensions": {"twin": {"missing_runs": [{"repo", "path", "event", "sha", "reasons"}], "see": "GET /__control/actions"}}`, where `statusCheckRollup`, `checkSuites`, a commit's `status`, a merge queue's entry or `mergeStateStatus` is selected.

**An App's token** is told of a private repository only what its permissions show: nothing of a commit that it may not read, and without `contents`, `actions`, `checks` or `pull_requests` neither the file nor the reasons.

A test that asserts on checks should assert that neither is there. **A required check that the missing run would have waits**, by name, as [the gate](#the-merge-gate) reads it: `BLOCKED`, "is expected", and auto-merge and a merge queue wait too. A webhook's payload has no such notice, and its pull request's merge state is worked out before the run of that very event is known to be missing. A list of pull requests has none, as it shows no checks.

## Required checks

**The rule.** What a branch requires of statuses and check runs is the `checks` part of its [branch protection rule](domain-branch-protection.md#the-rule): `{"strict", "required": [{"context", "app_id"}]}`, where a context without an `app_id` may come from any source. It comes from a seed, `/__control/events` ([the events](domain-branch-protection.md#causes)), REST or GraphQL ([writing rules](domain-branch-protection.md#reading-and-writing-rules), which say what App a check given without one is pinned to). In a story: `w.Repo("acme/api").By("owen").RequireChecks("main", true, prdomain.RequiredCheck{Context: "build"})`, or `Protect` for a whole rule. A context named twice, or more than 100, is `ErrProtectionUnmodelled`; an unknown `app_id` is a reference error. Everything below reads the branch's effective rule, whichever pattern it has.

**GraphQL** ([resolver_rule.go](../internal/github/graphql/resolver_rule.go)):

- `Ref.branchProtectionRule`: a branch's effective rule, null for a branch without one or another kind of ref. `Repository.branchProtectionRules`: every rule in the order they were made, positional cursors. `node(id:)` finds a `BPR_` ID (believed prefix).
- `BranchProtectionRule`: `id`, `databaseId`, `pattern`, `requiresApprovingReviews` (a review part is set), `requiredApprovingReviewCount` (null without a review part), `dismissesStaleReviews`, `requiresStatusChecks` (a checks part is set), `requiresStrictStatusChecks`, `requiredStatusCheckContexts`, `requiredStatusChecks { context app }` (`app` null for any source), `matchingRefs` (the branches whose effective rule it is, so not one that another rule wins; `query:` not implemented) and `repository`. The rest of the rule is in [reading and writing rules](domain-branch-protection.md#reading-and-writing-rules). An installation token needs `administration:read` to read either rule field or look up a rule by node ID, even when no rule exists (as REST's protection reads, believed).
- `isRequired(pullRequestId:)` or `(pullRequestNumber:)` on `StatusContext` and `CheckRun`: whether the base branch of that pull request, by its rule or [a ruleset](rulesets.md#graphql), requires the context. A status matches a required context ignoring case (as statuses' contexts do) and, if the rule names an App, only when that App's bot posted it; a run matches its name exactly and, if the rule names an App, only that App's run. What [the merge gate](#the-merge-gate) doesn't read of GitHub Actions' isn't required, whatever its name (believed): what is in the suite of [a run that isn't its workflow's newest on the commit](actions.md#re-running), or of one for an event that counts for no required check, as one that was dispatched. Without a pull request argument it is false. An installation token needs `pull_requests:read` to look up the pull request. Both arguments, or a pull request of another repository, are not implemented; a missing pull request or an ID whose repository does not match the stored pull request is `NOT_FOUND`.
- The rollup's `state` doesn't read rules: a required context that hasn't reported is not a context and doesn't make the state `EXPECTED` (C2 is still open).

**REST.** `GET /commits/{ref}/status` sets each entry's `required` when `ref` resolves to a branch with a rule or a ruleset (`main`, `heads/main` or `refs/heads/main`): whether one requires it, as `isRequired`. By SHA, tag or a branch without a rule, `required` is left out, as in GitHub's example (believed: C6).

The branch list, get and rename responses include `protection.required_status_checks` wherever they already show `protection`. Both REST versions report the required `contexts` and `checks` in rule order, with a nullable `app_id` (`null` means any source). The summary's `enforcement_level` is `non_admins` when a checks rule exists, `everyone` when it includes admins, and `off` with empty lists otherwise. The pinned summary schema has no `strict` field; strict is not an enforcement level.

All believed. **For card 147 to capture:** a branch rule's GraphQL with required checks and an App; `isRequired` with each argument, with none, and with a pull request of another branch; `required` on the combined status by branch and by SHA; the rule's node ID prefix; a branch list and get with checks enabled, including the enforcement level and App IDs for an App-bound check and a check from any source.

## The merge gate

A branch's checks rule ([required checks](#required-checks)) gates merging into it, over REST and GraphQL alike. Everything here is **believed** (C7): the captures hold only the review rule's `BLOCKED`.

```mermaid
flowchart LR
  ev["status_posted, check_run_*,<br/>branch_protection_rule_*, a push,<br/>pr opened / reopened / retargeted / merged"] --> sys["checks_gate system<br/>prdomain.Gate on the head"]
  push["head or base move"] --> tm["test merge<br/>base_in_head"]
  sys --> ms["Pull.MergeState<br/>mergeStateStatus, mergeable_state"]
  tm --> ms
  dom["domain: PRMerged.check<br/>prdomain.Gate on the head"] --> ref["405 / UNPROCESSABLE"]
```

**The rule** (`prdomain.Gate`, [gate.go](../internal/eventlog/prdomain/gate.go)), one function the domain's merge check and the projection's system both call; the oracle test checks they agree after every event. It reads the head's latest reports as the rollup takes them: each context's latest status and each suite's latest run of each name. A required context is every report matching it (a status by context ignoring case, a run by name exactly; only the named App's when the rule names one, its bot's status included), so a status and a run of one name are both required (GitHub's "Troubleshooting required status checks"). Of the runs of one Actions workflow on the commit [only the newest's](actions.md#re-running) can match, by the same page, and none of a run for an event such as `workflow_dispatch`: its jobs, and what they made with their tokens. It fails if one fails (a status's `error` or `failure`; a run's conclusion other than `success`, `neutral` or `skipped`, `stale` included), else is pending if one is (a status's `pending`, a run not completed), else is expected if none matched, else passes. A report no required context matches makes the head unstable unless it passes.

**`mergeStateStatus` and `mergeable_state`** (`prproj.Pull.MergeState`), in order: `UNKNOWN` while `mergeable` is (its delays apply as before); `DIRTY` for a conflict; `BLOCKED` under an unmet review rule, for [an unresolved conversation, a locked base or an unsigned commit](domain-branch-protection.md#what-a-rule-does-to-a-merge) or while a required context hasn't passed (`UNKNOWN` where the review rule turns on [an App's verdict whose effect isn't known](app-writers.md#who-a-verdict-counts-for), or a signatures rule on one the twin can't verify, and nothing else blocks); `BEHIND` under a strict rule while the head doesn't contain the base's tip; `UNSTABLE` while an optional report is pending or failing (the enum's "Mergeable with non-passing commit status"); else `CLEAN`. The `checks_gate` system ([gate.go](../internal/projection/prproj/gate.go)) works the gate out in the tick of a status, a run created or updated, a workflow run requested, run again or deleted, a rule made, edited or deleted, a branch made, moved or renamed, and a pull request opened, reopened, retargeted or merged; the test merge keeps `base_in_head`. A stale run doesn't change the kind (pending and stale both don't pass), so the tick's value holds as the clock moves. Under the push lag a read sees the old head's gate until the push arrives ([consistency](consistency.md)). A closed pull request keeps its last.

**Merging** (`prdomain.PRMerged`): after the review rule, a required context that hasn't passed refuses with REST's 405 and GraphQL's `UNPROCESSABLE`, naming the first in the rule's order: `Required status check "build" is expected.`, `... is in progress.` or `... has failed.` (the domain records the message in the refusal, based on the gate at the merge attempt; a run stale by then reads stale); then a strict rule's out-of-date head, `Head branch is not up to date with the base branch`. REST adds the protected branches article as `documentation_url`. [Who gets past](domain-branch-protection.md#who-gets-past) both is an admin the rule doesn't include. `merge-async` leaves the refusals not implemented, as the review rule's, and an admin's merge past the checks rule without `bypass_rules`. [Auto-merge](domain-pull-requests.md#auto-merge) and the [merge queue](merge-queue.md) wait for the same checks.

What a consumer sees: `mergeStateStatus` and REST's `mergeable_state` follow the checks; a pipeline that polls the combined status and the check runs of the head, then merges, gets the 405 while a required check is missing, pending or failing, and the merge once they pass.

**For card 147 to capture:** a refused merge for a missing, a pending and a failing required check and for several at once, over REST and GraphQL; a strict rule's refusal and `BEHIND`; `mergeStateStatus` with a pending optional check, a stale run, and with a review rule and a checks rule both unmet; an admin's merge past each.

## Check mutations over GraphQL

An App can report over GraphQL everything it can over REST. Each mutation appends the event of the REST operation beside it, through the same domain rules ([mutation_check.go](../internal/github/graphql/mutation_check.go)). `TestCheckWritesAreTheSameEvent` sends each write both ways to two twins from the same seed and requires identical events: type, actor, payload, sequence and time.

| Mutation | REST operation | Event | Payload |
| --- | --- | --- | --- |
| `createCheckRun` | `checks/create` | `check_run_created` | `checkRun` |
| `updateCheckRun` | `checks/update` | `check_run_updated` | `checkRun` |
| `createCheckSuite` | `checks/create-suite` | `check_suite_created`, or nothing if the App already has one on the commit | `checkSuite`, the existing one in that case |
| `rerequestCheckSuite` | `checks/rerequest-suite` | `check_suite_rerequested`, or for a suite of GitHub Actions' [`workflow_run_rerequested`](actions.md#re-running) | `checkSuite` |
| `updateCheckSuitePreferences` | `checks/set-suites-preferences` | `check_suite_preferences_set`; nothing for an empty list | `repository` |

The inputs map to the events field by field. Enums are lowered to REST's spelling (`IN_PROGRESS` is `in_progress`). `startedAt` and `completedAt` become UTC. `CheckRunOutput` becomes the output, its `CheckAnnotationData`'s `location` the annotation's lines and columns, and `CheckRunOutputImage` an image. `CheckRunAction`s are the run's buttons: neither API reads them back, and pressing one is [an event of its own](domain-checks.md#causes), told to the App by [webhook](webhooks.md#events). A `CheckSuiteAutoTriggerPreference`'s `appId` is the App's node ID (`A_`). GraphQL requires an output's `title` on update as well as on create, so an update always sets it. GitHub has no `rerequestCheckRun` mutation; use REST's.

Creating or updating a run or a suite needs an installation with `checks:write`. A suite's App, or a user with write, may rerequest it. Preferences need an admin, or an installation with `administration:write`. Users need `repo` or `public_repo` for the last two. All five mutations require an installation token to cover the target repository, even when returning an existing suite or accepting an empty preferences list. Preferences only accept Apps the viewer can see through `node(id:)`; a private App's installation on the repository does not grant visibility. No capture sends a check mutation, so every answer below is **believed**. Nothing is appended before a refusal.

| Case | Answer |
| --- | --- |
| A user's token creating or updating a run or a suite | `FORBIDDEN` `You must authenticate via a GitHub App.` (REST's words) |
| An App without `checks:write` (or `administration:write` for preferences), an installation token that doesn't cover the target public repository, or another App rerequesting a suite | `FORBIDDEN` `Resource not accessible by integration` |
| A user without write rerequesting, or without admin setting preferences | `FORBIDDEN` `<login> does not have the correct permissions to execute ...`, as other mutations |
| A repository, run, suite or App ID that names nothing the viewer sees; another App's run; a run or suite of another repository | `NOT_FOUND` in `node(id:)`'s words |
| A `headSha` that isn't one of the repository's commits (or isn't 40 hex digits, for a run) | `UNPROCESSABLE` `No commit found for SHA: x` |
| `COMPLETED` without a conclusion, a `STALE` conclusion, more than 50 annotations | `UNPROCESSABLE`, REST's field messages |
| Creating a run or suite, or updating a run, for an App registered without a homepage or permissions | `NOT_IMPLEMENTED` before changing anything, as REST can't render the App in the result |
| Actions' `WAITING` and `PENDING` statuses, told of an App's run, `STARTUP_FAILURE`, an annotation whose path isn't a file at the commit, an abbreviated SHA for a suite, `actions: []` on update, a rerequest of an unfinished suite, an App named twice, an archived repository, a time that isn't ISO 8601 with a zone, any other input the domain refuses | `NOT_IMPLEMENTED`, naming the case |

`TestConsumerReportsChecksOverGraphQL` reports a run through GraphQL and reads it over REST, through its annotations and suite and as gh reads the rollup. A user then asks for a re-run. `TestCheckMutationsReadBackAcrossAPIs` compares each write through both APIs with the check entities. For card 147 to capture: each mutation's success and its user, App and validation refusals, including the wording of the user's `FORBIDDEN`, an unknown SHA and the `UNPROCESSABLE` messages.

## The GraphQL rollup

`Commit.statusCheckRollup` combines the latest status per context with the latest run per name in each suite. `PullRequest.statusCheckRollup` follows the current head, not the previous head or a test merge. A commit with nothing reported has a null rollup. `TestConsumerReadsRollup` posts both kinds of reports through REST and checks the GraphQL view through state changes and a retry.

`contexts` pages statuses first, then runs. The counts describe the whole connection, not one page. Completed runs count by conclusion; other runs count by status. See [the state rules](domain-checks.md#derived-state). Two unresolved cases return `NOT_IMPLEMENTED` for `state` without preventing reads of the contexts or counts: a status error alongside another failing context, and a stale run when its treatment changes the verdict.

`Commit.checkSuites` leads to the App, runs and annotations. In `CheckRunFilter`, `statuses` overrides `status`. The twin refuses an empty `statuses` list or a nonpositive `appId` rather than silently returning all runs. `CheckSuite.creator` is the user who triggered the push, not necessarily the commit author. A rerequest doesn't replace the creator. The schema requires a User for a non-null result, so the twin explicitly refuses the field for a bot trigger until that case is observed. Only [GitHub Actions](#github-actions) jobs have steps and a workflow run. `isRequired` is card 144's ([required checks](#required-checks)). The node prefixes for runs (`CR_`), suites (`CS_`), status contexts (`SC_`), combined statuses (`S_`) and rollups (`SCR_`) are believed. Cross-API agreement tests and the [CLI differential](server.md#gh-against-the-lab-github-and-the-twin) do not replace a capture of a populated rollup.

### Annotation IDs and suite links (card 148)

GraphQL `CheckAnnotation.fullDatabaseId` is the annotation's own 64-bit database ID, returned as a decimal BigInt string. Appending annotations leaves existing IDs intact. The deprecated `databaseId` is not served; REST's annotation body contains neither field.

`CheckSuite.url` and `resourcePath` point to the commit's checks page with the suite selected: `/{owner}/{repo}/commit/{sha}/checks?check_suite_id={suiteId}`, with `https://github.com` prefixed for `url`. This is a web URL, not REST's `/check-suites/{id}` API link. The pinned schema specifies the fields but not the URL format or when annotation IDs are non-null, so these rules are **believed**. In card 147's populated checks capture, select `url` and `resourcePath` on the suite and `fullDatabaseId` on the failing job's annotations. Repeat the annotation read and compare IDs; capture an App-created suite and an annotation append when the writer App is available.

## Check suites over REST

A suite groups one App's runs on one repository commit. Read it at `GET /repos/{owner}/{repo}/check-suites/{id}`, or list a ref's suites at `GET /repos/{owner}/{repo}/commits/{ref}/check-suites` with optional `app_id` and `check_name` filters. Its status and conclusion come from its runs, not a separate CI report. See [derived state](domain-checks.md#derived-state) for the believed conclusion precedence.

- A push can create a queued suite before the App has reported any runs. A repository admin can turn this off per App with `PATCH /repos/{owner}/{repo}/check-suites/preferences`, for example `{"auto_trigger_checks":[{"app_id":123,"setting":false}]}`. This changes future pushes, not existing suites.
- An installation with `checks:write` can still `POST /repos/{owner}/{repo}/check-suites` with a `head_sha`, or let its first check run establish the suite.
- The owning App or a user with write access can `POST` to `check-suites/{id}/rerequest` or `check-runs/{id}/rerequest` under the repository. The suite returns to `queued` without a conclusion. Existing runs keep their results; the twin does not run CI. The twin accepts a rerequest only for a completed suite or its latest completed run of a given name. It refuses to reset an active suite, repeat a pending rerequest or rerequest a superseded attempt. These are limits of the model, not observed GitHub refusals. A suite or a job of GitHub Actions' is [another matter](actions.md#re-running).

## Check runs over REST

Use the [base world's CI App](base-world.md) to report a check on a pull request's head. A commit status can come from a user; a check run belongs to an App. Only an installation with `checks:write` can create one, and only the same App can update it.

1. Look up existing runs with `GET /repos/{owner}/{repo}/commits/{ref}/check-runs`. Filter by `check_name` and `app_id` so another App's identically named run doesn't count. Percent-encode slashes in a ref (for example `feature%2Fbuild`). Use `status` to narrow the lifecycle state and `filter=all` to include earlier attempts instead of just the latest.
2. If there is no run, `POST /repos/{owner}/{repo}/check-runs` with `name`, `head_sha` and `status`. The first run creates its App's implicit suite for that commit. A new head needs a new run.
3. Update the run with `PATCH /repos/{owner}/{repo}/check-runs/{id}`. A conclusion completes it; completing it requires a conclusion. When sending `output`, include `summary` even if it is the empty string (as in the pinned in-progress example). Each request can append up to 50 annotations in `output.annotations`. Don't resend earlier batches. The twin returns `501` before writing if it can't build an annotation's `blob_href` because its path isn't a file at the head commit. An explicitly empty `check_name=` filter is also unmodelled.
4. Read it back with `GET /repos/{owner}/{repo}/check-runs/{id}`, its annotations at the same path plus `/annotations`, or its peers at `GET /repos/{owner}/{repo}/check-suites/{suite_id}/check-runs`.

Both REST versions read the same `check_run_created` and `check_run_updated` history. An unfinished run, but for a job of Actions', reads as completed with conclusion `stale` after 14 days on the simulated clock; reading it doesn't append an event. The twin refuses to model eviction at the 1000-runs-per-name limit. See [the domain model](domain-checks.md) for IDs, permissions and open questions.

## Commit statuses

**The event.** `status_posted` (repo, sha, state, context, description, target URL) lives in `prdomain` ([events_status.go](../internal/eventlog/prdomain/events_status.go)), not a checks domain of its own, because it needs the repository's git store to know the SHA is a commit of it. It records the cause only: the combined state and the latest status per context are computed by the projection ([apply_status.go](../internal/projection/prproj/apply_status.go), `prproj.Combine`). Its check: a user needs write on the repository; an App's bot needs its installation's `statuses` at write (its other permissions don't count); the state is one of `error`, `failure`, `pending`, `success`; the context is not empty; the SHA is a commit of the repository; at most 1000 statuses per SHA and context, contexts compared ignoring case (`ErrStatusLimit`). A status doesn't bump a pull request's `updatedAt` (C9). The story builder posts one with `w.Repo("acme/api").Status(sha, "ci/build").By("alice").Pending()`. The base world has three on `acme/api#3`'s head (`rework-config`), by Bob: `ci/build` pending then success, `ci/lint` failure.

**REST** ([service_status.go](../internal/github/rest/service_status.go)), both API versions:

| Operation | Behaviour |
| --- | --- |
| `POST /repos/{o}/{r}/statuses/{sha}` (`repos/create-commit-status`) | 201 with the status and `Location: …/statuses/{sha}`. `context` defaults to `default`. Needs `repo:status` (or `repo`) on a classic token, `statuses=write` on an installation. A user without push: 404 on a private repository; on a public one GitHub's wording isn't known, so a named 501. Archived: 403. An unknown SHA: 422 `No commit found for SHA: x`. A branch name or abbreviated SHA in the path: 501 (C8). The 1001st status of a context: 422 `Validation Failed` with a `custom` error on `context`. A body the description refuses (an unknown state): 501, as elsewhere. |
| `GET /repos/{o}/{r}/commits/{ref}/statuses` (`repos/list-commit-statuses-for-ref`) | Every status of the commit, newest first, by ID; `ref` a SHA, branch or tag; paged with `Link`. |
| `GET /repos/{o}/{r}/commits/{ref}/status` (`repos/get-combined-status-for-ref`) | `state`: `failure` if any latest status is `error` or `failure`, else `pending` if any is pending or there are none, else `success`. `statuses`: the latest of each context, newest first (C10), as `simple-commit-status` (no `creator`), paged by `per_page`/`page` with no `Link` (the description declares none). `total_count` counts contexts. `repository` is the minimal repository; `commit_url` and `url` are API URLs. |

A status's fields: `id` its event's sequence; `node_id` `SC_` in the repository (C11); `url` the commit's statuses; `avatar_url` its creator's (an App's avatar for its bot); `created_at` = `updated_at`, as statuses never change; `creator` the simple user. `required` (on combined entries) is described under [required checks](#required-checks).

**GraphQL** ([resolver_commit_status.go](../internal/github/graphql/resolver_commit_status.go)):

- `Commit.status`: null for a commit with no status (C3); else a `Status` with `id` (`S_`, keyed by the repository and SHA, C11), `state` (as REST's combined state, upper case), `contexts` (the latest per context, REST's combined order) and `context(name:)` (ignoring case; null if none), and `commit`.
- `StatusContext`: `id`, `state`, `context`, `description`, `targetUrl`, `avatarUrl(size:)` (with the size, default 40), `creator`, `createdAt`, `updatedAt`, `commit`.
- Not implemented: `Status.combinedContexts` (the rollup's connection), and `node(id:)` for `SC_` and `S_` IDs.
- An installation token needs `statuses` read for `Commit.status` and to see a `Status` or `StatusContext`, as REST's reads.

**Agreement.** The `commit statuses` entity compares REST's combined statuses with `Status.contexts`, and `commit combined status` its state, SHA and count with `Commit.status`, declaring that GraphQL's is null where REST's is pending with none. Both are in the `pulls` shard. The newest-first list has no GraphQL counterpart.

**Workflow.** `TestConsumerGatesOnCommitStatus` ([status_workflow_test.go](../internal/server/status_workflow_test.go)): a CI posts pending on two contexts, then success and failure, then reruns the failure; a gate reads REST's combined state and history and GraphQL's `Commit.status`, which agree.

**For card 147 to capture:** every body shape above (a status, the combined status and its `url`, `avatar_url` for a user and an App); the `X-Accepted-OAuth-Scopes` of the three operations; a read-only user's refusal on a public repository and its wording; the 1001st status's error; an unknown, an abbreviated SHA and a branch name in `POST /statuses/{sha}` (C8); whether the combined status sends `Link`; the combined order (C10); `Commit.status` for a commit with none (C3); the `SC_` and `S_` prefixes (C11); `avatarUrl`'s URL with its default size.
