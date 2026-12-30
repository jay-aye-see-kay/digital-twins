# 065: Organisation reads

Depends on: 063

Needs test org: to confirm the believed rules below with recordings: a failed invitation; `?filter=2fa_disabled` as an owner; `since` and `before` on `/user/repos` as a viewer who owns repositories and one who reaches them only by direct grants, with values on either side of `updated_at` and `pushed_at`, and `affiliation` alongside; a read-only member's 404 on a private repository's collaborators (`org-reads` has the private case only); an outside collaborator who isn't also a pending invitee; the order of `/user/memberships/orgs` and `/user/orgs` with more than one row; and a member's GraphQL invitation lists. `org-writes.sh` and `org-users.sh` hold some of these; add the rest there.

## Goal

The organisation reads that milestone 1 lacks are served, and the implemented ones match `org-users` where they don't yet: REST's remaining organisation lists, the four `causeM1` rules, and the GraphQL invitation and organisation fields.

## Context

- Recorded in `org-users` (both versions): `orgs/list` (`GET /organizations`, all of GitHub's organisations from ID 1), `orgs/list-for-user`, `orgs/list-failed-invitations`, `orgs/list-org-roles` (the owner gets 200 with GitHub's predefined roles on the Free plan; members and others get 404), `orgs/get-org-role` (404 for every persona with `organization-roles/1`).
- `internal/fidelity/declarations_049_milestone1.go` declares four `causeM1` rules, each a twin bug in an implemented read:
  - **pending**: a pending invitee (`charlie`) reading their own membership gets 200 `state: pending`; the twin answers 403 (steps 110, 711).
  - **collab**: a non-member's collaborator check or permission read is 403 on GitHub, 404 on the twin (steps 549, 550, 1150, 1151).
  - **scopes**: `X-Accepted-OAuth-Scopes` is missing from the twin's 404 for a private repository's forks and invitations (steps 560, 567, 1161, 1168).
  - **anonRepos**: anonymous repository lists carry `permissions` on the twin, not on GitHub (steps 581, 1182).
