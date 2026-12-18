# 127: The rest of milestone 4's REST operations

Depends on: 123

## Goal

Milestone 4's last REST operations: `pulls/rerequest-reviewers`, `reactions/list-for-pull-request-review-comment`, `reactions/create-for-pull-request-review-comment`, `reactions/delete-for-pull-request-comment`, and `repos/list-pull-requests-associated-with-commit`. After this, REST is 34 of 34 implemented.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Reactions on other reactables are milestone 2's (card 096): reuse them. `list-pull-requests-associated-with-commit` has GitHub-specific rules (a commit on the default branch lists the merged PR that introduced it, otherwise open PRs containing it): implement what the docs say, believed, and note any capture task.

## Done when

- [x] Every milestone 4 REST operation implemented (check with `go run ./cmd/scope summary` and `mise run fidelity`), tested, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Done 2026-12-18 ([REST writes](../../docs/rest-pull-requests.md#writes), [a commit's pull requests](../../docs/rest-pull-requests.md#a-commits-pull-requests)). The three review comment reaction operations were already served (card 096 pulled them forward), so this card added the last two; REST is 34 of 34.

- `pulls/rerequest-reviewers` (`service_pr_rerequest.go`): `pr_review_requested` per user, all or none, refused through `pullwrite.Rerequest` and `pullwrite.RerequestTeam` as GraphQL's `rerequestReviews` is. All believed; 501 for a team, no user named, a user who hasn't reviewed or is already asked, a caller without write, and the domain's refusals.
- `repos/list-pull-requests-associated-with-commit` (`service_commit_pulls.go`, `prproj.PullQuery.Commit`): merged pull requests for a default-branch commit, open and merged otherwise; by commits, merge commit, squash or any of a rebase's commits; oldest first, paginated. All believed; 409 for an empty repository, 501 for an unknown revision and a fork.
- Tests: handler, refusals and spec (`pr_rerequest_test.go`, `commit_pulls_test.go`), agreement read-back (`TestReviewRequestsReadBackAcrossAPIs` now rerequests), the new read listed REST-only in `restUnmatched` (GraphQL's `Commit.associatedPullRequests` isn't served), workflows `TestConsumerRerequestsReview` and `TestConsumerFindsPullRequestsOfCommits`, both registered as contracts (28 pass).
- Backlog: [captures](../backlog/rest-rerequest-and-associated-captures.md).
- What the agreement suite selects, samples or skips is unchanged apart from the one new REST-only declaration. Mutants were not run.
- Fidelity unchanged (no recording sends either operation): 0 unexplained, total 95.7%, writes 98.1%, `pr-bumps` 400 diverged. Milestone 4: REST 34 of 34 (29 recorded), GraphQL 259 of 522 fields, 30 of 30 mutations.
