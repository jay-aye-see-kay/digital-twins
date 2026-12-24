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

- [ ] A workflow test with a real HTTP receiver: an owner creates the hook, gets its `ping`, a push in two repositories and an issue in one arrive, the deliveries read back, one is redelivered, the hook is deleted.
- [ ] A member who isn't an owner can't read or write it.
- [ ] Operations in the operations table for both versions; a row in `cmd/contracts/contracts.txt`.
- [ ] `docs/webhooks.md` updated.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: with 264, and any merge queue card.
