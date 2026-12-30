# 401: Git, contents and releases

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Refs, objects, contents, branches, commit comments and releases are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `events_ref`, `_gitobject`, `_contents`, `_branch`, `_sync`, `_revert`, `_repo` (but labels and milestones, which are 400's), `_commit_comment`, `_release…`, `heads`, `tag`, `writing`; pushes over git (`gitserve`).

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- Refs, pushes and their checks are done ([396](../done/396-github-thin-path.md#for-the-later-cards)). Left: several refs in one write, which look at the other branches as they are half way through it, contents, branches, commit comments, releases.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
