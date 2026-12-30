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

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
