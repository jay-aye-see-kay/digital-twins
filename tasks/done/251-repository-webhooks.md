# 251: Repository webhooks

Depends on: 182 to 192.

## Goal

A repository's own hooks (`repos/webhooks`): a consumer that registers a webhook on a repository over REST, as most CI systems and bots that aren't Apps do, gets its deliveries from the twin.

## Context

[Webhooks](../../docs/webhooks.md) built delivery for one recipient, an App's hook, and says `repos/webhooks` "would reuse all of this with other hooks and recipients" on the same outbox. This card makes a hook a recipient of its own kind. Believed: the pinned REST description and webhook docs.

## In scope

- Events: a hook created, edited, deleted, with its config (`url`, `content_type`, `secret`, `insecure_ssl`), `events` and `active`. Seeded and written alike.
- REST, both versions: list, create, get, update and delete a hook; get and update its config; `pings` and `tests`; its deliveries, one delivery, and redelivery. Who may: from the docs (repository admin; an App with the repository hooks permission).
- Delivery: every event the catalogue serves goes to each active hook of the repository subscribed to it (`*` for all), with no `installation` in the envelope, and `X-GitHub-Hook-Installation-Target-Type: repository`. The payload's objects are read as who? Decide from the docs, say it in the doc, and number the question if they don't settle it.
- `ping` on creation and on `POST …/pings`, with `hook` and `hook_id`. `tests` sends the latest `push` if the docs settle that, else a 501 by name.
- What the docs don't settle is a 501 or `withheld` by name, with an open question numbered from W90.

## Out of scope

Organisation hooks (the next card, on this one's recipients), GraphQL (GitHub has none for hooks), the remaining payload families.

## Done when

- [x] A workflow test with a real HTTP receiver: create a hook over REST, get its `ping`, push and open a pull request, read the deliveries, redeliver one, deactivate it and get nothing, delete it.
- [x] A hook and an App on the same repository each get their own delivery of one cause, in a fixed order, said in the doc.
- [x] Signatures (`X-Hub-Signature-256`) with the hook's secret, checked by the receiver.
- [x] Operations in the operations table for both versions; a row in `cmd/contracts/contracts.txt`.
- [x] `docs/webhooks.md` updated: configuration, who gets a delivery, the deliveries API.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: with 250, 252.

## Outcome

A repository's own webhooks are recipients of the outbox beside an App's. The rules are in [webhooks](../../docs/webhooks.md#a-repositorys-own-webhooks); all of them are believed, from the pinned REST description.

**Built.**

- Five event types: `repository_webhook_created`, `_edited`, `_deleted`, `_pinged` and `_redelivery_requested`. An edit has the whole webhook as it stands after. The redelivery is the repository's own event, and not `webhook_redelivery_requested`, which is an App's bot's.
- 11 of the 12 REST operations, in both versions, on the App's code for a configuration and for the deliveries API. That code now finds deliveries by the hook's ID, and not the App's.
- `internal/webhook` delivers to a `Recipient`, an App's webhook or a repository's. For each webhook event the order is Apps by ID, then the repository's webhooks by ID.
- `webhooktest.Checked` also checks that a payload has `installation` exactly when it goes through one, as `omitted.txt` can't say for whom a field is left out.

**Decided.** The payload is read as the repository's owner (W90), and not as whoever made the webhook, who may have lost access since. What only one App is told about a check goes to no repository's webhook (documented).

**Refused or withheld by name**: W90 to W97. `POST …/tests` isn't served (W94): the description doesn't say which push is the latest, or whose delivery it is. `last_response` is left out though the schema requires it (W91), so a client that insists on it fails.

**Compatibility.** No event type changed, so seed files and saved logs load as before. `GET /_twin/webhooks` and `deliver` leave out `app` and `app_id` for a repository's webhook, whose `hook` has `repository_id`; an App's are as they were. In Go, `orgdomain.AppWebhook` and `orgproj.AppWebhook` are now `Webhook`.

**Noticed for W1.** The descriptions' example of `X-GitHub-Hook-Installation-Target-Type` is `integration` for the four `personal_access_token_request` webhooks and `repository` for all others, `installation` included. So it is at most a hint that an App's is `integration`, and the header is still left out for an App.

**Tests.** `TestRepositoryWebhook` is the workflow, run once with `-race`. In the agreement suite five reads joined the list of REST-only operations, which has no GraphQL to compare; what it selects, samples and skips of the rest didn't change.

`mise run verify` passes; the replay reads `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`, as before.
