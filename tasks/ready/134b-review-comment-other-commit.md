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

- [ ] Served over both APIs, agreeing (agreement suite); refusals that remain named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated; the [capture card](../backlog/review-comment-position-captures.md) lists what to record.
