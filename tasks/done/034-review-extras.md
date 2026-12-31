# 034: Pending reviews, file comments and dismissals

Depends on: 029

Needs test org: no. The `review-extras` capture (2026-12-02).

## Goal

Pending reviews, file-level and multi-line review comments, deleting a pending review and dismissing a review behave in the twin as `review-extras` shows, on both APIs and for each viewer.

## Context

Backlog: [review-comment-extras](../backlog/review-comment-extras.md). sandbox-a PR #10 by alpha, probed (REST and GraphQL) as alpha and bravo after each step:

- bravo creates a review with no `event` and one line comment: `PENDING`, `submitted_at` null. bravo reads it; **alpha gets 404** for it. Its comments as bravo. What the PR's `reviews` lists, `reviewThreads`, `updatedAt` and `reviewDecision` show to each viewer.
- bravo submits it 5 s later as `COMMENT` with a new body: `submitted_at` set; `createdAt` against `submittedAt`, and the comment's times.
- admin's file-level comment (`subject_type: file`, `subjectType: FILE`, no line).
- admin's multi-line comment (`start_line` 3 to `line` 5).
- admin's pending review, then `DELETE`d (200 with the review): who saw it, and what remains.
- bravo's `REQUEST_CHANGES`, dismissed by admin with a message: `DISMISSED`, `reviewDecision` after, and the dismissal in the reads.

## In scope

Events (`review_started`/pending, `review_submitted` for a pending one, `review_deleted`, `review_dismissed` if not already there, file-level and multi-line comments), the projection and both APIs, including who may see a pending review. `updatedAt` bumps as captured.

## Done when

- [x] `review-extras` steps match or are declared.
- [x] docs/domain-pull-requests.md is updated with what is captured.

## Outcome

`review-extras` went from 80.9% to 98.1%, with nothing unexplained (3056 diverged values to 304). The total went from 91.8% to 93.0%, measured on main with 035 in it. The lab tells the capture as it happened: bravo's pending review is started at 04:08:49 and submitted at 04:09:11, admin's file-level comment is posted, and admin's pending review is started and deleted. The stand-in from 029 is gone. What GitHub showed is in [domain-pull-requests](../../docs/domain-pull-requests.md#pending-reviews-file-level-comments-and-dismissals), and the events are in [pull-request-events](../../docs/domain-pull-requests.md).

Built:

- **Events**:
  - `review_started` makes a pending review, with an optional body and comments.
  - `review_submitted` with `review` submits a pending review. It takes no comments of its own, and its body replaces the pending one only if given.
  - `review_deleted` deletes a pending review, by its author only, with its comments and the threads they started.
  - An inline comment takes `subject_type: "file"` for a file-level comment. It names a file in the diff and no line.
  - Dismissal and multi-line comments were already modelled.
- **Projection**:
  - `reviews.state` can be `pending`, with `created_at` and a `submitted_at` that is null while pending.
  - `review_comments.published_at` is null until submission.
  - `review_threads.subject_type` stores line or file.
  - Counts, `totalCommentsCount`, `latestReviews`, `reviewDecision` and `updated_at` ignore pending reviews; starting or deleting one bumps nothing. `reviewDecision`'s interface is unchanged.
  - A file thread stays current while its file is in the diff.
- **Visibility** in the reader: a pending review, its threads and its comments are seen only by their author. REST's `pulls/{n}/comments` and `repos/{r}/pulls/comments` hide pending comments even from their author, as captured.
  - Someone else's pending review on `reviews/{id}` is GitHub's 404, which carries a GraphQL `NOT_FOUND` error for the node (`prproj.ErrHidden`, `rest.notFoundNode`). `pulls/get-review`'s 404 now sends an empty `X-Accepted-OAuth-Scopes` (accepted_scopes.txt), as captured.
- **Both APIs**:
  - REST leaves out `submitted_at` while pending.
  - GraphQL's `submittedAt` is null while pending, a review's `publishedAt` is its `createdAt`, and a comment's `publishedAt` is null until submission.
  - `subjectType` reads the thread, so it can be `FILE`.
  - A file-level comment is line 1 on the right side with position 1 and an empty `diff_hunk` in REST. In GraphQL its thread is line 1 and the comment's `line` is null.
- **Tests**: domain rejections (`prdomain/pending_test.go`), the story and oracles in prproj, REST visibility and the file-level shape (`rest/pending_test.go`), and bump cases for the two new events.

Decisions (believed, not captured):

- One pending review per reviewer per pull request (GitHub's 422).
- A pending review can't be edited, dismissed or reacted to. Its comments can't be answered, resolved or deleted alone.
- An empty pending review is allowed.
- A pending review submitted as a comment needs a body or a comment, like any comment review.
- REST's single-comment GET shows a pending comment to its author, though its lists don't. That read wasn't captured.

Declarations: the four that 029 put in `declarations_034_reviews.go` (pending ×3, file-level ×1) are removed. Four remain, none of them a gap in the model:

- GitHub's `review_comments` counter lags, and once counted bravo's pending comment for alpha (new cause `causeReviewCount`).
- A late bump on GraphQL `updatedAt` (`causeAsync`).
- A `latestReviews` order that follows no rule (`causeLatestOrder`; its text in `declarations.go` was made general).
- The node ID inside the 404's error message, which the normaliser doesn't replace (new cause `causeNodeMessage`).

Backlog:

- New idea: [normalise-ids-in-messages](../backlog/normalise-ids-in-messages.md).
- [review-comment-extras](../backlog/review-comment-extras.md) is trimmed to `startSide` and the diff-derived fields.
