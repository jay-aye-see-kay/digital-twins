# Webhooks: the rest of milestone 7

Milestone 7 (decided 2026-12-21: before package registries, because webhooks cut across every domain). Cards 180 to 192 build delivery and what a pull request reviewer App needs ([the design](../../docs/webhooks.md)). What is left:

- **Repository and organisation hooks**: `repos/webhooks` and `orgs/webhooks` (create, edit, ping, test, deliveries, redeliver), on the same outbox with other recipients. Pushing a hook's `ping` on demand is theirs.
- **The other domains' payloads**, each a file in the catalogue: `issues`, `label`, `milestone`, `sub_issues` and `issue_dependencies`; `create`, `delete`, `repository`, `fork`, `public`; `member`, `membership`, `organization`, `team`, `team_add`, `org_block`; `star`, `watch`; `workflow_run`, `workflow_job`; `repository_ruleset`. And `pull_request`'s remaining actions. Until then an App can't subscribe to them.
- `auto_merge_enabled`, `enqueued`, `merge_group` and the like come with those features ([auto-merge](../ready/222-auto-merge.md)).
- **The events feed** (`activity/events`), which is another view of the same stream.
- **Suspended installations**, which the twin doesn't model, with their `suspend` and `unsuspend`.
- **Twin to twin**: a Buildkite twin learning of `push`, `pull_request` and `check_suite` without polling, and an Actions runner later. Both are consumers like any other.
- [Captures](capture-app-webhooks.md), then a milestone check card like [148](../ready/148-milestone-five-check.md).

After this milestone each new domain ships its webhook events with its REST and GraphQL.
