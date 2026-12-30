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

- [x] The area's tests are green, over REST and GraphQL, but for six that wait for 399, 403 and 405 ([which](../done/395-red-tests.md#401-git-and-releases)).
- [x] None of its state is left in Go maps, but what others' old code still asks (below).

## Outcome

**All 26 types of write that were left are checked on the rows**: git objects, contents, branches renamed, merged, synced and reverted, commit comments, releases, their assets, and reactions to both. 59 of the 65 red tests are green.

### The shape

- **Pure rules stay with the content**, as methods that are given facts: `FileCommitted.Fits`, `BranchRenamed.UnruledFor`, `ReleaseWrite.LatestFits`. The checks ask the rows and those. They are beside the change ([`apply_branch.go`](../../internal/projection/prproj/apply_branch.go), `git.go`, `apply_commit_comment.go`), and releases' in [`check_release.go`](../../internal/projection/prproj/check_release.go).
- **A write of contents is the push of its one commit**, in its check too (`checkFileWrite`), and **publishing a release makes its tag** through `checkRefCreated`, so a job's token is asked of it, as main does.
- **Several refs in one write** look at the other branches as they were before all of it (R130). The table `refs_writes` has the first number of a repository's last such write, and `ref_moves`, which was there, has where each branch was. `tipsAsked` puts them together. It replaces `writing.go`.

### What went

The old checks of the area; the maps of commit comments, their reactions, releases' reactions and assets, and which release is the latest; `writing.go`; and `checkMove`, `checkUpdate`, `checkCreation`, `checkTag`, `queueHolds` and `queueHoldsDeletion` of the old domain.

### How we know

One random stream of writes sent to main's binary and to this one, with the answers, numbers and reads compared: 96 runs, about 4,000 writes taken and 10,400 refused, `updateRefs` over GraphQL among them. No difference, but one that is [407](../done/407-all-state-as-rows.md)'s: an asset whose bytes nobody has is refused in other words, as a small blob need no longer be in its event. No API can send one. No expected answer was changed in a test.

Against main, in ms, on a machine with a load of 16: a file written 4.0 for 4.2, a rename 4.0 for 3.6, a ref 4.9 for 4.4, a commit comment 1.05 for 0.85, a release 3.5 for 2.8.

### Least sure of

- **`refs_writes` tells a write by its actor, its second and how many refs it had.** Two alike in one second are told apart by the count alone, as before. A branch that the twin itself moves twice between two refs of one write is taken to have been where it was before the last of them.
- **Contents that aren't base64** are refused after who may write, not before. No API sends any.

### For the later cards

- **403**: `noAutoMergeInto` is only `pr_edited`'s now, and `checkNewBase` has it in SQL (`noQueueForAutoMerge`).
- **405**: `queuedHead`, `checkHeadOwners`, `refuseChange` and `pushAccess` of the old domain are only the queue's now. `prdomain.QueueFits` is the rule of a second queue, which both ask. `checkRuleQueue` in `check_branch.go` is for a rename: 405's own of that name replaces it.
- **406**: the old domain keeps `releases` for the workflows on `release` alone. `ReleaseWrite` and the rows have all of it but what a release was before the write. `movers` is for schedules, and for `trackHeads`.
- **408**: the `apply` of refs, contents and branches keeps the old stores true until the last test that asks them.
