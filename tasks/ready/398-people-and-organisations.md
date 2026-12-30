# 398: People, organisations and teams

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Users, organisations, membership, invitations, teams, blocks and issue types are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `orgdomain`: `events_account`, `_user`, `_profile`, `_social`, `_membership`, `_invitation`, `_team`, `_team_writes`, `_block`, `_issue_type`.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [x] The area's tests are green, over REST and GraphQL.
- [x] None of its state is left in Go maps, but for what the pull request and package domains' old code still asks (below).

## Outcome

**All 41 types of write are checked on the rows**: accounts, organisations and their settings, emails, statuses, follows, keys, social accounts, blocks, memberships, invitations, teams and issue types. The area's 48 red tests are green, and five more that waited in 399's list. It had no follow-up and no deadline. No expected answer of a test changed.

### The shape

- **[`check_account.go`](../../internal/projection/orgproj/check_account.go)**: `self` is the one refusal of who writes what is another user's, and `blockerOf` is who may block for an account.
- **[`check_member.go`](../../internal/projection/orgproj/check_member.go)**: methods of `OrgAccess`: `member`, `checkNotLastOwner`, `checkMayJoin` (blocks), and `invited`, whether an invitation is there and can still be accepted at the write.
- **[`check_team.go`](../../internal/projection/orgproj/check_team.go)**: `inTeam` and `managedTeam` are a write's actor at a team, and `givenRepo` a repository that they may give it. `teamsUnder` is a team with all below it.
- **Pure rules** stay with the content, as `Valid`. The checks of issue types are beside their change.

### What went

Every check of `orgdomain`, with what they asked. The maps of follows, keys, social accounts, primary addresses, flags, blocks, issue types, invitations by email, and the lifetime of an invitation. `TestApplyFailsWhenItHitsNoRow`, as every change has a check in front now.

### How we know

One random stream of writes sent to main's binary and to this one, compared by answer, number, clock and reads, over REST and GraphQL: 198 runs of 240 writes, 13,512 taken and 29,432 refused, and 23 more runs after 406 was merged in. None differed, but in the words below.

In ms a write over `/_twin/events`, main and then now, in an organisation that grows to 200 members and 200 teams: an invitation 1.1 and 1.2, a team 7.7 and 9.0, a team's repository 18 and 20, a block 23 and 22. Most of it is the permissions system, on both.

### Two refusals in other words

Neither can come of an API, which finds the team or the repository first.

- **`team_member_removed` of an organisation that isn't there** names the organisation, and named the team.
- **A repository's name that isn't `owner/name`** is an unknown reference in every type, as `orgdomain` had it and `TestRejectedEvents` expects. In the pull request domain's types it was an invalid value: `InRepo` serves both, and no test of theirs asks.

### For the later cards

- **403 and 404**: the old domain keeps members, teams, who verified an address and collaborators, with their `apply`, as `prdomain` (`ReviewTeam`, `OwnerTeam`, `OwnerByEmail`, `TeamsOf`) and `pkgdomain` (`IsActiveMember`, `OwnsAccount`, `TeamID`) still ask them. They go with the last that asks.
- **404 and 408**: `orgproj.IsOwner` and `OrgAccess.member` are there for a package's access.
- **408**: `orgdomain.Domain.Check` is empty, and there for the interface alone.
