# 134: A review comment's diff hunk and positions

Depends on: 128b

## Goal

Review comments serve `diffHunk`/`diff_hunk`, `position`, `originalPosition`/`original_position` and a thread's `startSide`, derived from the diff at the commit each comment was made on.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `review-comment-extras` (folded in here):

What card 017 leaves out of reviews and threads (docs/domain-pull-requests.md), after card 034 modelled pending reviews and file-level comments: a thread's `startSide`, and the read-side derivations that need the diff at the commit a comment was made on: `diffHunk`, `position`, `originalPosition` (the closing-down REST fields, `1` for every outdated comment). The stored inputs are there (`review_threads.original_commit_sha`, the commit trees), so 018 and 019 can derive them.

## Done when

- [ ] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.
