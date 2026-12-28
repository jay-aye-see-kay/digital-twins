# Environments over GraphQL

Card 371 serves [environments](../../docs/domain-deployments.md#environments) over REST alone. GraphQL has them too, from the same rows:

- `Repository.environment(name:)`, `Repository.environments(names:, orderBy:, pinnedEnvironmentFilter:)`, `Environment` (`id`, `databaseId`, `name`, `protectionRules`), `DeploymentProtectionRule` (`databaseId`, `type`, `timeout`, `preventSelfReview`, `reviewers`), `node(id:)`.
- `createEnvironment`, `updateEnvironment` (`waitTimer`, `reviewers`, `preventSelfReview`) and `deleteEnvironment`.
- Not known, so refused by name until something says: `isPinned`, `pinnedPosition`, `pinEnvironment`, `reorderEnvironment` and `Repository.pinnedEnvironments` (pinning isn't modelled), and what `latestCompletedDeployment` counts as completed.
- With it, the agreement suite compares the four reads that are `restUnmatched` now, and `scope/graphql.rules` takes the types.
