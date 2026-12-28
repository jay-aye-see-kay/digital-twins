# 393: A job that waits for its environment

Depends on: 376

## Goal

A workflow whose job deploys to a protected environment runs on the twin as on GitHub: the job waits for a reviewer and the wait timer, a reviewer approves or rejects it over REST, and a ref the environment's policy doesn't allow fails it.

## Context

The second slice of [a job's environment](../../docs/domain-deployments.md#with-a-protection). After 376 a run with such a job wasn't started. Nothing is captured: every rule is believed, from the description, the documentation and public repositories.

## In scope

- The ref's policy; `waiting` jobs and runs; reviews as an event; wait timers as a deadline of the log.
- REST's `actions/get-pending-deployments-for-run`, `review-pending-deployments-for-run`, `get-reviews-for-run`.
- The deployment's statuses `waiting` and `queued`; `workflow_job` `waiting`; `deployment_review`.

## Out of scope

GraphQL's side of reviews; custom protection rules; an administrator's bypass.

## Done when

- A client workflow over HTTP has a job wait, be approved by its reviewer and run.
- `mise run verify` passes.

## Outcome

- **Built**: `deployments_reviewed`; a job made `waiting` (which only the twin says, and no runner takes), let go by one approval once its timer is over, failed by a rejection, a deleted environment or a ref that may not deploy; the three REST operations; `workflow_job` `waiting`; the deployment's `waiting`, `queued`, `in_progress` and end, all shown. `TestJobWaitsForItsEnvironment` (domain), `TestConsumerApprovesADeployment` (HTTP), `TestDeploymentReviewsReadBack` (both REST versions).
- **Refused by name**: `deployment_review` deliveries are withheld (DP19); a review GitHub would refuse is a 501 that says which; a pull request's run with a job whose environment has a policy of refs isn't started.
- **Left**, in `tasks/backlog/job-environment-cards.md`: GraphQL, the payloads of `deployment_review`, the pull request's ref, 30 days, child teams.
- **Agreement suite**: the two reads are excluded by name in `coverage_check_test.go`, as GraphQL has no counterpart yet; the suite selects nothing new but `TestDeploymentReviewsReadBack` and one bump case.
