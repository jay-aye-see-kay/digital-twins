# Capture review comment positions and ranges across the sides

> Record GitHub's answers for the review comment placements cards 134 and 134b believe: by position, on the old side, across the sides, and on an earlier commit.

Card 134 serves placing a review comment by `position` and ranges across the sides (`start_side` other than `side`) from `pulls/create-review-comment`'s description and the schema; the `diffs` capture (062) settled how positions are numbered for added, context and removed lines across hunks. Capture, with the personas (no new accounts), on one throwaway pull request in `ghtwin-lab` whose file has two hunks, a removed line and no newline at the end:

- `POST .../comments` and `POST .../reviews` with `position` at an added, a context and a removed line, in the second hunk, at the second hunk's `@@` header, at the `\ No newline` line, and past the diff: the answer's `line`, `side`, `position`, `original_position` and `diff_hunk`, or the error.
- `position` together with `line` or `side` (the twin answers 501).
- A range with `start_side: LEFT` and `side: RIGHT`, its start before and after its end in the diff, and `side: LEFT` with a `start_line` and no `start_side` over GraphQL (`addPullRequestReviewThread`; the schema defaults `startSide` to `RIGHT`): `start_side`, `startDiffSide`, `original_start_line`.
- A push after each: whether a `LEFT` start stays put, a `RIGHT` end follows the code, and when the thread goes outdated.
- GraphQL's deprecated `addPullRequestReview(comments:)` and `addPullRequestReviewComment` by position with and without a pending review (the twin refuses the latter without one).
- Card 134b, a `commit_id` (REST) or `commitOID` (GraphQL) of an earlier commit of the pull request, after a push that changes one line and keeps another: for `POST .../comments` and `POST .../reviews` on each line, the comment's `commit_id`, `original_commit_id`, `line`, `original_line`, `position`, `original_position`, `diff_hunk` and outdated state, and the review's `commit_id`; then a line that is only in the head's diff (the twin refuses it, believed 422).
- The same with a commit not in the pull request: the base branch's tip, a commit of another branch, and an unknown SHA (the twin answers 501; believed 422 "commit_id is not part of the pull request").
- A reply (`in_reply_to`, `addPullRequestReviewThreadReply`) whose `commit_id` is an earlier commit: whose commit it is on (the twin answers 501 / `NOT_IMPLEMENTED`).
- A pending review started with an earlier `commit_id`, and one started before a push: submitting it (does the review's `commit_id` move to the head?), and drafting a thread without `commitOID` into it (on the review's commit or the head's?). The twin refuses both.

Then turn the believed rules into captured ones or correct them (`internal/gitmodel/position.go`, `internal/github/reviewwrite`, `internal/eventlog/prdomain/events_comment.go`), and replace each 501 GitHub's answer settles.
