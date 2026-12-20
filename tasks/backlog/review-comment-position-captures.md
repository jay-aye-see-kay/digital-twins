# Capture review comment positions and ranges across the sides

> Record GitHub's answers for the review comment placements cards 134 and 134b believe: by position, on the old side, across the sides, and on an earlier commit.

Card 134 serves placing a review comment by `position` and ranges across the sides (`start_side` other than `side`) from `pulls/create-review-comment`'s description and the schema; the `diffs` capture (062) settled how positions are numbered for added, context and removed lines across hunks. Capture, with the personas (no new accounts), on one throwaway pull request in `ghtwin-lab` whose file has two hunks, a removed line and no newline at the end:

- `POST .../comments` and `POST .../reviews` with `position` at an added, a context and a removed line, in the second hunk, at the second hunk's `@@` header, at the `\ No newline` line, and past the diff: the answer's `line`, `side`, `position`, `original_position` and `diff_hunk`, or the error.
- `position` together with `line` or `side` (the twin answers 501).
- A range with `start_side: LEFT` and `side: RIGHT`, its start before and after its end in the diff, and `side: LEFT` with a `start_line` and no `start_side` over GraphQL (`addPullRequestReviewThread`; the schema defaults `startSide` to `RIGHT`): `start_side`, `startDiffSide`, `original_start_line`.
- A push after each: whether a `LEFT` start stays put, a `RIGHT` end follows the code, and when the thread goes outdated.
- GraphQL's deprecated `addPullRequestReview(comments:)` and `addPullRequestReviewComment` by position with and without a pending review (the twin refuses the latter without one).
- Card 134b: a `commit_id` of an earlier commit of the pull request, and of a commit not in it: the comment's `commit_id`, `original_commit_id`, `position` and outdated state, or the error.

Then turn the believed rules into captured ones or correct them (`internal/gitmodel/position.go`, `internal/github/reviewwrite`, `internal/eventlog/prdomain/events_comment.go`), and replace each 501 GitHub's answer settles.
