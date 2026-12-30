# 403: Pull requests and reviews

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Pull requests, reviews, threads and review requests are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `prdomain`: `events_pr`, review requests and drafts from `events_meta`, `_pending`, `_comment` (a review's), `_viewed`, `update`, `retarget`, `conversations`, `dismissers`, `standing`.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- `checkNewBase` (`check_merge.go`) is there for `pr_edited`. That file is mostly 405's.
- From [405](../done/405-rules-merges-queue.md#for-the-later-cards): `MayDismiss` is pure and waits for `review_dismissed`; closing, a draft and a new base of a queued pull request are `prdomain.WhileQueued`. From [401](../done/401-git-and-releases.md): `noQueueForAutoMerge` is the old `noAutoMergeInto` over SQL.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

## Out of scope

- Merging, protection and rulesets (405).

## Done when

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
