# 123: Pull request lifecycle mutations over GraphQL

Depends on: 122

## Goal

`createPullRequest`, `updatePullRequest`, `closePullRequest`, `reopenPullRequest`, `requestReviews`, `requestReviewsByLogin` and `rerequestReviews` work over GraphQL, on the same domain commands as REST's `pulls/create`, `pulls/update` and the reviewer writes.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

`rerequestReviews` has no REST handler yet (REST `pulls/rerequest-reviewers` is card 127); build the domain command here if it isn't there. Fields `updatePullRequest` takes that the twin doesn't model (labels, assignees, milestone, projects) are refused before anything changes unless milestone 2's issue model already supports them.

## Done when

- [x] Each mutation implemented, tested with REST/GraphQL agreement and an HTTP workflow, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Done 2026-12-18. The seven mutations are in [`mutation_pr_lifecycle.go`](../../internal/github/graphql/mutation_pr_lifecycle.go), on the events REST's writes append: `createPullRequest` (`pr_opened`; `owner:branch` and `headRepositoryId` resolve the fork), `updatePullRequest` (`pr_edited`, then the issue facet's label, assignee and milestone events as `updateIssue`'s, then `pr_closed` or `pr_reopened`, all or none; milestone 2's facet model already supports labels, assignees and milestones on a pull request, so only `projectIds` is refused), `closePullRequest` and `reopenPullRequest`, `requestReviews` and `requestReviewsByLogin` (`pr_review_requested`, and without `union` `pr_review_request_removed` for users not named), and `rerequestReviews` (`pr_review_requested` for a user who has reviewed, whose review ended the request; no new domain event was needed). New shared package [`pullwrite`](../../internal/github/pullwrite/pullwrite.go): REST's fork lookup for `pulls/create` moved there (wording unchanged), plus `Rerequest` and `RerequestTeam`, which card 127's REST `pulls/rerequest-reviewers` should use. All **believed**; no capture sends these mutations ([capture task](../backlog/capture-graphql-pull-lifecycle.md)). `requestedReviewersEdge` is not served.

Tests: `pr_lifecycle_test.go` (handler and refusals, none appending), agreement `TestPullLifecycleMutationsReadBackAcrossAPIs` and `TestReviewRequestMutationsReadBackAcrossAPIs` (new tests; the suite's selection, sampling and skipping are unchanged), the HTTP workflow `TestConsumerPullRequestLifecycleOverGraphQL`, registered in `cmd/contracts` (23 of 23 pass). Docs: [GraphQL lifecycle and review requests](../../docs/graphql-pull-requests.md#lifecycle-and-review-requests) and a pointer in rest-pull-requests.md.

Fidelity unchanged: total 95.7%, writes 97.9%, 0 unexplained. Milestone 4: REST 29 of 34, GraphQL 227 of 522 fields, 17 of 30 mutations.