- [Domain model](../../docs/domain.md#membership), [REST organisation](../../docs/rest-organisation.md), [GraphQL organisation](../../docs/graphql-organisation.md), [visibility matrix](../../docs/domain.md#visibility-matrix).
- Backlog folded in here (deleted): `user-repos-since-before` (`since` and `before` on `GET /user/repos`, which answer 501 today; card 036's `org-reads` steps 41 to 45 show no time rule: with either, whatever the value, even `nope`, alpha got only `private-collab`, the one repository it reaches only through the organisation's base permission, against all four without them) and the read parts of `record-rest-organisation` (the 2FA filter, a pending invitee's views).

## In scope

- REST: `orgs/list` (the lab tells GitHub's first organisations as recorded, as card 067 does for users: the records the list pages through, no more), `orgs/list-for-user` (public memberships only, except to the user themselves, believed from the docs; check against the recording), `orgs/list-failed-invitations` (empty until card 076 makes failures), `orgs/list-org-roles` and `orgs/get-org-role` (the Free plan's predefined roles as constants from the recording, owner only, 404 to everyone else).
- The four `causeM1` rules fixed in the projection or handlers, with the declarations removed. Check the agreement suite's declared differences (`internal/github/agreement`) for any that encoded the old answer.
- `GET /user/repos?since=&before=`: serve what `org-reads` shows (either parameter keeps only the repositories reached through organisation membership, believed: no time comparison was seen), never a guessed time rule, and say in [REST organisation](../../docs/rest-organisation.md#query-parameters) that it is believed. `GET /orgs/{org}/members?filter=2fa_disabled` (`2fa_insecure` too, if the description has it), believed, from a per-user two-factor state the lab tells (every persona has two-factor on, as far as the test org shows).
- GraphQL: `Organization.repository`, `websiteUrl`, `twitterUsername`, `descriptionHTML`, `isVerified`, `webCommitSignoffRequired`, `viewerCanCreateRepositories`, `viewerCanCreateTeams`, `newTeamUrl` and `newTeamResourcePath`, `teamsUrl` and `teamsResourcePath`, `projectsUrl` and `projectsResourcePath`, `ipAllowList*Setting` and `notificationDeliveryRestrictionEnabledSetting` (constants for the Free plan, documented as such), `OrganizationMemberEdge.hasTwoFactorEnabled`, and the `OrganizationInvitation*` and `RepositoryInvitation*` types reached from `Organization.pendingMembers`/`Repository` where the schema has them. Add each to `fields.txt` and [GraphQL organisation](../../docs/graphql-organisation.md).
- The agreement suite covers what both APIs now serve ([api-agreement](../../docs/api-agreement.md#adding-a-domain)).

## Out of scope

- A page beyond 100 rows of a REST list (needs more than the test org's repositories: `random-world-generator`).
- Writes to membership and invitations (card 076). `Organization.memberStatuses` (card 080, with statuses). Teams (cards 070, 077). The settings fields in `X-Twin-Omitted-Fields` (card 066).

## Done when

- [x] The five REST operations are implemented in both versions and match `org-users`.
- [x] No `causeM1` declaration is left.
- [x] The GraphQL fields above are in `fields.txt`, and the agreement suite compares them.
- [x] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-08, offline from `captures/` and the specs.

- **Five REST operations, both versions, through ogen.** `orgs/list`, `orgs/list-for-user`, `orgs/list-failed-invitations`, `orgs/list-org-roles` and `orgs/get-org-role` (`service_orglists.go`, `roles.go`).
  - `orgs/list`: the lab's new `org-users` chapter tells GitHub's first 30 organisations as recorded, the rows the list pages through and no more. `since` pages by ID.
  - `orgs/list-for-user`: the card's "except to the user themselves" is contradicted by the recording. Every caller, the user included, gets public memberships only, so that is what is served.
  - `orgs/list-failed-invitations` is empty until card 076 makes failures. Owner only (the `requireOwner` helper), 404 to everyone else.
  - Org roles: the Free plan's predefined roles are constants from the recording, owner only, 404 to everyone else. `get-org-role` answers 404 for an ID that isn't one of them.
- **The four `causeM1` rules are fixed and the cause is gone.**
  - pending: a pending invitee reads their own membership (200, `state: pending`).
  - collab: a non-member's collaborator check or permission read is 403 with GitHub's message (`collaboratorsNeedPush`).
  - scopes: `X-Accepted-OAuth-Scopes` is on the 404s (`accepted_scopes.txt`).
  - anonRepos: GitHub, not the twin, was the one sending `permissions` on anonymous org repository lists (`pull: true` and the rest). The twin now sends them on `GET /orgs/{org}/repos` and still not on `GET /repositories`.
  - Agreement: the anonymous `orgRepositories` difference was dropped, and `membershipNotFound` now covers a user asking for their own membership.
- **`GET /user/repos?since=&before=`** keeps only the repositories reached through organisation membership (`MembershipOnly`), with no time comparison: believed, from `org-reads`. With `affiliation` or `type` alongside it is still 501.
- **Two-factor.** It is a new cause, `user_two_factor_set` (`TwoFactorOff`, `Insecure`, `Secure`). It goes in the projection's `two_factor` table and doesn't bump. The story method is `TwoFactor`. In the base world everyone has an authenticator app but Bob (SMS), and Frank and Erin (off), told last. Lab personas turn on TOTP at signup.
  - `?filter=2fa_disabled` and `2fa_insecure` on org members, and `2fa_insecure` on outside collaborators. An owner may filter; a member gets 422.
  - `OrganizationMemberEdge.hasTwoFactorEnabled` is shown to owners only and is null to anyone else.
- **GraphQL Organization fields**: the 17 fields the card names, each in `fields.txt` and in [GraphQL organisation](../../docs/graphql-organisation.md#what-resolves).
  - `websiteUrl` and `twitterUsername` are null, from the world (the world has no blog or Twitter yet), and `isVerified` and `webCommitSignoffRequired` are false.
  - `viewerCanCreateRepositories`: true for an owner; for a member, the organisation's members-can-create setting.
  - `viewerCanCreateTeams` is true for any member.
  - The team and project URLs and paths are built from the login.
  - The IP allow list and notification restriction settings are the Free plan's `DISABLED`, to the owner only (`FORBIDDEN` otherwise).
  - `descriptionHTML` is `<div>`, the escaped text, `</div>`. A description that GitHub would render as links, mentions or emoji (any of `@#:/<>&` or `www.`) is NOT_IMPLEMENTED rather than guessed, and so is an empty one.
  - `Organization.repository` goes through `Query.repository`.
- **Invitation GraphQL types.** `OrganizationInvitation*` and `RepositoryInvitation*` can't be reached from `Organization` or `Repository` in the schema: `pendingMembers` is a `UserConnection`, and the invitation connections hang off `Team` and `Enterprise`. They wait for teams (cards 070 and 077), and nothing here serves them.
- **Agreement.** `orgCols` now pairs `blog` with `websiteUrl`, `twitter_username` with `twitterUsername`, and `is_verified` with `isVerified`. `gqlUnmatched` names the 14 Organization fields REST has no column for, with reasons. The bump test has a two-factor case. Selection, sampling and skips are unchanged (only columns and declared differences moved), so no mutants were run.
- **New declaration.** `causeLegacyAccountNode`: GitHub's oldest organisations keep legacy node IDs (`MDEyOk9yZ2FuaXphdGlvbjE=`-style) in `orgs/list`, 249 values (backlog `graphql-legacy-node-ids.md`). Step 600's weak ETag joins `causeWeakETag`.
- **Docs.** [REST organisation](../../docs/rest-organisation.md), [GraphQL organisation](../../docs/graphql-organisation.md), [domain](../../docs/domain.md), [base world](../../docs/base-world.md), [projection](../../docs/state.md), [fidelity](../../docs/fidelity.md) and [raw captures](../../docs/raw-captures.md) (what `org-users` settled for list-for-user and self-membership).
- **Believed, not captured.** Each would be confirmed by:
  - `since`/`before` on `/user/repos`: as a viewer who owns repositories and one with direct grants, with values either side of `updated_at` and `pushed_at`, and with `affiliation` or `type` alongside;
  - `2fa_insecure` meaning SMS: `?filter=2fa_insecure` as an owner with an SMS-only member;
  - the failed-invitations body: a failed invitation (card 076);
  - `descriptionHTML`: a description with a URL, a mention and an emoji;
  - `viewerCanCreateRepositories` and `viewerCanCreateTeams`: as a member with the members-can-create setting on and off;
  - the IP allow list and notification settings answering `FORBIDDEN` to non-owners: those fields as a member;
  - `Organization.repository` for a missing or hidden repository: as each viewer;
  - a read-only member's 403 on a public repository's collaborator check;
  - anonymous `orgs/list-org-roles`;
  - `hasTwoFactorEnabled` to a non-owner: as a member.
- **Fidelity, milestone 1:**
  - before: REST 30 of 139 implemented, GraphQL 127 of 501 fields; values 156,908 compared, 138,563 matched, 16,602 not implemented, 1,258 fixable, 485 nothing to fix, 0 unexplained;
  - after: REST 35 of 139, GraphQL 145 of 501; values 156,838 compared, 141,943 matched, 13,026 not implemented, 1,383 fixable, 486 nothing to fix, 0 unexplained;
  - fixable rose because `causeM1`'s 124 went and the new legacy node ID cause's 249 came in. `org-users` stands at 90.5%;
  - not MET.
- **Checks.** `go test ./...` passes, `TestGhCLI` and `TestGhDifferential` included. The rest were run by hand: gen, `golangci-lint fmt`, `go mod tidy`, golangci-lint (0 issues) and oxfmt. `mise run fidelity` exits 0.

For later cards:

- REST's `webCommitSignoffRequired` and the other settings stay with card 066. GraphQL's `webCommitSignoffRequired` is a constant `false` here, and card 066 should derive it from the setting.
- Card 076 fills `orgs/list-failed-invitations`.
- Teams (cards 070 and 077) bring the GraphQL invitation types.
- The base world now ends with two-factor events, so seeds that count events shifted.
- REST handlers have a `requireOwner(ctx, x, v, login)` helper.
