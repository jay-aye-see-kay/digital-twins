# 049: Capture the organisations and users milestone

Depends on: 047, 048 (the writer App viewer: 046)

Needs test org: yes, all of it.

## Goal

Captures in `captures/` cover every in-scope operation of milestone 1 (organisations and users, as card 047 scopes it), reads and writes, over REST and GraphQL, as every viewer kind card 047 lists, including the error cases, so the milestone can be implemented on a machine with no access to the org.

## Context

The existing captures are mostly pull requests and the git database API; for organisations and users they hold the reads in `reads`, `scopes`, `org-reads` and `new-repos`, and only a handful of writes (repo create and delete, a collaborator, invitations). See [raw captures](../../docs/raw-captures.md) and [fidelity replay](../../docs/fidelity.md). This milestone is the first with writes, so its write responses (status, headers, bodies) matter as much as the reads.

Jack is the one who can run captures, on his personal machine, so plan for one sitting: write and dry-run the scripts against the twin first where that works (`mise run gh-twin`), then run them against GitHub.

## Viewers (2026-12-08)

No new accounts can be made for now ([new-personas](../backlog/new-personas.md), on hold indefinitely), so `delta` and `outsider` won't exist for this card. Record the read-only member, non-member and outside collaborator with the [persona substitutions](../../docs/test-org.md#persona-substitutions), marking recordings from flagged `charlie` as such, and spend invitation-type changes sparingly (50 per org per 24 hours). What only a clean persona can show goes in [capture-new-personas](../backlog/capture-new-personas.md), not here; the card is done without it.

## In scope

- Capture scripts, one per scenario, with a `note` before each cause, for the scope card 047 writes down: organisation and user reads and writes, membership and invitations (invite, accept, decline, cancel, remove, role change), outside collaborators and repository invitations, repository create, update, delete and transfer if in scope, and what each viewer sees before and after.
- Run them. Respect the secondary limits (about 80 content-creating requests a minute and 500 an hour) and go gently with the new accounts in their first days.
- Leave the org as the setup describes it afterwards (no stray members, invitations or repos), and say in [test-org.md](../../docs/test-org.md) what's left over.
- Add the scenarios to `Scenarios()` and run `mise run gen` so recordings exist. Replay failures are expected and are the implementing cards' work: declare them under one "milestone 1 not implemented yet" cause so `mise run fidelity` stays green, or skip the new scenarios in the report until their cards start, whichever card 047 or 053 settled on.
- A summary in [raw-captures.md](../../docs/raw-captures.md): what each scenario covers and what it settled.

## Out of scope

- Implementing anything in the twin.

## Done when

- [ ] Every in-scope operation of milestone 1 has at least one captured exchange for each viewer kind card 047 asks for, or a note saying why not.
- [ ] `mise run check` passes with the new recordings in.

## Progress

2026-12-04 (part 1, on the accounts that exist: `admin`, `alpha`, `bravo`, `charlie`, `anon`; no App viewers, no `delta` or `outsider`):

