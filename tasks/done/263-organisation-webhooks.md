# 263: Organisation webhooks

Depends on: 251.

## Goal

An organisation's own hooks (`orgs/webhooks`): a consumer that registers one webhook for a whole organisation gets its deliveries from the twin.

## Context

[Card 251](../done/251-repository-webhooks.md) made a repository's webhook a recipient beside an App's; [webhooks](../../docs/webhooks.md) says how. This card adds the third kind on the same events, projection and outbox. Believed: the pinned REST description and webhook docs.

## In scope

- Events for a hook created, edited, deleted, pinged and redelivered, shaped as the repository's are (one set of types with an owner, or a second set: decide, and say why in the doc).
- REST, both versions: every `orgs/webhooks` operation (list, create, get, update, delete; config; pings; deliveries, one delivery, redelivery). Who may: from the docs (an owner; an App with the organisation hooks permission; the token scope is a question if the docs don't settle it).
- Delivery: every event the catalogue serves, for any repository of the organisation, goes to each active organisation hook subscribed to it, after Apps and the repository's own hooks, in a fixed order said in the doc. `X-GitHub-Hook-Installation-Target-Type: organization`. Who the payload is read as follows W90's answer for an organisation.
- What the docs don't settle is a 501 or `withheld` by name, with an open question numbered from W130.

## Out of scope

The organisation's own event families (`member`, `organization`, `team`: card 264), `tests` (GitHub has none for an organisation), GraphQL.

## Done when

- [x] A workflow test with a real HTTP receiver: an owner creates the hook, gets its `ping`, a push in two repositories and an issue in one arrive, the deliveries read back, one is redelivered, the hook is deleted.
- [x] A member who isn't an owner can't read or write it.
- [x] Operations in the operations table for both versions; a row in `cmd/contracts/contracts.txt`.
- [x] `docs/webhooks.md` updated.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: with 264, and any merge queue card.

## Outcome

An organisation's own webhooks are the outbox's third kind of recipient. The rules are in [webhooks](../../docs/webhooks.md#an-organisations-own-webhooks); all of them are believed, from the pinned REST description and webhook docs.

**Built.**

- Five event types, `organization_webhook_created`, `_edited`, `_deleted`, `_pinged` and `_redelivery_requested`: a second set, and the doc says why. Both kinds share their rules, one pair of projection tables and the REST code.
- All 11 `orgs/webhooks` operations, in both versions.
- Every event the twin sends about a repository goes to its organisation's webhooks too, after the Apps' and the repository's own. `repository` `deleted` is new, and goes to an organisation's alone (documented).

**Refused or withheld by name**: W130 to W133 are new, and W9, W10, W90, W92, W93 and W95 hold here too. A body without `name`, `config` or `url` gets the twin's usual 422, as the description requires them.

**Compatibility.** No event type changed, so seed files and saved logs load as before. In `/_twin/webhooks` and `deliver`, `hook` has `organization_id` for these. The base world's owner has no `admin:org_hook`, so a test issues a token with it. In Go, `orgproj.RepoWebhook` (the type) is now `OwnWebhook`, and `webhook.AboutRepoWebhook` is `AboutOwnWebhook`.

**With card 264.** An organisation's webhook gets the six events that card built, `organization`, `team`, `membership` and `org_block` too, which a repository's can't subscribe to. It covers every repository, so W150 withholds nothing from it.

**Tests.** `TestOrganisationWebhook` is the workflow and `TestOrganisationWebhookAudience` who gets what; both ran once with `-race`. Tests that used `GET /orgs/{org}/hooks` as their unserved operation now use `/orgs/{org}/interaction-limits`. In the agreement suite five reads joined the list of REST-only operations; what it selects, samples and skips of the rest didn't change.

`mise run verify` passes; the replay reads `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
