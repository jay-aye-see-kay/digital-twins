# 134b: A review comment on a commit other than the head

Depends on: 134

## Goal

A review, or a review comment, whose `commit_id` (GraphQL's `commitOID`) names an earlier commit of the pull request is placed on that commit's diff and read back as GitHub reads it, over REST and GraphQL, instead of the named 501 and `NOT_IMPLEMENTED` cards 134 and earlier answer.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Follow [contracts](../../docs/contracts.md) and [evidence and readiness](../milestones.md#evidence-and-readiness): implement from the pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls.

Card 134 serves `diff_hunk`, `position` and `original_position`, placing by `position` and ranges across the sides, all against the pull request's diff now (merge base to head). `reviewwrite.OtherCommit` refuses any other `commit_id` (`pulls/create-review`, `pulls/create-review-comment`, `addPullRequestReview`, `addPullRequestReviewComment`). The description says the comment is made on the diff of that commit ("the SHA of the commit needing a comment. Not using the latest commit SHA may render your comment outdated if a subsequent commit modifies the line you specify as the position"). What to model:

- The event names the commit (a new field on `InlineComment` or `ReviewStarted`/`ReviewSubmitted`), validated as one of the pull request's commits; the review's own `commit_id` (GitHub's, believed: the commit sent).
- The thread's `original_commit_sha` is that commit, its original diff the merge base to it; `position` and `original_position` per [read_place.go](../../internal/projection/prproj/read_place.go), outdated (`position` 1, believed) when the line changed since.
- `line` and `side` checked against that commit's diff, and `position` placed in it.
- What GitHub answers for a SHA that isn't one of the pull request's commits (believed 422 "commit_id is not part of the pull request"; keep a named 501 until captured).

## Done when

- [x] Served over both APIs, agreeing (agreement suite); refusals that remain named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated; the [capture card](../backlog/review-comment-position-captures.md) lists what to record.

## Outcome

Done 2026-12-20. A review or review comment whose `commit_id` (GraphQL's `commitOID`) is an earlier commit of the pull request is served over both APIs, **believed** (no capture sends one; the capture card lists what to record).

- **Events**: `review_submitted`, `review_started` and `review_comment_drafted` gain `commit` (left out for the head). `prdomain` checks that it is one of the pull request's commits (the head reaches it, the merge base doesn't), and checks each comment's line against that commit's diff (`diffTo`). It refuses a reply naming a commit, and a pending review's submission naming one.
- **Projection**: the review's `commit_id` is the commit sent. A new thread's `original_commit_sha` is that commit, and it is placed at once by the threads system's own code (`refreshThreads`, split out of `runThreads`). A line the later commits kept follows the code to the head, and a changed one is outdated. `DiffPlaceAt` places a position in the commit's diff.
- **Handlers**: `reviewwrite.Commit` replaces `OtherCommit` for `pulls/create-review`, `pulls/create-review-comment`, `addPullRequestReview` and `addPullRequestReviewComment`. `PullHasCommit` reads `pull_commits`. A new `addPullRequestReviewComment` that names its commit may join a pending review of any commit (`reviewwrite.DraftOnCommit`).
- **Still refused by name** (501 / `NOT_IMPLEMENTED`), with the reason documented in each case:
  - a commit that isn't one of the pull request's (believed 422);
  - a reply on another commit;
  - submitting a pending review of an earlier commit;
  - drafting a comment without its own commit into such a review.
- **Tests**:
  - `prdomain`'s `TestReviewOnAnEarlierCommit`;
  - REST and GraphQL handler tests (`pr_review_other_commit_test.go`);
  - the agreement suite's `TestReviewCommentsOnAnEarlierCommitReadBackAcrossAPIs`;
  - the workflow `TestConsumerReviewsAnEarlierCommit`, registered as a contract.
- **Docs**: rest-pull-requests, graphql-pull-requests, and domain-pull-requests ("A comment on an earlier commit").
- **Agreement suite**: one new write test that compares the existing `repository review comments` entity. Nothing changes what the suite selects, samples or skips.
