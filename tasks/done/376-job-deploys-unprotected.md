# 376: A job that deploys to an unprotected environment

Depends on: 371, 374

## Goal

A workflow whose job names an environment runs on the twin: the job has a deployment and the deployment its statuses, as a deploy by Actions has on GitHub, where the environment has no protection.

## Context

The first slice of [a job's environment](../../docs/domain-deployments.md#a-jobs-environment). Until now any file with `environment:` wasn't started (`unplanned-environment`), which kept the most common deploy workflow off the twin. Nothing is captured; the owner confirmed building on what the documentation and public repositories show, as believed, with the capture that would settle it first on the list.

## In scope

- `environment` in a planned job, from the file (the name worked out, a `url` that is an expression kept for the runner, `deployment: false`).
- The deployment and its statuses as events the twin makes, by who asked for the run; the later success that leaves it inactive.
- What a reader sees of such a deployment's statuses.
- The webhooks' `workflow`, `workflow_run` and `check_run`.
- `github-runner` saying what the environment's url came to.

## Out of scope

An environment with a protection (reviewers, a wait timer, a policy of refs): the run isn't started, by name. A check run's `deployment` over REST and GraphQL.

## Done when

- [x] `TestConsumerDeploysByAWorkflow` passes and is a contract; `TestJobDeploys` (prdomain) has each rule.
- [x] The doc says what is believed, which alternative wasn't chosen and what a capture would change.
- [x] `mise run verify` passes.

## Outcome

A job with an `environment` is planned and run. As the twin queues the job it makes the job's deployment, by who asked for the run's attempt (a person or a bot, whatever they may do themselves), and a status as a runner starts the job (`in_progress`) and as it ends (`success`, `failure`, or `error` for one cancelled or out of time). A later job's success to the same environment leaves it `inactive`, by who made it and with its own job's page, as was observed. Rules and sources: [the doc](../../docs/domain-deployments.md#a-jobs-environment).

- **The hypothesis (DP17)**: of such a deployment only the latest status is shown, which is what eight deployments on public repositories had. The log keeps each status as its own event, so if a capture shows the history the hiding rule goes and no log changes; if it shows one row rewritten, statuses' IDs change. The alternative and the capture are in the doc and at the top of `tasks/backlog/capture-deployments.md`. `in_progress` while the job runs is from the documentation alone: nobody was looking while one ran.
- **The engine**: a run's next step may now be by another actor than Actions' bot (`checkSuite.nextBy`), a deployment's step comes before all else of its run, and a run isn't over until its last job's status is made (`checkState.runChanged`, `deploying` in `actions_environment.go`). Nothing else of `actions_plan.go` changed but the new member of a planned job.
- **`unplanned-environment` is gone**: nothing of an environment is unplannable. The tests and docs that used it as their example of a file the twin can't start use a group of runners (`unplanned-group`).
- **A `url` that is an expression** (`${{ steps.deployment.outputs.page_url }}`, the usual one) is kept for the runner: `check_run_updated` has `environment_url`, which `github-runner` works out and sends as the job ends. Without it the statuses have no URL.
- **Refused by name**: a run with a job whose environment has a protection as the run is requested (`run-refused`; a protection added after that is not looked at, until the next cards); a job's deployment made by anybody but the twin.
- **Not served yet**: a check run's `deployment`, `CheckRun.deployment`, `performed_via_github_app`.

The card doesn't change what the agreement suite selects.

**Next**: the protected path (cards 2 to 5 of `tasks/backlog/job-environment-cards.md`).
