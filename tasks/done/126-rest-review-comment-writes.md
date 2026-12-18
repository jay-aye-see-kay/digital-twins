# 126: Edit and delete review comments and reviews over REST

Depends on: 125

## Goal

`pulls/update-review-comment`, `pulls/delete-review-comment` and `pulls/update-review` over REST, on the domain commands card 125 and the review cards built.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Captured where pr-bumps and review-extras recorded edits and deletions; the replay's write ownership (`WriteEffects`, source-aware) should claim them.

## Done when

- [x] The three operations implemented, tested, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Done 2026-12-18 ([REST writes](../../docs/rest-pull-requests.md#writes)). `pulls/update-review-comment`, `pulls/delete-review-comment` and `pulls/update-review` are command handlers (`service_pr_review_comment_write.go`) on the events card 125's GraphQL mutations append, refusing through the same `reviewwrite` rules (`CommentEdit`, `CommentDeletion`, `Edit`), so both APIs refuse the same cases.

- **Captured**: an author's comment edit (`pr-bumps` 271, `bump-timing` 117), review edit (`pr-bumps` 279) and reply deletion (`pr-bumps` 303), with `X-Accepted-OAuth-Scopes: ""`. `WriteEffects` claims `review_comment_edited`, `review_edited` and `review_comment_deleted`; the lab's three `pr-bumps` acts leave the replay (`TestReviewEditOwnership`), and the unsupported baseline lost exactly those three steps.
- **Believed**: the 403 `Must have admin rights to Repository.` for someone else's comment edited without admin or deleted without write (as issue comments), the 404s, `pull_requests=write`. **501**: pending comments and reviews, an admin's edit of someone else's comment, blank bodies, a thread's first comment while it has replies, someone else's review. Backlog: [captures](../backlog/review-comment-edit-captures.md).
- Tests: handler, refusals, spec and contract (`pr_review_comment_write_test.go`), replay ownership, agreement read-back (`TestReviewCommentEditsReadBackAcrossAPIs`), and a workflow, `TestConsumerEditsAndDeletesReviewComments`, registered as a contract (26 pass).
- What the agreement suite selects, samples or skips is unchanged (one new test). Mutants were not run.
- Fidelity: 0 unexplained. `pr-bumps` 400 diverged values (was 512), writes 98.1% (was 97.9%), total 95.7%. Milestone 4: REST 32 of 34 implemented.
