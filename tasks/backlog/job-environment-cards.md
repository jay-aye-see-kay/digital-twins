# A job's environment: the cards

The design is in [docs/domain-deployments.md](../../docs/domain-deployments.md#a-jobs-environment). It touches the Actions run engine (`prdomain/actions_plan.go`, `actions_concurrency.go`'s `queueing` and `letting`, `actions_limits.go`'s deadlines) and the planner (`workflowplan/plan.go`, which refuses `environment` as `unplanned-environment`), so it is to be built with whoever has those in hand. In order, each a card:

1. **Done, card 376**: a job whose environment has no protection. Its deployment is made as the job is queued, with `in_progress` and its end as statuses, of which the latest is shown: a hypothesis (DP17), whose capture is the first of `capture-deployments.md`.
2. **Done, card 393**: a job whose environment has a protection: the ref's policy fails it as it is made; reviewers and a wait timer hold it `waiting`; `deployments_reviewed` and REST's three operations; `workflow_job` `waiting`; the deployment's statuses `waiting`, `queued`, `in_progress` and its end, all shown.
3. **GraphQL**: `WorkflowRun.pendingDeploymentRequests`, `deploymentReviews`, `CheckRun.pendingDeploymentRequest`, `approveDeployments`, `rejectDeployments`; and with them an agreement entity for the two REST reads, which are excluded by name until then.
4. **`deployment_review`'s payloads**: withheld (DP19) until `since` and `workflow_job_run` are seen; `requested`, which isn't sent.
5. **A pull request's run** with a job whose environment has a policy of refs: not started (`run-refused`), as what `refs/pull/N/merge` is to a policy isn't known.
6. **Small ones**: a wait that nobody ends in 30 days; `current_user_can_approve` for a member of a child team; what GitHub answers a review it refuses (three 501s by name).
7. **A capture**, with the test org: all of the above against GitHub, and what `capture-deployments.md` lists.

Not in these: custom protection rules (an App's gate, `deployment_protection_rule`), `can_admins_bypass` and an administrator's bypass, an environment's secrets and variables.
