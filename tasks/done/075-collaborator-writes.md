# 075: Collaborators and repository invitations: writes

Depends on: 072

Needs test org: to record `update-invitation` and `decline-invitation-for-authenticated-user`, and all six in `2026-03-10`. `org-writes.sh` has them ("charlie invited to the repository, declines; invited again, the owner changes and cancels the invitation"), not yet run; the flagged `charlie` may not be able to accept or decline, so mark recordings from it as such.

## Goal

Collaborators can be added, changed and removed, and repository invitations made, changed, cancelled, accepted and declined, through REST, as the command handlers that append the events the reads already show.

## Context

- Recorded in `2022-11-28` only: `repos/add-collaborator` (`org-reads`, `git-rest`, `issues`, `issues-rest`, `issues-graphql`), `repos/remove-collaborator`, `repos/delete-invitation` and `repos/accept-invitation-for-authenticated-user` (`org-reads`). Unrecorded: `repos/update-invitation`, `repos/decline-invitation-for-authenticated-user`.
- Events exist: `CollaboratorInvited`, `CollaboratorInvitationAccepted`, `CollaboratorInvitationRemoved`, `CollaboratorAdded`, `CollaboratorPermissionChanged`, `CollaboratorRemoved`.
- `docs/raw-captures.md#card-049-progress`: on GitHub, a repeated invite answers 201 with the existing invitation, and cancelling twice answers 204 both times.
- GitHub's rules (believed where unrecorded): adding an organisation member to an organisation repository adds them directly (204, no invitation); a non-member gets an invitation (201); changing the permission of an existing collaborator answers 204; an invitation expires after 7 days (a visibility rule on the clock, not a job).
- The read parts of backlog `record-rest-organisation` (deleted by card 065) named these confirmations.

## In scope

- `repos/add-collaborator`, `repos/remove-collaborator`, `repos/update-invitation`, `repos/delete-invitation`, `repos/accept-invitation-for-authenticated-user`, `repos/decline-invitation-for-authenticated-user`: permission (admin on the repository; the invitee for accept and decline), validation and error shapes, idempotence as recorded, invitation expiry, and the events each appends. A decline needs a new event or a reason on `CollaboratorInvitationRemoved`; say which.
- `WriteEffects` lines, so `org-reads`' recorded writes replay as writes.
- The agreement suite reads each change back through GraphQL's collaborator and invitation fields (card 065).

## Out of scope

- Organisation invitations and membership (card 076). Collaborators through teams (card 077).

## Done when

- [ ] The six operations are implemented; the four recorded ones replay as writes and match `org-reads`.
- [ ] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-08, offline from `captures/` and the specs; the test org wasn't reachable, so nothing new was captured and every unrecorded answer is believed (listed below). `RecordingVersion` is unchanged (7).

- **Six REST operations, both versions** (`service_collab_write.go`), in 072's command-handler shape: viewer, permission (`repoAdmin`: 404 if unseen, 403 "Must have admin rights to Repository." below admin), one event through `service.command` with the domain's refusals mapped, the answer read back. Statuses and wording are in [REST organisation: collaborators and invitations](../../docs/rest-organisation.md#collaborators-and-invitations).
  - `add-collaborator` reads where the user stands first (`orgproj.Reader.Standing`: direct grant, pending invitation, active membership of the owner) and appends `CollaboratorPermissionChanged`, nothing, `CollaboratorAdded` (204) or `CollaboratorInvited` (201 with the invitation without `expired`, and `Location`). A pending invitee at the same permission gets the existing invitation (201, nothing appended). On a user's repository the permission is ignored and is write (GitHub's description). `moderate`, custom roles, re-inviting at another permission or after expiry are 501.
  - `remove-collaborator`: an admin, or the collaborator themselves (GitHub's description; the domain's rule changed from admin-only). Not a collaborator is 204 with nothing appended; a pending invitee instead is 501.
  - `update-invitation` (200 with the invitation), `delete-invitation` (204; 404 for an ID that isn't one of the repository's pending invitations, captured), accept and decline (204; every refusal, including another's or an expired invitation on accept, is 404, as GitHub hides another's invitation).
  - Accept sends `Deprecation` and `Sunset` on `2022-11-28` (captured, `deprecatedOps`); decline is believed not to. `accepted_scopes.txt` has all six; the invitee's writes need `repo`, `public_repo` or `repo:invite` (404 without, believed).
