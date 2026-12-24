# 266: Suspended installations

Depends on: 182 to 192.

## Goal

An App's installation can be suspended and unsuspended, with what that does to its tokens, its API access and its webhooks, so a consumer's handling of a suspended installation can be tested.

## Context

[Server](../../docs/server.md) and [app-writers](../../docs/app-writers.md) say how an installation and its tokens work; [webhooks](../../docs/webhooks.md) lists `installation`'s `suspend` and `unsuspend` under "Later", `withheld` because suspension isn't modelled. Believed: the pinned descriptions (`apps/suspend-installation`, `apps/unsuspend-installation`) and GitHub's docs.

## In scope

- Events `app_installation_suspended` and `app_installation_unsuspended` (causes, with their actor), seeded and written alike.
- REST, both versions: `PUT` and `DELETE /app/installations/{id}/suspended` with the App's JWT; who else may (an owner, on github.com: through the seed or `/_twin/events`).
- Effects, each from the docs or refused by name with a question: `suspended_at` and `suspended_by` on the installation wherever it is read; creating a token for it; a token it already has; what its requests answer; whether it is listed.
- Webhooks: `installation` `suspend` and `unsuspend`, and whether a suspended installation gets any other delivery.
- Open questions numbered from W160 in `docs/webhooks.md`, or beside the installation's rules where they belong.

## Out of scope

Organisation-level blocking of an App, uninstalling, GraphQL.

## Done when

- [ ] A workflow test: an App suspends its installation, its token stops working as GitHub says, deliveries stop or don't as decided, it unsuspends and works again; both `installation` deliveries validate.
- [ ] Operations in the operations table for both versions; a row in `cmd/contracts/contracts.txt`.
- [ ] The docs updated, and the "Later" paragraph.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: with 256 and 265.
