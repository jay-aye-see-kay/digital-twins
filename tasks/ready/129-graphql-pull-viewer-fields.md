# 129: What the viewer can do, over GraphQL

Depends on: 128

## Goal

The viewer-dependent fields on `PullRequest`, `PullRequestReview`, `PullRequestReviewComment`, `PullRequestReviewThread` and `PullRequestThread`: `viewerCan*`, `viewerCannotUpdateReasons`, `viewerDidAuthor`, `viewerLatestReview`, `viewerLatestReviewRequest`, `viewerMergeHeadlineText`/`viewerMergeBodyText`, `viewerSubscription`, `viewerCanSubscribe`, `isReadByViewer`.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)): after cards 120 to 127 every REST operation and every mutation is implemented or refused by name, but 263 of its 522 GraphQL fields still answer `NOT_IMPLEMENTED` (list them: compare the milestone 4 `in` lines of `docs/scope/graphql.txt` with `internal/github/graphql/fields.txt`; `MILESTONE=4 go run ./cmd/fidelity graphql-coverage` shows what recordings select). The approach is pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from the pinned schema, docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model (answer `NOT_IMPLEMENTED` and say why); leave concrete capture tasks in `backlog/`. No live GitHub calls. Reuse what milestone 2 built for issues wherever the same field exists on `Issue` (card 089 to 101 in `done/`).

Derive each from the same permission rules the mutations (cards 122 to 125) and REST writes enforce: a `viewerCanX` must say true exactly when the corresponding write would be accepted, so test that relation for every viewer persona (metamorphic: ask, then try). Subscriptions and read state are per-viewer state the twin may not model; if not, `NOT_IMPLEMENTED`, not a guess.

## Done when

- [ ] The fields implemented or refused with a reason, the ask-then-try relation tested across personas, docs updated, fidelity 0 unexplained, milestone 4 row updated.
