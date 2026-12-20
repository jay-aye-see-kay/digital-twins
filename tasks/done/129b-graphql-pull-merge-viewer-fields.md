# 129b: The viewer's merge and branch fields, over GraphQL

Depends on: 129

## Goal

The viewer-dependent fields card 129 left: `PullRequest.viewerMergeHeadlineText(mergeType:)`, `viewerMergeBodyText(mergeType:)`, `viewerCanUpdateBranch`, `viewerCanMergeAsAdmin`, `viewerCanEditFiles`, `viewerCanApplySuggestion` and `viewerCanDeleteHeadRef`. Each is implemented from the same rules the merge, branch update and branch deletion writes enforce (ask, then try, across personas, as card 129's `TestPullViewerCanAskThenTry`), or answers NOT_IMPLEMENTED with a reason.

## Context

Milestone 4 ([scope](../../docs/milestones-scope.md#milestone-4-pull-requests)), believed throughout (no capture selects these). Card 129 did the rest of the viewer fields ([what the viewer can do](../../docs/graphql-pull-requests.md#what-the-viewer-can-do)) and its helpers are in `internal/github/graphql/resolver_pr_viewer.go`.

- **Merge texts**: the default merge message is `prdomain.PlanMerge`'s; extract it so the field and the merge share one source. Answer NOT_IMPLEMENTED for repository settings other than the defaults (`squash_merge_commit_title` and the like, card 133), a squash with co-authors, `REBASE` and a null `mergeType` (which GitHub resolves to the repository's default method).
- **`viewerCanUpdateBranch`**: `prdomain.PlanBranchMerge` on the branches store, as `updatePullRequestBranch`: false when up to date or the head is gone or the viewer can't push; NOT_IMPLEMENTED where the mutation is (a conflict, a rule on the head branch, a head in a fork).
- **`viewerCanMergeAsAdmin`**, **`viewerCanDeleteHeadRef`**, **`viewerCanEditFiles`**, **`viewerCanApplySuggestion`**: from the merge's bypass rules, `deleteRef`'s, and a push's to the head (`maintainerCanModify` for a fork).

Add capture tasks for anything believed to `tasks/backlog/capture-pull-viewer-fields.md`.

## Done when

- [x] The fields implemented or refused with a reason, the ask-then-try relation tested across personas, docs updated, fidelity 0 unexplained, milestone 4 row updated.

## Outcome

Done 2026-12-20 ([what the viewer can do](../../docs/graphql-pull-requests.md#what-the-viewer-can-do)). No recording selects these fields, so every rule is **believed**; the captures to take are added to [capture-pull-viewer-fields](../backlog/capture-pull-viewer-fields.md).

- GraphQL (`resolver_pr_viewer_merge.go`), 7 `PullRequest` fields:
  - `viewerMergeHeadlineText` and `viewerMergeBodyText(mergeType:)`: `prdomain.MergeText`, taken out of `PlanMerge`, so the field and the merge share one source. `NOT_IMPLEMENTED` without a `mergeType`, for `REBASE`, a method the repository doesn't allow, non-default commit message settings (card 133), a squash with co-authors, a viewer without write, a pull request that isn't open, or a branch that is gone.
  - `viewerCanUpdateBranch`: `PlanBranchMerge`, as `updatePullRequestBranch`. `NOT_IMPLEMENTED` for a fork head, a conflict, a base that is gone, or a head under a review rule.
  - `viewerCanMergeAsAdmin`: admin, open, not a draft, no conflict. `NOT_IMPLEMENTED` on a base without a review rule.
  - `viewerCanEditFiles` and `viewerCanApplySuggestion`: a push to the head (`createCommitOnBranch`). `NOT_IMPLEMENTED` for a fork head (`maintainerCanModify`), a pull request that isn't open, or a protected head below admin.
  - `viewerCanDeleteHeadRef`: `deleteRef`'s `head_ref_deleted` path. `NOT_IMPLEMENTED` for a fork, an open pull request, or a branch another pull request heads or is based on.
- Tests: the five booleans joined `TestPullViewerCanAskThenTry`, `TestPullViewerCanArchived` and `TestPullViewerCanLocked` (8 personas, now 23 field and write pairs), with spot checks; `TestPullViewerMergeText` asks, merges and compares with the merge commit for `MERGE` and `SQUASH`, and checks the refusals.
- The agreement suite's selection, sampling and skipping are unchanged. The 7 fields are declared GraphQL-only in `gqlUnmatched`.
- Fidelity: 0 unexplained, total 95.7%, writes 98.1%, unchanged. Milestone 4: REST 34 of 34 (29 recorded), GraphQL 427 of 522 fields (128 recorded), 30 of 30 mutations; values 62 of 69 matched. Contracts: 30 pass.
