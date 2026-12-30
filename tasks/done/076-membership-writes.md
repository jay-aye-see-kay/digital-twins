# 076: Organisation membership and invitation writes

Depends on: 065, 075

Needs test org: for every recording here. The invitation lifecycle hit GitHub's limit of 50 invitation-type changes per organisation per 24 hours on 2026-12-03, and the personas that would have made it cheap are on hold ([new-personas](../backlog/new-personas.md)). `org-writes.sh` records only the refusals; the lifecycle has to be spread over days or done with `charlie` alone.

## Goal

An organisation's membership can be changed through the API: invitations made and cancelled, roles set, members and outside collaborators removed or converted, public membership set and removed, and an invitation accepted, with GitHub's invitation rate limit modelled.

## Context

- No recording. `org-writes.sh` has "a member's role: owner role given and taken back, a member can't, an unknown user and a bad role are refused", "public membership set by its member, refused for another, removed", and "invitations: only the refusals", plus GraphQL's `removeOutsideCollaborator` for a user who isn't one.
- `docs/raw-captures.md#card-049-progress`: the rate limit's answers were 403 "You have exceeded the organization invitation rate limit of 50 per 24 hours" on create, and 422 "Over invitation rate limit" on a re-invite; a repeated invite answers 201 with the existing invitation; cancelling twice answers 204.
- Events exist: `MemberInvited`, `InvitationAccepted`, `MemberRoleChanged`, `MembershipPublicised`, `MembershipConcealed`, `MemberRemoved`. [Membership](../../docs/domain.md#membership).

## In scope

- `orgs/create-invitation` (by user ID or email, role, team IDs from card 070 if done, else "not implemented" for `team_ids`), `orgs/cancel-invitation`, `orgs/set-membership-for-user` (invite a non-member, or change a member's role; the last owner can't be demoted), `orgs/remove-member`, `orgs/remove-membership-for-user`, `orgs/update-membership-for-authenticated-user` (accept: `state: active`), `orgs/set-public-membership-for-authenticated-user`, `orgs/remove-public-membership-for-authenticated-user`, `orgs/remove-outside-collaborator`, `orgs/convert-member-to-outside-collaborator`, and GraphQL `removeOutsideCollaborator`.
- Removing a member removes their repository access through the organisation, their team memberships and their forks of private repositories (GitHub's documented rule, believed), as derived state.
- The invitation rate limit: a count of invitation-type changes per organisation over a sliding 24 hours on the simulated clock, with the two recorded answers, configurable through `/_twin/` for tests (default 50), documented in [rate limits](../../docs/rate-limits.md).
- Failed invitations (an expired one; `orgs/list-failed-invitations` from card 065 shows them).
- `WriteEffects` lines; the lab drops the membership acts the replay now sends.

## Out of scope

- Enterprise-managed users, SAML and SCIM. Organisation roles beyond the predefined ones.

## Done when

- [ ] The ten REST operations and `removeOutsideCollaborator` are implemented, believed, with tests through the twin and the agreement suite reading changes back.
- [ ] The invitation rate limit is modelled with its recorded answers.
- [ ] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-08, offline from `captures/` and the specs. The test org wasn't reachable, so nothing new was captured, and every answer that wasn't recorded is believed (listed below). `RecordingVersion` is unchanged.

- **Ten REST operations, both versions** (`service_membership_write.go`), in the command-handler shape: the write gate, the organisation (404 if unseen), the owner (403 with a believed message), and `write:org` or `admin:org` (404 without). Then one event through `service.command`, and the answer read back. Statuses and wording are in [REST organisation: membership and invitations](../../docs/rest-organisation.md#membership-and-invitations).
  - `create-invitation` takes a user ID or an email, `direct_member` or `admin`, and `team_ids`. Asking again for a pending invitee answers 201 with the same invitation and appends nothing (captured). Asking again at another role or with teams is 501, as are `billing_manager` and `reinstate`. An active member, a missing user, team or address, neither or both of `invitee_id` and `email`, and a block (`ErrBlocked`, card 078) are each a 422.
  - `cancel-invitation` answers 204. A second cancel is 204 again (captured; `cancelled_org_invitations`), and an unknown ID is 404.
  - `set-membership-for-user` invites a non-member or changes a role. The same role again appends nothing; the last owner can't be demoted; a pending invitee at another role is 501.
  - `remove-membership-for-user` removes a member or cancels an invitation. `remove-member` answers 204 for a non-member and 501 for a pending invitee.
  - Accepting (`update-membership-for-authenticated-user`) is 404 when there's no invitation or it has expired.
  - The public membership writes cover only the viewer's own (403 otherwise).
  - `remove-outside-collaborator` answers 422 for a member (GitHub's message) and 204 when there's nothing to remove.
  - `convert-member-to-outside-collaborator` answers 204, or 202 when `async` is set; the conversion happens at once either way.
- **GraphQL `removeOutsideCollaborator`** (`mutation_membership.go`) appends the same event. It needs `write:org` or `admin:org`, and a bot gets "not implemented".
- **New events**, in [domain](../../docs/domain.md#membership) and [event log](../../docs/writes.md):
  - `OrgInvitationCancelled`.
  - `MemberConvertedToOutsideCollaborator`: team grants become direct ones unless a direct grant is already higher; then the member is removed.
  - `OutsideCollaboratorRemoved`: takes every grant and repository invitation on the organisation's repositories, and the stars of the private ones.
  - `InvitationLimitsSet`: harness-only and unstepped; sets the rate limit and the lifetime in seconds, where 0 means never.
- **Changes to existing events.**
  - `MemberInvited` gains `Email` (exactly one of it and `Invitee`) and `Teams`.
  - `InvitationAccepted` joins the invitation's teams that still exist, and is refused once the invitation has expired.
  - `MemberRemoved` keeps direct grants, so the user shows as an outside collaborator. The card's "access through the organisation" read this way, which is believed.
- **Expiry** is a rule on the clock with the lifetime in force read at read time: 7 days (`OrgInvitationLifetime`) unless the harness sets another.
  - An expired invitation leaves the pending list for `failed_invitations` (`failed_at`, and `failed_reason` "Invitation expired"), and its invitee has no membership in any read (`liveMembership`).
  - Making it again renews it.
  - **The base world's last event sets the lifetime to 0.** Carol's 2025 invitation would otherwise have expired at every test clock. It's appended last, so no ID moves; `base.jsonl` and the stories were regenerated.
- **The rate limit** (`/_twin/limits`, default 50, on the simulated clock; [rate limits](../../docs/rate-limits.md#organisation-invitations)).
  - Invitations and role changes count for 24 hours; cancels don't. It's a handler's check, so seeds count but are never refused.
  - Answers as captured in `docs/raw-captures.md`: create answers 422 "Over invitation rate limit", and set-membership answers 403 "You have exceeded the organization invitation rate limit of N per 24 hours". **This card's Context has these the other way round**; the raw capture is right.
- **Projection.** New tables (`schema_invitation.go`): `org_invitations`, `org_invitation_teams`, `cancelled_org_invitations`, `invitation_changes` and `invitation_settings`. The `memberships` invitation columns were dropped.
  - Cards 065 and 070's `failed_invitations`, `invitations/{id}/teams` and `teams/.../invitations` now serve real rows.
  - The organisation block deletes the blocked user's invitation with its teams (card 078's backlog item).
- **Departures from scope.** Forks of private repositories aren't deleted: removing, converting or removing as outside a user who has one is 501. No domain deletes a repository as an effect, so this is in the backlog.
- **Replay.** `WriteEffects` has lines for the ten operations and the mutation. The lab drops nothing: no recording has a membership write, and the membership acts it tells are in the Setup chapter.
- **Agreement.**
  - `TestMembershipWritesReadBackAcrossAPIs` sends every new write and compares, after each, the pending members, members, member check, outside collaborators, membership role, team members and viewer's memberships, plus the collaborators after the conversion and the removals. It cancels carol's invitation first, because REST lists invitations by when they were made and GraphQL's `pendingMembers` by user ID, and GitHub's order isn't known.
  - `TestBumpRulesThroughTheAPIs` gains the four new types (none bumps anything).
  - `TestEveryWritePassesTheWriteGate` gives the accept a `{"state":"active"}` body (`gateBody`).
  - Selection, sampling and skips are unchanged (a standalone test and new bump cases). Mutants: run by the orchestrator after merge.
- **Checks.** `mise run check`, then `mise run verify`, pass (golangci-lint 0 issues). `mise run fidelity` exits 0: total 78.1%, 0 unexplained; `org-users` 98.9%, `org-reads` 99.4%. Milestone 1:
  - REST 118 of 139 implemented (from 108), recorded 93 and 84.
  - GraphQL 334 of 501 fields, 9 of 19 mutations.
  - Values unchanged (no recording has a membership write): 153,815 of 155,468 matched, 8 not implemented, 404 fixable, 1,241 nothing to fix, 0 unexplained. Not MET.
- **Believed, not captured** (`org-writes.sh` should confirm each once the test org is back):
  - Every answer except the three captured ones: the rate limit's two wordings, the repeated invitation's 201, and the second cancel's 204.
  - Every refusal and its wording, and the scopes.
  - That an expired invitation can't be accepted and can be made again.
  - Which teams an accepted invitation joins after one was deleted.
  - The 202 meaning the conversion is already done.
  - That removal keeps direct grants.
  - All ten operations in `2026-03-10`.
- **Deferred** to the new [membership write extras](../backlog/membership-write-extras.md): forks of private repositories, inviting again at another role or with teams, `remove-member` of a pending invitee, `billing_manager` and `reinstate`, the rate limit's shape (create hit its 422 "well before 50") and the 500 for older organisations, `filled_seats` with expired invitations, the pending invitations' order, email acceptance, and GraphQL `Team.invitations`.

For later cards:

- Card 077 (team writes): a team maintainer adding a non-member invites them. Use `MemberInvited` with `Teams` and map `ErrBlocked` to 422 as `create-invitation` does (`invitationRefusals`). Team invitations are listed from `org_invitation_teams`.