- **Decline is a new event, `CollaboratorInvitationDeclined`**, not a reason on `CollaboratorInvitationRemoved`: it is a different cause by a different actor (the invitee, expired or not), and webhooks will tell them apart. `CollaboratorInvitationRemoved` is now the admin's cancel only. **`CollaboratorInvitationChanged`** is new for update-invitation (the grant rules of `checkCollaboration`; the invitation keeps its ID, time and expiry). `CollaboratorRemoved` also cancels the invitations to the repository the removed collaborator sent (the domain records the inviter; the projection deletes by `inviter_id`). Recorded in [domain](../../docs/domain.md) and [event log](../../docs/writes.md).
- **Expiry** is the existing visibility rule (`InvitationLifetime`, 7 days): the lists say `expired: true`, the domain refuses the accept (answered 404), and change, cancel and decline still work.
- **Pattern extension, minimal:** add-collaborator's 201 has no `Location` in GitHub's description, so the generated response can't carry it: the handler sets `exchange.location` and `finish` sends it on a 201. And `Reader.Standing`, for a write that does different things by where the user stands. Both are in [the pieces every write uses](../../docs/writes.md#the-pieces-every-write-uses). `Reader.RepoInvitationByID` finds an invitation by ID.
- **Replay.** `WriteEffects` lines for the six (add-collaborator claims the three event types it can append). The lab acts they replace (`org-reads`' invite, accept and remove of charlie; bravo's grants in `issues-rest`, `issues-graphql` and `git-rest`) were already single acts at the responses' `Date`s, so the lab didn't change.
- **Agreement.** `TestCollaboratorWritesReadBackAcrossAPIs`: adding a member, inviting, accepting, changing, leaving and removing through REST, each followed by the collaborators entity's comparison (REST against GraphQL's `Repository.collaborators`, as four viewers) and a check of GraphQL's permission for the user. GraphQL serves no repository invitation types (card 065), so update, cancel and decline are REST-only and tested in `internal/github/rest` (`restUnmatched` says so). Selection, sampling and skips are unchanged (one standalone test and coverage-list entries), so no mutants were run.
- **Fidelity.** `org-reads` 93.9% to 96.0%, its writes 100% (4 steps); `issues-graphql` 60.8% to 60.9%; `issues-rest` and `git-rest` unchanged at one decimal (15.9%, 40.8%; 4 and 8 fewer divergences); total 75.5%, 0 unexplained. Milestone 1: REST 49 of 139 implemented (from 43); GraphQL 167 of 501 fields, 1 of 19 mutations; values unchanged, as its scenario (`org-users`) records no collaborator write: 144,543 of 156,704 matched, 396 fixable, 593 nothing to fix, 0 unexplained. Not MET.
  - Recomputed after rebasing onto card 066: milestone 1 REST 49 of 139 implemented (recorded 93 and 84); GraphQL 182 of 501 fields, 1 of 19 mutations; values 145,316 of 156,632 matched, 10,217 not implemented, 396 fixable, 703 nothing to fix, 0 unexplained; not MET. Total 76.3%, `org-reads` 99.4%.
- **Believed, not captured** (`org-writes.sh` confirms each once it runs with the test org): every refusal and its wording (a writer or maintainer adding, a stranger removing, nobody-ghtwin-404, the owner of a user's repository, another's invitation); `update-invitation` and `decline-invitation-for-authenticated-user` as a whole, and decline sending no `Deprecation`; a repeated add of a pending invitee answering 201 with the same invitation (the card's evidence is GitHub's answer to a repeated _organisation_ invitation); removing a non-collaborator answering 204; a cancelled invitation answering 404 when cancelled again (`org-writes.sh` expects 404; the 204-twice in `docs/raw-captures.md` is the organisation invitation's, so the card's context sentence applies to card 076, not here); the 404 for accepting an expired invitation; the cascade of a removed inviter's invitations; the permission ignored on a user's repository; and all six in `2026-03-10`. Flagged `charlie` may not be able to accept or decline: mark such recordings.
- **Checks.** `mise run verify` passes every step (gen, fmt, `go mod tidy`, golangci-lint 0 issues, oxfmt, `go test ./...`); `mise run fidelity` exits 0 with the numbers above.
- **Deferred** to [collaborator write extras](../backlog/collaborator-write-extras.md): the base-permission floor for members ("Cannot assign …"), inviting again, removing a pending invitee, custom roles and `moderate`, the 50-invitations-a-day limit, what else removal does (issue assignments, stars, forks), and GraphQL's invitation types.

For later cards:

- Card 076 (organisation invitations): the 201-again and 204-twice evidence in `docs/raw-captures.md#card-049-progress` is yours. `Reader.Standing` and `exchange.location` are there to reuse; `CollaboratorInvited` still refuses an active member, so a member-to-outside-collaborator conversion should go through the domain, not the handler.
- Card 066: `checkCollaboration` is where the base-permission floor goes; card 075 changed `CollaboratorRemoved.check` (self-removal) and added two events to `Payloads`, `constants.go`'s `orgSafe`, `bump.go` and `module.go`, which are where a merge with 066 may overlap.
- Card 069 (stars): removing a collaborator unstars the repository on GitHub (its description).
