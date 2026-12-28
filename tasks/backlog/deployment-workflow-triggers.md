# Workflows that a deployment starts

A workflow may be `on: deployment` or `on: deployment_status`. The twin has both events since card 370 and starts no run for either, nor lists the workflow among those it couldn't start: [Actions' other events](../../docs/actions.md#other-events) still names them as events the twin hasn't got.

- Start runs for both, as `status` does (`actions_triggers_other.go`): the run's commit is the deployment's, its ref the deployment's ref, and `github.event` the webhook's payload (`actions_payloads.go`).
- A `deployment_status` that the twin makes itself, the `inactive` one a later success brings on, starts them too if GitHub announces it ([DP7](../../docs/domain-deployments.md#open-questions)).
- Until then, list both by name as `event-unbuilt`, so a workflow that waits for one is seen.
- Runs for these events count for no pull request's checks (already so in docs/actions.md#re-running).
