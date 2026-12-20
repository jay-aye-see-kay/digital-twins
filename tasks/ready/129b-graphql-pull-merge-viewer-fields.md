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

- [ ] The fields implemented or refused with a reason, the ask-then-try relation tested across personas, docs updated, fidelity 0 unexplained, milestone 4 row updated.
