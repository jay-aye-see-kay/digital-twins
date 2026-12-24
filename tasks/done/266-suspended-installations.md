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

- [x] A workflow test: an App suspends its installation, its token stops working as GitHub says, deliveries stop or don't as decided, it unsuspends and works again; both `installation` deliveries validate.
- [x] Operations in the operations table for both versions; a row in `cmd/contracts/contracts.txt`.
- [x] The docs updated, and the "Later" paragraph.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

Parallel: with 256 and 265.

## Outcome

An App's installation can be suspended and unsuspended. The rules are in [server](../../docs/server.md#apps) and [webhooks](../../docs/webhooks.md#who-gets-a-delivery); all of them are believed, from the pinned REST descriptions.

**Built.**

- Events `app_installation_suspended` and `app_installation_unsuspended`, `{"app", "org"}`, by an owner of the organisation or by the App's bot as itself.
- `PUT` and `DELETE /app/installations/{id}/suspended`, in both versions, with the App's JWT.
- `suspended_at` and `suspended_by` wherever an installation is read, and `installation` `suspend` and `unsuspend`. A suspended installation is owed no other delivery.
- `App.Suspend` and `App.Unsuspend` in the story builder.

**Refused or withheld by name.** What GitHub answers a suspended installation's token, or an App that makes one, is in no pinned document, so REST, GraphQL, git and both registries answer 501 (W160). So are suspending twice or unsuspending what isn't (W161), lifting the other side's suspension (W162) and a redelivery meanwhile (W164). What happens to the installation itself meanwhile is `withheld` (W163).

**Decided, with a question**: an owed delivery is still sent (W164); `suspended_by` is the bot when the App did it, and `updated_at` moves (W165); check suites, approvals and bypass lists go on as if it weren't suspended (W166); a token made before works again after (W167).

**Compatibility.** No event type changed, so seed files and saved logs load as before. An event that names a suspended `installation` is refused.

**Scope.** The two operations were out of milestone 1, as a capture would have suspended an App only Jack could restore. They are in milestone 7 now: by the documents the App restores itself. Recording them is still for Jack to allow.

**Tests.** `TestAppSuspendsItsInstallation` is the workflow; `TestSuspendedInstallationIsRefusedByName` and `TestOnlyTheAppSuspends` are the refusals. All three ran once with `-race`. What the agreement suite selects, samples and skips didn't change; it has one new writes test, `TestInstallationSuspensionReadsBack`, and its `updatedAt` test the two new events.

`mise run verify` passes; the replay reads `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
