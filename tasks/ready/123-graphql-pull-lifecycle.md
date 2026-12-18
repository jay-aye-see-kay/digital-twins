# 123: Pull request lifecycle mutations over GraphQL

Depends on: 122

## Goal

`createPullRequest`, `updatePullRequest`, `closePullRequest`, `reopenPullRequest`, `requestReviews`, `requestReviewsByLogin` and `rerequestReviews` work over GraphQL, on the same domain commands as REST's `pulls/create`, `pulls/update` and the reviewer writes.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

`rerequestReviews` has no REST handler yet (REST `pulls/rerequest-reviewers` is card 127); build the domain command here if it isn't there. Fields `updatePullRequest` takes that the twin doesn't model (labels, assignees, milestone, projects) are refused before anything changes unless milestone 2's issue model already supports them.

## Done when

- [ ] Each mutation implemented, tested with REST/GraphQL agreement and an HTTP workflow, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.
