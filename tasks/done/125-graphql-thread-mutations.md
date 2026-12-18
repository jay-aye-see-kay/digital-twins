# 125: Thread, comment, file-viewed and archive mutations over GraphQL

Depends on: 122

## Goal

`resolveReviewThread`, `unresolveReviewThread`, `updatePullRequestReviewComment`, `deletePullRequestReviewComment`, `markFileAsViewed`, `unmarkFileAsViewed`, `archivePullRequest` and `unarchivePullRequest` over GraphQL.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Captured: thread resolution and review comment edits don't bump a PR's `updatedAt` (AGENTS.md, facts to pin down). The comment edit and delete domain commands are shared with REST's card 126; build them here if this card goes first. `markFileAsViewed` is per-viewer state (`viewerViewedState` on files); check what `archivePullRequest` is in the pinned schema before modelling it.

## Done when

- [x] Each mutation implemented, tested, contracts registered, docs updated; milestone 4's 30 mutations all implemented or explicitly refused; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Done 2026-12-18 ([GraphQL threads, comments and viewed files](../../docs/graphql-pull-requests.md#threads-comments-and-viewed-files)). Milestone 4's 30 in-scope mutations are now all in the field gate, each implemented or refusing every case by name (`enqueuePullRequest` and `dequeuePullRequest` stay "later").

- `resolveReviewThread` and `unresolveReviewThread` append the existing thread events. They are captured (`pr-bumps` 287 and 295), and those two steps are now supported, so the unsupported baseline lost them. A `resolutionReason`, a pending thread and a thread already as asked are `NOT_IMPLEMENTED`.
- `updatePullRequestReviewComment` and `deletePullRequestReviewComment` append `review_comment_edited` and `review_comment_deleted`. The refusals card 126's REST writes will share are in `reviewwrite` (`Resolution`, `CommentEdit`, `CommentDeletion`): a pending comment, an admin's edit of someone else's comment, a blank body, and a thread's first comment while it has replies.
- `markFileAsViewed` and `unmarkFileAsViewed` use the new `pr_file_viewed` and `pr_file_unviewed` events and the `pull_file_views` table. `PullRequestChangedFile.viewerViewedState` is now served: `VIEWED`, `DISMISSED` after a push changes the file's blob, otherwise `UNVIEWED`. Neither event bumps `updatedAt` (believed).
- `archivePullRequest` and `unarchivePullRequest` are `FORBIDDEN` below triage and `NOT_IMPLEMENTED` above it, because no schema field reads an archived pull request. `disablePullRequestAutoMerge` is now gated and is always `NOT_IMPLEMENTED`. All of these are listed in `fidelity.RefusingWrites`.
- Everything except resolving and unresolving is **believed**. Backlog: [capture](../backlog/capture-graphql-thread-mutations.md) and [archived pull requests](../backlog/archived-pull-requests.md).
- Tests:
  - domain rejections and the projection story (`file_view_test.go`)
  - `reviewwrite` tests
  - handler tests (`pr_thread_mutation_test.go`)
  - agreement read-back (`writes_pr_thread_graphql_test.go`) and bump cases for both file events
  - a workflow, `TestConsumerTendsThreadsOverGraphQL`, registered as a contract
- What the agreement suite selects, samples or skips is unchanged. Mutants were not run.
- Fidelity: 0 unexplained. The 2 not-implemented resolve and unresolve values in `pr-bumps` are gone: `pr-bumps` has 512 diverged values (was 514), and total and writes are unchanged at 95.7% and 97.9%. The 25 contracts pass. Milestone 4 now stands at GraphQL 259 of 522 fields and 30 of 30 mutations.
