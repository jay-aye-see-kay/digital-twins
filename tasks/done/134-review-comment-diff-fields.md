# 134: A review comment's diff hunk and positions

Depends on: 128b

## Goal

Review comments serve `diffHunk`/`diff_hunk`, `position`, `originalPosition`/`original_position` and a thread's `startSide`, derived from the diff at the commit each comment was made on.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `review-comment-extras` (folded in here):

What card 017 leaves out of reviews and threads (docs/domain-pull-requests.md), after card 034 modelled pending reviews and file-level comments: a thread's `startSide`, and the read-side derivations that need the diff at the commit a comment was made on: `diffHunk`, `position`, `originalPosition` (the closing-down REST fields, `1` for every outdated comment). The stored inputs are there (`review_threads.original_commit_sha`, the commit trees), so 018 and 019 can derive them.

## Done when

- [x] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

- **Already served before this card, and observed where captured:** `diffHunk`/`diff_hunk`, `position`, `originalPosition`/`original_position` (card 017's `read_place.go`, `1` for an outdated comment, observed). How positions are numbered is now in `gitmodel/position.go`, which `locate` and the new placing share. The `diffs` capture (062) observes the numbering for context and removed lines and across hunks, each later `@@` header counted (`code.go` positions 13 and 31). A `\ No newline` line counting is believed.
- **Served, believed:**
  - placing a comment by `position`: REST's deprecated field on `pulls/create-review` and `pulls/create-review-comment`; GraphQL's `addPullRequestReview(comments:)`, and `addPullRequestReviewComment` into a pending review. The handler turns the position into the line and side it names, so the event is the same comment at a line.
  - ranges across the sides: `start_side` other than `side`, stored on the event (`InlineComment.StartSide`) and the thread (`review_threads.start_side`). The start must come at an earlier position. It is read back as REST's `start_side` and GraphQL's `startDiffSide`. The `threads` system follows each end on its own side.
- **Still refused by name:**
  - a `commit_id` other than the head ([134b](../ready/134b-review-comment-other-commit.md), which 131 now depends on);
  - a position that also names a line, range or side, or names no line (a later hunk's header, a `\ No newline` line, past the diff, a file not in it);
  - `comments` and `threads` together;
  - `addPullRequestReviewComment` by position without a pending review.

  Renamed files diff one path ([backlog](../backlog/review-comment-renamed-files.md)).

- **Tests:**
  - `gitmodel` position tests and domain rejections;
  - a projection test of a range across the sides through pushes;
  - REST and GraphQL handler tests (`pr_review_position_test.go`);
  - a workflow test, `TestConsumerCommentsByPosition`, with a contract;
  - in `TestReviewCommentCreateReadsBackAcrossAPIs`, a comment by position and a range across the sides read back across APIs (`start_side` stays compared by the GraphQL tests, as declared).

  The capture tasks are in [review-comment-position-captures](../backlog/review-comment-position-captures.md).

- **Agreement suite:** what it selects, samples and skips is unchanged; one existing read-back test makes two more writes.
