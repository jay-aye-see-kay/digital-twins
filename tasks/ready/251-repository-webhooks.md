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

- [ ] A workflow test with a real HTTP receiver: create a hook over REST, get its `ping`, push and open a pull request, read the deliveries, redeliver one, deactivate it and get nothing, delete it.
- [ ] A hook and an App on the same repository each get their own delivery of one cause, in a fixed order, said in the doc.
- [ ] Signatures (`X-Hub-Signature-256`) with the hook's secret, checked by the receiver.
- [ ] Operations in the operations table for both versions; a row in `cmd/contracts/contracts.txt`.
- [ ] `docs/webhooks.md` updated: configuration, who gets a delivery, the deliveries API.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: with 250, 252.
