# A job's environment: the cards

The design is in [docs/domain-deployments.md](../../docs/domain-deployments.md#a-jobs-environment-the-design). It touches the Actions run engine (`prdomain/actions_plan.go`, `actions_concurrency.go`'s `queueing` and `letting`, `actions_limits.go`'s deadlines) and the planner (`workflowplan/plan.go`, which refuses `environment` as `unplanned-environment`), so it is to be built with whoever has those in hand. In order, each a card:

1. **Settle what is left of DP17 and DP18**, by reading: card 373 looked at public repositories ([what they show](../../docs/public-ci.md#deployments-and-environments)) and found who a job's deployment is by and which statuses it gets. Still to find, the same way: a job whose environment certainly has no protection (does it get `waiting`?), and a job whose ref may not deploy. And read up the 30 days after which a wait fails.
2. **A job with an environment that has no protection**: `environment` (`name`, `url`) in a planned job; the planner takes it, and still refuses one whose environment has a protection, by name; the environment is made if it isn't there; the deployment and its statuses are events the twin makes, by who triggered the run, as the job is made, queued, starts and ends (`performed_via_github_app` and a status's `waiting` come with it); `deployment` and `deployment_status` payloads have their `workflow` and `workflow_run`; a check run's `deployment` over REST and `CheckRun.deployment`. A re-run's job has its own.
3. **The ref**: `protected_branches` and name patterns refuse a job, which fails as it is made.
4. **Waiting for reviewers**: the job is made `waiting`; a run reads `waiting`; `deployments_reviewed`; REST's `actions/get-pending-deployments-for-run`, `review-pending-deployments-for-run` and `get-reviews-for-run`; `workflow_job` `waiting` and `deployment_review`; a cancel, a deleted environment and 30 days end the wait. `scope/rest.rules` has the three operations as `later` for this.
5. **Wait timers**, a deadline of the log, alone and beside reviewers.
6. **GraphQL**: `WorkflowRun.pendingDeploymentRequests`, `deploymentReviews`, `CheckRun.pendingDeploymentRequest`, `approveDeployments`, `rejectDeployments`, with [environments over GraphQL](environments-graphql.md).
7. **A capture**, with the test org: all of the above against GitHub, and what `capture-deployments.md` lists.

Not in these: custom protection rules (an App's gate, `deployment_protection_rule`), `can_admins_bypass` and an administrator's bypass, an environment's secrets and variables.
