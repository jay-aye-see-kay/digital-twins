# 125: Thread, comment, file-viewed and archive mutations over GraphQL

Depends on: 122

## Goal

`resolveReviewThread`, `unresolveReviewThread`, `updatePullRequestReviewComment`, `deletePullRequestReviewComment`, `markFileAsViewed`, `unmarkFileAsViewed`, `archivePullRequest` and `unarchivePullRequest` over GraphQL.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Captured: thread resolution and review comment edits don't bump a PR's `updatedAt` (AGENTS.md, facts to pin down). The comment edit and delete domain commands are shared with REST's card 126; build them here if this card goes first. `markFileAsViewed` is per-viewer state (`viewerViewedState` on files); check what `archivePullRequest` is in the pinned schema before modelling it.

## Done when

- [ ] Each mutation implemented, tested, contracts registered, docs updated; milestone 4's 30 mutations all implemented or explicitly refused; fidelity 0 unexplained; milestone 4 row updated.
