# 122: Review mutations over GraphQL

Depends on: none

## Goal

GraphQL's review mutations work on the domain commands REST's review writes already use: `addPullRequestReview`, `submitPullRequestReview`, `deletePullRequestReview`, `dismissPullRequestReview`, `updatePullRequestReview`, `addPullRequestReviewThread`, `addPullRequestReviewThreadReply`, `addPullRequestReviewComment`.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

GraphQL mutations so far: only `convertPullRequestToDraft` and `markPullRequestReadyForReview` ([GraphQL pull requests: draft and ready](../../docs/graphql-pull-requests.md#draft-and-ready)), and milestones 1 and 2's mutations show the established pattern. Share validation with the REST handlers rather than duplicating it; the payload fields go in `fields.txt`. GraphQL error shapes (`errors` with `type`, partial `data`) come from captures where they exist.

## Out of scope

Editing or deleting individual review comments, thread resolution (card 125); lifecycle and merge mutations (123, 124).

## Done when

- [ ] Each mutation implemented, with metamorphic tests that REST and GraphQL agree on what each wrote, an HTTP workflow test, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.
