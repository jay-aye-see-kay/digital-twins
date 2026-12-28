# Capture deployments

Needs test org: all of it.

**First, as the twin is built on a guess here**: a workflow whose job names an environment with no protection, on a repository of ours. Read `GET …/deployments/{id}/statuses` while the job is queued, while it runs, and after it ends; then push again and read the first deployment's statuses once the second has ended. It tells apart the two readings of [DP17](../../docs/domain-deployments.md#a-jobs-environment): a history of which only the latest is shown (what the twin does: the statuses keep their IDs), or one status that is rewritten (the ID and `created_at` stay). Also: a job that is cancelled, one that times out, and what `environment_url` each status has when the file's `url` is an expression.

Nothing of [deployments](../../docs/domain-deployments.md) is captured. A capture script, on a sandbox repository with a commit status and an Actions job to gate on, settles its open questions in this order:

1. **Bodies**: `POST /deployments` with nothing but `ref`, with everything, with a string payload and `description: null`; a status with nothing but `state`, and with `log_url`, `target_url` and `environment_url` each alone (DP12, and whether `target_url` alone sets `log_url`). The four reads, `X-Accepted-OAuth-Scopes` on each, and the same as a reader, anonymously and with `repo_deployment` alone (DP10).
2. **Required contexts**: a pending status, a failed check run, a skipped one, a job still running; `required_contexts` naming a context the commit hasn't (DP3, DP11). The 409's body each time.
3. **`auto_merge`**: a branch behind the default one, strictly behind and diverged, with and without a conflict; a SHA and a tag that are behind (DP1). The 202, the commit it made, the 409.
4. **Inactive deployments**: two successes to one environment, non-production, production and transient; `auto_inactive: false` (DP2). Each deployment's statuses after, and who made the `inactive` one (DP7).
5. **Deleting**: the only deployment, an active one among several, one with no status, the only one of its environment (DP4, DP5).
6. **GraphQL**: every field of `Deployment` and `DeploymentStatus` for the same deployments, `state` after each status and after 31 minutes (DP6), node IDs (DP9), the three mutations and what they answer a failed context.
7. **Webhooks**: `deployment` and `deployment_status` for all of the above, the `inactive` ones too (DP7, DP8).
8. **Environments** (card 371): `PUT` with everything, then with one field alone and with `{}` (DP13); the policy changed away from `custom_branch_policies` with patterns there (DP14); each 422, the 303 of a pattern added twice, and a protection the plan hasn't, on a private repository (DP15); node IDs, and a rule's ID before and after a `PUT` (DP16); what a deployment to a new name, and a status that renames one, make.
