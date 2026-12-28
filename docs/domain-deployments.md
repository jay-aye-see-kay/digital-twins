# GitHub deployments domain

> What the twin models of GitHub's deployments, their statuses and environments, and of a workflow job that deploys to one: the causes as events and who may cause them, what a deployment verifies of its commit, how a success makes earlier deployments inactive, the state GraphQL derives, an environment's protections and which plan has them, REST against GraphQL, webhooks, what is refused by name, and the open questions.

## How to read this

**Nothing here is captured**: no recording has a deployment. Every rule is **believed** ([the labels](labels.md)), and says what it rests on:

- **D**: GitHub's pinned specs in `specs/github/`, the REST description and the GraphQL schema with its descriptions.
- **P**: a page of GitHub's documentation, read 2026-12-28 ([sources](#sources)).
- **R**: reported, what people quote of GitHub's answers in public issues and pull requests ([sources](#sources)). It supports a rule and never proves it.
- **O**: observed, on [public repositories](public-ci.md#deployments-and-environments), by hand on 2026-12-28. The same.
- **(twin)**: the twin's own choice.

What nothing settles is an open question, **DP*n***, [listed at the end](#open-questions): the twin refuses it by name, or does what its row says. The scope, operation by operation, is with [milestone 9](milestones-scope.md#milestone-9-actions), until the domain has a milestone of its own.

## The model

```mermaid
erDiagram
    REPOSITORY ||--o{ DEPLOYMENT : has
    COMMIT ||--o{ DEPLOYMENT : "is deployed by"
    DEPLOYMENT ||--o{ DEPLOYMENT_STATUS : "has, a history"
    DEPLOYMENT }o--|| ENVIRONMENT : "to, by name"
```

A **deployment** is a request to deploy a commit to an environment: the ref it was asked by, the commit that ref named then, a task, an environment's name, a description, a payload, and whether the environment is transient or production. A **deployment status** is what a deployment system then says of it: a state, a description, a log URL and an environment URL. Statuses are immutable, and the newest is the deployment's.

Nothing names a deployment system. Anyone with the right makes a deployment and reports on it the same way: a person, an App, or (later) a job of a workflow.

An **environment** is where deployments go, by name, and what protects it: [below](#environments).

### Causes

| Event | Actor | What it says |
| --- | --- | --- |
| `deployment_created` (`ref`, `sha`, `task`, `environment`, `description`, `payload`, `transient_environment`, `production_environment`, `required_contexts`, `auto_merge`) | A user with write, or an App with `deployments: write` | Deploy this commit there. `required_contexts` and `auto_merge` are what the request asked GitHub to check first, and are kept so that a seed is refused as an API call is |
| `deployment_status_created` (`deployment`, `state`, `description`, `environment`, `environment_url`, `log_url`, `target_url`, `auto_inactive`) | The same | How it goes |
| the same, `state: inactive` | Who posted the success, made by the twin | [An earlier deployment made inactive](#inactive-deployments) |
| `deployment_deleted` (`deployment`) | A user with write, or an App with `deployments: write` | Gone, with its statuses |

- **IDs** are the event's sequence, for a deployment and for a status. Node IDs are `DE_` (O) and `DES_` with `[0, repository, id]` (DP9).
- **`ref` is what the request named, and `sha` the commit that was then** (D: "The SHA recorded at creation time"). A branch that moves on leaves the deployment where it was.
- **Who may write**: "Users with push access can create deployment statuses" (D), taken for the three writes; an App needs Deployments at write, whatever its role (P). A reader who writes is 404 on a private repository, and on a public one refused by name (DP10), as [a status's](checks.md) is.
- **Defaults** (D, the create bodies): task `deploy`, environment `production`, description `""`, `transient_environment` false, `production_environment` "true when environment is production and false otherwise", `auto_merge` true, `auto_inactive` true. An explicit `description: null` is null.
- **A status's `environment`** renames the deployment's from then on: "If not defined, the environment of the previous status on the deployment will be used, if it exists. Otherwise, the environment of the deployment will be used" (D). `original_environment` stays.
- **`log_url` is also `target_url`** ("Setting log_url will automatically set target_url to the same value", D), and a `target_url` given alone is the log URL too (believed).
- **A status moves its deployment's `updated_at`** (O). It moves nothing else: a deployment is a commit's, and bumps no pull request, issue or repository (believed, as a status).
- **A description over 140 characters**, an empty task or environment, a ref named with `refs/`, `heads/` or `tags/` before it, and an abbreviated SHA are refused by name: what GitHub answers isn't known.

### Required contexts

"By default, commit statuses for every submitted context must be in a success state. The `required_contexts` parameter allows you to specify a subset of contexts that must be success" (D). The twin's rule, in `deploymentContexts` of [`events_deployment.go`](../internal/eventlog/prdomain/events_deployment.go):

- **A commit's contexts** are the latest status of each context and each check run, a job of a workflow run among them (R: a deployment made by a job that is still running is refused, in four repositories). A status has its own state. A check run reads `pending` until it is over, then `success` if it passed, was skipped or is neutral, else `failure` (believed, as [required checks](domain-checks.md) read them; R has only `pending` and `success`). A run that a later attempt or a later run of its workflow replaced isn't one.
- **With `required_contexts` left out**, every context must be `success`. A commit with none is deployed (D: "If you do not require any contexts or create any commit statuses, the deployment will always succeed").
- **With `[]`**, nothing is verified (D).
- **With names**, each named context must be `success`, matched ignoring case as statuses are. One the commit doesn't have is refused by name (DP3).
- **The refusal** is 409 `Conflict: Commit status checks failed for <ref>.` with one error, `{"contexts": [{"context", "state"}, …], "resource": "Deployment", "field": "required_contexts", "code": "invalid"}`, listing every context of the commit, the successful ones too (R, two bodies quoted in full). They are in order of name (twin).
- **Over GraphQL** the same refusal is NOT_IMPLEMENTED: its words there aren't known.

### Auto-merge

`auto_merge` "is used to ensure that the requested ref is not behind the repository's default branch. If the ref is behind the default branch for the repository, we will attempt to merge it for you" (D): a 202 `Auto-merged <default> into <ref> on deployment.` and no deployment, or a 409 for a conflict. **The twin makes no such merge.** A deployment of a commit that doesn't have the default branch's tip in its history, with `auto_merge` true or left out, is refused by name, before the contexts are looked at (R: the merge's 409 came first). `"auto_merge": false` deploys it. The merge commit's message, and what a SHA or a tag is merged into (R: `Conflict merging main into <sha>.`), aren't documented (DP1).

### Inactive deployments

"When you set the state of a deployment to success, then all prior non-transient, non-production environment deployments in the same repository with the same environment name will become inactive. To avoid this, you can set auto_inactive to false when creating the deployment status" (P), and `auto_inactive` "adds a new inactive status … An inactive status is only added to deployments that had a success state" (D).

So a `success` with `auto_inactive` true or left out brings on, for each earlier deployment of the repository whose environment is the same now, that is neither transient nor production and whose latest status is `success`, a status `inactive`. Each is [an event the twin makes](event-log.md#an-event-the-twin-makes), by who posted the success, in the same second, oldest deployment first, with the description `""`. It is a status like any other: it has an ID, it is listed, and it is [announced](#webhooks).

A production deployment is never made inactive this way, as the documentation says (R agrees: a repository whose 89 Pages deployments all stayed `success`). GitHub's own page of a repository's deployments shows one active deployment for an environment, which is another rule or another view (DP2).

### Deleting

"If the repository only has one deployment, you can delete the deployment regardless of its status. If the repository has more than one deployment, you can only delete inactive deployments … Mark the active deployment as inactive by adding any non-successful deployment status" (D). So **active** is a latest status of `success`, and any other status makes a deployment deletable.

- The only deployment of its repository is deleted, whatever its state.
- An active one among several is 422 `Validation Failed` with the one error `We cannot delete an active deployment unless it is the only deployment in a given environment.` (R; a list of strings, as the description's `validation-error-simple`).
- **Refused by name**: one that has no status at all and isn't the only one (DP4), and an active one that is the only one of its environment and not of its repository, where the message and the documentation disagree (DP5).

### Derived state

GraphQL's `Deployment.state` (D, the enum's descriptions; the mapping believed):

| State | When |
| --- | --- |
| `ACTIVE` | The latest status is `success` ("The deployment is currently active") |
| `INACTIVE`, `DESTROYED` | It is `inactive`; `DESTROYED` for a transient environment ("An inactive transient deployment") |
| `ERROR`, `FAILURE`, `IN_PROGRESS`, `QUEUED` | It is that |
| `PENDING` | It is `pending`, or there is none |
| `ABANDONED` | `PENDING` for 30 minutes since the deployment last changed ("The pending deployment was not updated after 30 minutes"). A visibility rule of the read: nothing is recorded |
| `SUCCESS`, `WAITING` | Never: what tells `SUCCESS` from `ACTIVE` isn't said (DP6), and `WAITING` is a job's that waits for its environment |

REST has no state of a deployment.

## Environments

An environment is a repository's, and has a name, a wait timer, reviewers, and a policy for which refs may deploy to it. Nothing reads the protections yet: [a job whose environment has one](#with-a-protection-the-design) isn't run.

| Event | Actor | What it says |
| --- | --- | --- |
| `environment_configured` (`name`, `wait_timer`, `prevent_self_review`, `reviewers`, `deployment_branch_policy`) | An administrator, or an App with `administration: write` | Make it, or say anew all that protects it |
| `environment_deleted` (`name`) | The same | Gone, with its protections and name patterns |
| `deployment_branch_policy_created` (`environment`, `name`, `type`), `_updated` (`policy`, `name`), `_deleted` (`policy`) | The same | A name pattern of an environment whose policy is `custom_branch_policies` |

- **A deployment makes its environment** if the repository has none of the name, and so does a status that renames a deployment's (believed: P says it of a workflow's job, "Running a workflow that references an environment that does not exist will create an environment with the referenced name"). Such an environment has no protection. It is no event: its ID is the first child of the deployment's event.
- **Names** "are not case sensitive", and at most 255 characters (P). An environment keeps the case it was made with; a deployment keeps the case it was asked with.
- **`PUT` says it all anew** (believed, DP13): what the body leaves out the environment no longer has. 200 whether it made the environment or not (D has no 201).
- **Reviewers**: "up to six users or teams … must have at least read access to the repository" (D). Told by login and slug in the event, by ID over REST.
- **The wait timer** is 0 to 43,200 minutes (D). **The policy** is every ref (`null`), `protected_branches` or `custom_branch_policies`, never both (D).
- **Name patterns** are of branches unless told `tag` (D). Adding one to an environment whose policy isn't `custom_branch_policies` is 404 (D). They go with that policy when it changes (twin, DP14).
- **Deleting an environment** "will delete all secrets and protection rules associated with the environment" (P). Its deployments stay (believed), and a later deployment to the name makes a new one.
- **`protection_rules`** lists a `wait_timer`, the `required_reviewers` and a `branch_policy`, in that order, each only if the environment has it (believed, from D's example; O for one with none, and for the keys of a `required_reviewers`). A rule's ID is new each time the environment is said anew (twin). **The list** is by name (O).
- **Node IDs**: `EN_` and a rule's `GA_` (O), a name pattern's `GBP_` (DP16).
- **Who reads**: "Anyone with read access to the repository" (D); an App needs Actions at read, but for a public repository (P). **Who writes**: Administration at write (P), a repository's administrator.
- **Plans** (P, "Deployments and environments"), for a private repository of an organisation: required reviewers and wait timers on Enterprise alone; deployment branches on Team and Enterprise. A public repository has them all. Refused by name: what a plan doesn't have (GitHub's answer isn't known), any environment of a private repository on Free, a user's private repository, and an organisation whose plan was never told (DP15).
- **Refused by name**, as GitHub's 422s aren't recorded: a reviewer who can't read the repository, more than six, the same policy twice or neither, a wait out of range, a name pattern the environment has already (GitHub's 303), `prevent_self_review` with no reviewer, a team among the reviewers that the viewer can't see, and a write by someone who sees a public repository and doesn't administer it.
- **Over GraphQL**: `Repository.environment(name:)` and `environments(names:, orderBy:)`, by name as REST's list; `Environment` (`id`, `databaseId`, `name`, `protectionRules`, and `latestCompletedDeployment`, "the latest completed deployment with status success, failure, or error", D); a rule's `databaseId`, `type`, `reviewers`, and `preventSelfReview`, which is null but on the reviewers' rule (believed); `node(id:)`. `createEnvironment` makes one with no protection, or answers the one there is ("The new or existing environment", D); `updateEnvironment` changes what it names of the wait timer, the reviewers and self-review and keeps the rest, the branch policy too, which GraphQL can't set; `deleteEnvironment`. Refused by name: pinning (`isPinned`, `pinnedPosition`, `pinnedEnvironments`, `pinEnvironment`, `reorderEnvironment`, a `pinnedEnvironmentFilter`), a rule's `timeout`, which only a wait timer's is known of, and what the domain refuses.
- **Not served**: `can_admins_bypass`, which GitHub sends and the pinned description hasn't (O), custom protection rules (an App's), and environment secrets and variables.

## A job's environment

A job of a workflow that names an `environment` deploys to it: the job has a deployment, and the deployment a status as the job goes. **Built for an environment with no protection**; one that has reviewers, a wait timer or a policy of refs is [designed below](#with-a-protection-the-design) and refused by name: its run isn't started (`run-refused`).

| Event | Actor | What it says |
| --- | --- | --- |
| `workflow_run_requested`, a job's `environment` (`name`, `url` or `url_expr`, `no_deployment`) | Who triggered it | The job deploys there. The name is the file's, worked out; a `url` that is an expression is kept as the file has it, for the job's runner |
| `deployment_created` with `job` | Who asked for the run's attempt, made by the twin | The job's deployment, as the job is queued |
| `deployment_status_created` | The same, made by the twin | `in_progress` as the job starts on a runner, and its end |
| `check_run_updated` with `environment_url` | `github-actions[bot]`: the job's runner | What a `url` that is an expression came to, by the report that ends the job at the latest |

- **The deployment** (O, of [public repositories](public-ci.md#deployments-and-environments)): made in the second its job is; `ref` the run's branch, `sha` its commit, `task` `deploy`, no description, the payload `{}`, never production, though the environment is named `production`. It is by who asked for the run's attempt, a person or a bot, whatever they may do themselves: nobody else makes a job's. An environment that isn't there is made ([as any deployment's](#environments); P).
- **Its statuses** have the description `""` and the job's page as `log_url`, `https://github.com/{owner}/{repo}/actions/runs/{run}/job/{job}` (O), and `environment_url` the file's `url` (P: "the `environment_url` property set to the URL for environment (if specified in the workflow)"). A `url` that is an expression can read what the job's steps say, which only its runner knows: [`github-runner`](actions-runner.md#the-runner) works it out and says so as the job ends, and a harness that plays the runner may (`environment_url`). Until someone does, the statuses have none (twin).
- **Which statuses, and when** is **believed**, the hypothesis that fits what was seen (DP17):

  | The job | Its deployment's status |
  | --- | --- |
  | Is queued | None yet |
  | Starts on a runner | `in_progress` (P: "the state property set to the status of the job"; not seen, as nobody was looking while one ran) |
  | Succeeds, fails | `success`, `failure` (O) |
  | Is cancelled, or runs out of time | `error` (O, once, of a job six hours old) |
  | Ends without ever starting | None: the deployment has no status |
  | A later job's deployment to the environment succeeds | `inactive`, [as any](#inactive-deployments), by who made this deployment and with this job's page (O) |

- **Only the latest status is shown** of a job's deployment to an environment that had no protection when it was made: what every such deployment seen had (O, eight of them: its end alone, or `inactive` alone). The log has every status as an event of its own, and the lists, `GET` by ID, GraphQL and `latestStatus` show the last. **The alternative not chosen**: that GitHub keeps one status row and rewrites it. A reader couldn't tell the two apart but by a status's ID and `created_at`, which here are each status's own. If a capture shows the history, the rule that hides it goes and no log changes; if it shows one row rewritten, the statuses' IDs change, and so the logs that name them.
- **`deployment: false`** makes no deployment (P). A job that is skipped has none, nor one that a re-run copies; a job that is run again has a new one.
- **Webhooks**: `deployment` and `deployment_status` as for any, with the run as `workflow_run`, its workflow as `workflow`, and for a status the job as `check_run`, each as its own event has it.
- **Not served yet**: a check run's `deployment` over REST, `CheckRun.deployment`, and `performed_via_github_app`, which is GitHub Actions for these (O).

### With a protection: the design

**Not built.** Its rules are **I**, inferred, but where a source is named. The cards are [in the backlog](../tasks/backlog/job-environment-cards.md).

**Causes.** One new event beside those above:

| Event | Actor | What it says |
| --- | --- | --- |
| `deployments_reviewed` (`run`, `environments`, `state`: `approved` or `rejected`, `comment`) | A reviewer of each environment named | REST's `actions/review-pending-deployments-for-run`, GraphQL's `approveDeployments` and `rejectDeployments` |
| `check_run_created`, `check_run_updated` with `status: waiting` or `queued`, or a failure | `github-actions[bot]`, made by the twin | The job waits, is let go, or is refused |
| `deployment_status_created` with `state` `waiting` or `queued` | Who asked for the run's attempt, made by the twin | The deployment's statuses while the job waits and once it is let go |

**Derived state**, in `actions_plan.go` beside the rest, so that the domain and the projection ask one function:

- **As a job would be queued** (`queueing`), its environment is looked at first. An environment that isn't there is made, as [a deployment makes one](#environments) (P: "Running a workflow that references an environment that does not exist will create an environment with the referenced name").
- **The ref.** With `protected_branches` the run's branch must have a protection rule; with `custom_branch_policies` its ref must match a name pattern of its kind, "matched against the `GITHUB_REF` of the workflow run", with `File.fnmatch` as branch protection's patterns are (P). A job whose ref may not deploy is completed as it is made, `failure`, on no runner, with nothing deployed. Its annotation's words aren't known, so the job has none (DP18).
- **Waiting.** With reviewers or a wait timer the job is made `waiting`, a status a check run of Actions already has. The run then reads `waiting` where it would read `queued` or `pending` and nothing runs (D has the status; its place among the others is I). `workflow_job` `waiting` is sent ([Actions' table](actions.md#webhooks) says "never" until then).
- **The deployment** is made with the job, when it is queued or waits: its `ref` the run's branch, its `sha` the run's commit, `task` `deploy`, no description, the payload `{}`, never production, though the environment is named `production` (O). P: "When a workflow job that references an environment runs, it creates a deployment object … As the workflow progresses, it also creates deployment status objects with … the `environment_url` property set to the URL for environment (if specified in the workflow), and the `state` property set to the status of the job". What was observed of the statuses differs by the environment, and is all of other people's runs:

  | The environment has | The deployment's statuses, oldest first (O) |
  | --- | --- |
  | Reviewers | `waiting`, `waiting` (the same second), then `queued` and `in_progress` once approved, then `success` |
  | A branch policy alone | `waiting` and `queued` (the same second), `in_progress`, then its end, `failure` seen |
  | No protection | One status alone: its end (`failure`, `error`), or `inactive` once a later deployment to the environment has ended. No `queued`, no `in_progress`, and no `success` was seen beside an `inactive` |

  Each has the job's page as its `log_url` and the description `""`. The deployment and its statuses are by who triggered the run, the deployment `performed_via_github_app` GitHub Actions (O), so the events are theirs, made by the twin as a run's request is. The third row is [what is built](#a-jobs-environment), on a hypothesis.

- **Being let go.** A waiting job is queued once every protection has passed: one approval ("Only one of the required reviewers needs to approve the job for it to proceed", D), and the timer, which counts from when the job began to wait ("after the job is initially triggered", D). The timer is a [deadline](event-log.md#a-deadline) of the log, as a job's time limit is, so a harness moves the clock to it. A rejection completes the job, `failure` (P: "If a job is rejected, the workflow will fail").
- **Who may review**: a reviewer of the environment, a user, a member of a team or an App's bot (O), who can read the repository; not who triggered the run where `prevent_self_review` is on (P); an administrator's bypass isn't modelled, nor `can_admins_bypass`. One review names several environments, each of which must wait in that run.
- **What ends a wait otherwise**: a cancelled run cancels the job, as a queued one's; an environment deleted fails it (P: "Any jobs currently waiting because of protection rules from the deleted environment will automatically fail"); and GitHub fails one that nobody approves in 30 days (M: read up before it is built).
- **A re-run** makes a new job, which waits anew and gets a deployment of its own.
- **Concurrency.** A job that is `pending` for its group isn't waiting yet: the environment is looked at when its turn comes (I).

**Reading it.**

|  | REST | GraphQL |
| --- | --- | --- |
| What waits | `actions/get-pending-deployments-for-run`: per environment, its wait timer and when that began, its reviewers, and `current_user_can_approve` | `WorkflowRun.pendingDeploymentRequests`, `CheckRun.pendingDeploymentRequest` |
| The reviews | `actions/get-reviews-for-run` | `WorkflowRun.deploymentReviews` |
| A job's deployment | `deployment` of a check run, which REST's check run has and the twin leaves out today | `CheckRun.deployment` |

**Webhooks**: `deployment_review` (`requested` as a job begins to wait for reviewers, `approved`, `rejected`), and `deployment` and `deployment_status` with their `workflow` and `workflow_run`, which are null for an API's. `deployment_protection_rule` is a custom rule's, an App's, and stays unbuilt.

**Refused by name until then, and after**: custom protection rules; an environment's secrets and variables (a job's `secrets` and `vars` aren't the twin's to hold); `actions/review-custom-gates-for-run`.

## Reading it

|  | REST | GraphQL |
| --- | --- | --- |
| A repository's deployments | `repos/list-deployments`, newest first (O), by `sha`, `ref`, `task`, `environment`, each matched whole | `Repository.deployments(environments:, orderBy:)`, oldest first unless asked (D) |
| A commit's | the same, `?sha=` | `Commit.deployments` |
| One | `repos/get-deployment` | `node(id:)` |
| Its statuses | `repos/list-deployment-statuses`, newest first (O), `repos/get-deployment-status` | `Deployment.statuses`, oldest first (believed: it takes no order), `latestStatus`, `node(id:)` |

- **`payload`** is the request's: an object, or a string as it was sent (believed). A deployment made without one has `{}` (D, the example). GraphQL's is JSON text, and a string payload's is the string.
- **`Deployment.ref`** is the branch or tag the deployment was made by, "if the deployment was created by ref" (D): null for one made by a SHA, and for a ref since deleted (believed). REST's `ref` is always what the request named.
- **`environment` and `latestEnvironment`** are both the latest status's (D says the same of each).
- **Empty strings**: a status made without a description or a URL has `""` over REST, the bodies' defaults (D). GraphQL's `environmentUrl` and `logUrl` are then null (believed: they are `URI`s).
- **`performed_via_github_app`** isn't served.
- **Visibility** is the repository's. A private one needs a classic token's `repo` or `repo_deployment` (D, of the writes), and an App Deployments at read, which a public one doesn't (P).
- **Mutations**: `createDeployment` (of a `refId`, so always a branch or a tag; its payload is JSON text of an object, `"{}"` unless told), `createDeploymentStatus` (`WAITING` refused by name) and `deleteDeployment`. A reader is FORBIDDEN, an ID that names nothing NOT_FOUND, and deleting an active deployment UNPROCESSABLE with REST's words (inferred). `CreateDeploymentPayload.autoMerged` is false.

## Webhooks

| Webhook event | Action | Cause |
| --- | --- | --- |
| `deployment` | `created` | `deployment_created` |
| `deployment_status` | `created` | `deployment_status_created`, whatever the state, the twin's own `inactive` ones too (believed, DP7) |

Both need Deployments at read (P). The payload has the deployment as REST's `GET` has it, and for a status the status; `workflow` and `workflow_run` are null, as no workflow made it. A status's `environment_url` and `log_url` are left out where it was made without one: the webhook's schema takes a URI alone (DP8). A deletion has no event (P).

**The events feed** has none of this: GitHub's list of event types has no deployment (P).

**Workflows** that are `on: deployment` or `on: deployment_status` aren't started, and nothing lists them as not started: [Actions' other events](actions.md#other-events) still counts both among the events the twin hasn't got. A [backlog idea](../tasks/backlog/deployment-workflow-triggers.md).

## Later

- **A job whose `environment` has a protection**: [designed above](#with-a-protection-the-design), not built.
- **Custom protection rules**, an App's (`deployments/protection-rules`), **environment secrets and variables**, and `can_admins_bypass`.
- **On a pull request**: `DeployedEvent` and `DeploymentEnvironmentChangedEvent` in its timeline, and `CheckRun.deployment`.
- **Required deployments** of a branch's rule or a ruleset.

## Open questions

Each does what the last column says until a [capture](../tasks/backlog/capture-deployments.md) settles it.

|  | Question | Until then |
| --- | --- | --- |
| DP1 | What does `auto_merge` do: the merge commit's message and author, a fast-forward, a SHA or a tag that is behind, and the 409's words for a conflict? | A deployment that would need a merge is refused by name |
| DP2 | Is a production deployment's earlier success left as it is, as the documentation says, when a later one succeeds? | Yes |
| DP3 | What answers a required context that the commit doesn't have ("or to specify contexts that have not yet been submitted")? | Refused by name |
| DP4 | May a deployment with no status be deleted while there are others? | Refused by name |
| DP5 | Is the deletion rule by repository (the documentation) or by environment (the message)? | Where they differ, refused by name |
| DP6 | When does `Deployment.state` read `SUCCESS` and not `ACTIVE`? And is `ABANDONED` counted from the last status? | `ACTIVE`; yes |
| DP7 | Is the `inactive` status that a success brings on announced as `deployment_status`, and whose is it? | Announced; who posted the success |
| DP8 | Does a `deployment_status` payload have `""` or nothing for a URL the status hasn't got? | Nothing |
| DP9 | The node ID prefix of a status (a deployment's is `DE_`, O) | `DES_` |
| DP10 | What answers a reader who writes a deployment on a public repository, a description over 140 characters, an empty task or environment, a ref with its prefix and an abbreviated SHA? | Refused by name |
| DP11 | Which states of a check run does a deployment read as failed, and with what word in the 409? | Every conclusion but success, skipped and neutral is `failure` |
| DP12 | Is a deployment's description `""` or null when the request names none? | `""`, the body's default |
| DP13 | Does `PUT` of an environment keep what its body leaves out? | No: it says the environment anew |
| DP14 | What becomes of an environment's name patterns when its policy is no longer `custom_branch_policies`? | They go |
| DP15 | What answers a protection the plan doesn't have, and has a private repository on Free environments at all? | Refused by name |
| DP16 | The node ID prefix of a name pattern (an environment's is `EN_` and a rule's `GA_`, O); and is a rule's ID kept when the environment is said anew? | `GBP_`; no |
| DP17 | What statuses has the deployment of a job whose environment has no protection, while it runs and after: one that is replaced, or a history that is removed when it is made inactive? Why has one that waits for reviewers `waiting` twice? ([seen](public-ci.md#deployments-and-environments)) | A job's deployment shows its latest status alone, and has `in_progress` while it runs ([a job's environment](#a-jobs-environment)) |
| DP18 | What a job says, and whether it is `failure`, when its ref may not deploy; and what a rejection leaves as the deployment's last status | To be settled before it is built |

## Sources

- **D**, for environments: `repos/create-or-update-environment`, the schema `environment` and its example, and the five operations of `deployments/branch-policies`.
- **D**: `repos/create-deployment`, `repos/delete-deployment`, `repos/create-deployment-status` and the schemas `deployment` and `deployment-status` of the pinned REST description; `Deployment`, `DeploymentStatus`, `DeploymentState` and the three mutations' inputs of the pinned GraphQL schema.
- **P**, read 2026-12-28: [deployments](https://docs.github.com/en/rest/deployments/deployments) ("Inactive deployments", each operation's "fine-grained access tokens"), [deployment statuses](https://docs.github.com/en/rest/deployments/statuses), [environments](https://docs.github.com/en/rest/deployments/environments), [deployment branch policies](https://docs.github.com/en/rest/deployments/branch-policies), [deployments and environments](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments) (the plans), [managing environments](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments) (names, a job's deployment), [reviewing deployments](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/review-deployments), [webhook events and payloads](https://docs.github.com/en/webhooks/webhook-events-and-payloads#deployment), [GitHub event types](https://docs.github.com/en/rest/using-the-rest-api/github-event-types).
- **R**, found by GitHub's issue search on 2026-12-28:
  - The 409's body in full: [drevops/vortex#1903](https://github.com/drevops/vortex/issues/1903) (seven contexts, one `pending`), [Princeton-CDH/cdh-ansible#25](https://github.com/Princeton-CDH/cdh-ansible/issues/25).
  - A running job of the same commit refuses a deployment: [joyntshops/foundry-demo#39](https://github.com/joyntshops/foundry-demo/pull/39), [developerz-ai/wurk#647](https://github.com/developerz-ai/wurk/pull/647), [mitodl/ol-concourse#149](https://github.com/mitodl/ol-concourse/pull/149), [tejus3131/orbit#45](https://github.com/tejus3131/orbit/pull/45), which also has the merge's 409 coming first, for a SHA.
  - `Conflict merging develop into refs/heads/master.`: [chrnorm/deployment-action#1](https://github.com/chrnorm/deployment-action/issues/1).
  - The 422 of a deletion, and Pages deployments that all stay `success`: [rolecraft-sh/rolecraft#444](https://github.com/rolecraft-sh/rolecraft/pull/444).
