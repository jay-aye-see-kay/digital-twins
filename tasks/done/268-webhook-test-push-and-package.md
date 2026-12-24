# 268: A hook's test push, and `package` for own webhooks

## Goal

The two parts of [the webhooks backlog](../backlog/webhooks.md) that need no new domain: a repository webhook's test push (W94 in [the design](../../docs/webhooks.md)), and the `package` event for a repository's and an organisation's own webhooks.

## Context

Card 251 built own webhooks and refused the test push by name under W94. Cards 192 and 253 send `registry_package` to Apps; `package` is the event a repository's or organisation's own webhook subscribes to for the same causes, and nothing can subscribe to it yet. `workflow_run` and `workflow_job` need an Actions model and stay out. All of this is believed: the sources are the pinned REST description and webhook schemas, and GitHub's docs as the design cites them.

## In scope

- `POST /repos/{owner}/{repo}/hooks/{hook_id}/tests`: what the pinned description and docs say it does (a `push` of the latest commit to the hook, if it subscribes to `push`), as a cause in the log, not an effect. What they don't settle is refused by name with a question.
- `package` for own webhooks: subscribing, and deliveries for the causes that already send `registry_package`, checked against the pinned schema. Actions the schema has but the twin has no cause for are withheld by name.
- Both REST versions; workflow tests as a consumer; a contract row.

## Out of scope

`workflow_run`, `workflow_job`, twin to twin, captures, the milestone check.

## Done when

- [x] The test push is served or each unsettled part is refused by name, with W94 updated.
- [x] An own webhook can subscribe to `package` and is sent it; payloads pass the pinned schema.
- [x] `docs/webhooks.md` and `tasks/backlog/webhooks.md` say what is built and what is left.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A repository's webhook can be tested, and own webhooks can subscribe to `package`. Everything about GitHub here is believed: from the pinned REST description and webhook schemas. How it works is in [webhooks](../../docs/webhooks.md#a-repositorys-own-webhooks) and [packages](../../docs/packages.md#webhooks).

**Built**

- `POST /repos/{owner}/{repo}/hooks/{hook_id}/tests` in both versions, a 204. It records `repository_webhook_tested` (`repo`, `id`), also for a webhook that isn't subscribed to `push`, which is sent nothing (documented).
- **Which push is the latest is in the projection**, not the outbox's memory, so that a push from the seed or a base-world image counts: `prproj`'s system `latest_push` (`apply_latest_push.go`, `read_latest_push.go`) compares the refs after every event that can move one. `webhook.TestPush` decides for both the REST handler and the delivery.
- `package`: `webhook/family_package.go` has `registry_package`'s causes, and the payload code is shared, with `npm_metadata` by each event's own schema. The catalogue's `OwnOnly` keeps Apps from subscribing.
- Tests: `TestRepositoryWebhookTestPush` and `TestOwnWebhooksToldOfPackages` (the contracts), `TestRepositoryWebhookTestPushLater`, `TestRepositoryWebhookTestPushRefused`, `TestRepositoryWebhookTestPushAfterAQueue`, `TestOwnWebhooksWithheldPackages`, `TestWebhookOfEveryEventToldOfPackagesTwice`, `TestLatestPush`.

**Decided, with a question**: the latest push is that of any branch or tag, a deletion too, by whoever pushed it (W94); its `repository` is as it is now (W203); `package` has `registry_package`'s values (W204).

**Refused by name** (501, recording nothing; `withheld` if the harness records it): no push yet, or a latest push the twin can't tell of (W200); several refs in one write, or a merge queue group's branch (W201); an inactive webhook (W202); an archived repository (W96, 501 only). **Withheld** for `package` as for `registry_package`: the same push again (K6), a tag moved and a package linked to nothing (K17). `updated` has no known cause.

**To know**: a webhook subscribed to `*` now gets `package` beside `registry_package`. An own webhook is told of a private package that doesn't inherit its repository's access, which an App isn't (K5), as its payloads are read as the owner (W90).

**Agreement suite**: nothing it selects, samples or skips changed; its bump test has a case for the new event, and `TestOwnWebhookReadsBack` sends the new write.

**Capture**: item 21 of the [capture idea](../backlog/capture-app-webhooks.md).
