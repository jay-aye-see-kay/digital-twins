# 124: Merge mutations over GraphQL

Depends on: 120, 121

## Goal

`mergePullRequest`, `updatePullRequestBranch`, `revertPullRequest`, `enablePullRequestAutoMerge` and `disablePullRequestAutoMerge` over GraphQL.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Merge and update-branch reuse 120 and 121's machinery. `revertPullRequest` opens a new pull request from a real revert commit. Auto-merge depends on checks and branch protection, which are later milestones: model what the docs determine without them (enable on a mergeable PR with no required checks merges or queues as documented, the `autoMergeRequest` field) and refuse the rest by name; if it can't be done honestly, implement it as explicit `NOT_IMPLEMENTED` with a backlog card and say why in the Outcome.

## Done when

- [ ] Each mutation implemented or honestly refused, tested, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.