- `scripts/capture/org-users.sh` ran on 2026-12-03 (`captures/20261203T131638Z-org-users`, 1,270 exchanges, both REST API versions, GraphQL once) and is in `Scenarios()` as `org-users` with `Milestone` 1. 84 of the 139 in-scope REST operations now have a recorded call in both versions. `mise run fidelity` is green: 0 unexplained, 25.9% of this scenario's values matched, the rest "not implemented" or declared (`declarations_049_milestone1.go`).
- `scripts/capture/org-writes.sh` (writes, both versions, GraphQL mutations) is written but **not run**: four attempts hit GitHub's limit of 50 invitation-type changes per org per 24 hours, and left alpha an owner and charlie without an invitation. The org must be restored first ([test-org.md leftovers](../../docs/test-org.md#leftovers)).
- What remains, the 55 operations, and the next batch in order: [raw captures, card 049 progress](../../docs/raw-captures.md#card-049-progress).
- New backlog ideas, since folded into card [063](../done/063-milestone-one-replay-causes.md): small numbers in requests, GraphQL error columns.

2026-12-08 (card 087, ready to run; nothing was run against GitHub):

- Every one of the 55 operations above now has a script step in both REST API versions, checked by `go run ./cmd/fidelity coverage DIR...` against dry runs: `org-writes.sh` gained `orgs/update` (the org's description and location, restored), `orgs/remove-member` (refusals), `repos/create-for-authenticated-user` (a repository in admin's account) and `repos/accept-invitation-for-authenticated-user` (charlie accepting, then removed as an outside collaborator); the new `org-lifecycle.sh` records the invitation lifecycle with the personas that exist (charlie's invitation cancelled by ID and by membership and remade; bravo converted to an outside collaborator, removed, invited back, accepting, then removed as a member and back); the new `org-apps.sh` records the 7 App operations. `restore-org.sh` checks the tokens' scopes and restores the org (the leftovers below).
- Every milestone 1 script dry-runs green against the twin (`scripts/capture/dry-run.sh`, [raw captures](../../docs/raw-captures.md#running)).
- **Run order**, one sitting in one 24-hour invitation window ([the runbook](../../docs/test-org.md#runbook-milestone-1s-captures)): refresh alpha's and bravo's token scopes, dry run, `restore-org.sh`, `org-lifecycle.sh`, `org-writes.sh`, `org-apps.sh`, `search.sh` (an hour after the writes), `restore-org.sh` again; then the scenarios into `Scenarios()` with their lab chapters, `mise run gen`, `mise run fidelity`, card 084. At most 16 invitation-type changes as the twin counts them, about 38 if GitHub counts refusals too.

2026-12-09 (the run on Jack's personal machine; card 048 done alongside):

- Scopes refreshed and the org restored (`restore-org.sh`; charlie's invitation expires 2026-12-16).
- `org-apps.sh` ran (`captures/20261209T020328Z-org-apps`, as the reader App's JWT and installation token) and is in `Scenarios()` and replaying; what it settled is in [REST organisation domain](../../docs/rest-organisation.md) and card [048](../done/048-capture-as-apps.md). The writer App can't be installed, so it isn't captured.
- `org-lifecycle.sh` ran (`captures/20261209T020633Z-org-lifecycle`) but is **to be recaptured**: its cascade went wrong partway, and about 845 of its values are unexplained. Recapture it rather than declaring them; the script now does `GET /user` first. Until then its scenario has a `Skip`, so it is recorded but not replayed.
- `org-writes.sh` is **not recorded**: GitHub's secondary content-creation limit refused it from 02:10:41Z (two repositories in) and again at 03:15Z (the first), a 403 with no `Retry-After`. The org was checked clean after both. See [raw captures, 2026-12-09 runs](../../docs/raw-captures.md).
- **Left, in order**, after many quiet hours (a day is safest) with no content creation as admin: `org-writes.sh`, the `org-lifecycle.sh` recapture (replace the capture and `scenarios.go`'s name, then fix or declare steps 024/032/037, 047/048, 062/072 and 106/107), `search.sh` an hour after, `restore-org.sh`; then `org-writes` and `search` into `Scenarios()` at milestone 1, `mise run gen`, `mise run fidelity`, coverage, and card 084.

2026-12-13 (`org-writes.sh` in pieces):

- `org-writes.sh` now runs one piece at a time (`members-2`, `create`, `repo-1`/`repo-2`, `teams-1`/`teams-2`, `blocks-1`/`blocks-2`, `profile-1`/`profile-2`, `graphql`, `delete`; the `-1`/`-2` pieces are the two REST API versions). It reuses the standing `cap-writes` repository instead of creating and deleting throwaways, which is what tripped GitHub's content-creation limit. All 12 pieces are captured, with 2026-12-10's partial run as `org-writes`, and are in `Scenarios()` at milestone 1 with lab chapters (`internal/fidelity/lab/org_writes.go`). Replayed with 0 unexplained divergences.
- What they settled is in [raw captures](../../docs/raw-captures.md): the createRepository limit as GitHub sends it (`RATE_LIMITED` inside a 200, now the fault effect `repository_creation_limit`), the scopes of removeOutsideCollaborator, updateSubscription and DELETE of a private repository, an active member's FORBIDDEN, `topic(name:)`, no limit on a status message's length, and GitHub's shared cache on anonymous reads (now the consistency setting `anonymous_cache`).
- The org-writes declarations left are GitHub's flagging of charlie (nothing to fix) and four reads that trailed their write by a second (`causeAsync`, now in the [more consistency toggles](../backlog/more-consistency-toggles.md) backlog card).
- **Left:** `search.sh` (an hour after the writes); the `org-lifecycle.sh` recapture once a day has passed since 2026-12-13's invitation changes, and before charlie's invitation expires on 2026-12-16; then `restore-org.sh`. After that, card 084.

2026-12-13 (`search.sh`) and 2026-12-14:

- `search.sh` ran at 18:07Z (`20261213T180723Z-search`, scenario `search` at milestone 1, lab chapter `search()`). It found **ghtwin-admin flagged** by GitHub: every one of admin's repository searches was a 422 "User flagged as spammy.", user search no longer finds admin, and an anonymous `GET /users/ghtwin-admin` is a 404 ([test org](../../docs/test-org.md)). The likely trigger was the day's repository creations, deletions and invitation changes.
- Modelled from it: a flagged account is hidden from user search and its repository searches are refused, a negated `type:` filters nothing, a login keyword's last word matches by prefix, user sort ties come in best-match order, an anonymous search 422 has no `Accept-Ranges`, and a star's accepted scopes on a public repository are `public_repo, repo`. The star's search lag is declared `causeAsync`. Replayed with 0 unexplained divergences.
- **Blocked:** the `org-lifecycle.sh` recapture and `restore-org.sh` both act as admin (the org's only owner), and nothing runs as admin until Jack confirms the flag is lifted. Charlie's invitation expires on 2026-12-16, so the recapture may need charlie re-invited first, as admin. Until then, the `org-lifecycle` scenario stays as it was captured on 2026-12-09, with its declarations.
