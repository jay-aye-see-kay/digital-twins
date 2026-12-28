# A job's environment: the cards

The design is in [docs/domain-deployments.md](../../docs/domain-deployments.md#a-jobs-environment-the-design). It touches the Actions run engine (`prdomain/actions_plan.go`, `actions_concurrency.go`'s `queueing` and `letting`, `actions_limits.go`'s deadlines) and the planner (`workflowplan/plan.go`, which refuses `environment` as `unplanned-environment`), so it is to be built with whoever has those in hand. In order, each a card:

1. **Done, card 376**: a job whose environment has no protection. Its deployment is made as the job is queued, with `in_progress` and its end as statuses, of which the latest is shown: a hypothesis (DP17), whose capture is the first of `capture-deployments.md`. A run with a job whose environment has a protection isn't started (`run-refused`).
2. **A job whose environment has a protection** (the path that was seen on public repositories): the deployment's statuses `waiting`, `queued`, `in_progress` and its end, all shown; and the request no longer refused. With 3 to 5, which say what the protections do.
3. **The ref**: `protected_branches` and name patterns refuse a job, which fails as it is made.
4. **Waiting for reviewers** (with 2, as a job that waits for nothing is card 3's alone): the job is made `waiting`; a run reads `waiting`; `deployments_reviewed`; REST's `actions/get-pending-deployments-for-run`, `review-pending-deployments-for-run` and `get-reviews-for-run`; `workflow_job` `waiting` and `deployment_review`; a cancel, a deleted environment and 30 days end the wait. `scope/rest.rules` has the three operations as `later` for this.
5. **Wait timers**, a deadline of the log, alone and beside reviewers.
6. **GraphQL**: `WorkflowRun.pendingDeploymentRequests`, `deploymentReviews`, `CheckRun.pendingDeploymentRequest`, `approveDeployments`, `rejectDeployments`.
7. **A capture**, with the test org: all of the above against GitHub, and what `capture-deployments.md` lists.

Not in these: custom protection rules (an App's gate, `deployment_protection_rule`), `can_admins_bypass` and an administrator's bypass, an environment's secrets and variables.
