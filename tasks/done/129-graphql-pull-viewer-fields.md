# 129: What the viewer can do, over GraphQL

Depends on: 128

## Goal

The viewer-dependent fields on `PullRequest`, `PullRequestReview`, `PullRequestReviewComment`, `PullRequestReviewThread` and `PullRequestThread`: `viewerCan*`, `viewerCannotUpdateReasons`, `viewerDidAuthor`, `viewerLatestReview`, `viewerLatestReviewRequest`, `viewerMergeHeadlineText`/`viewerMergeBodyText`, `viewerSubscription`, `viewerCanSubscribe`, `isReadByViewer`.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)): after cards 120 to 127 every REST operation and every mutation is implemented or refused by name, but 263 of its 522 GraphQL fields still answer `NOT_IMPLEMENTED` (list them: compare the milestone 4 `in` lines of `docs/scope/graphql.txt` with `internal/github/graphql/fields.txt`; `MILESTONE=4 go run ./cmd/fidelity graphql-coverage` shows what recordings select). The approach is pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from the pinned schema, docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model (answer `NOT_IMPLEMENTED` and say why); leave concrete capture tasks in `backlog/`. No live GitHub calls. Reuse what milestone 2 built for issues wherever the same field exists on `Issue` (card 089 to 101 in `done/`).

Derive each from the same permission rules the mutations (cards 122 to 125) and REST writes enforce: a `viewerCanX` must say true exactly when the corresponding write would be accepted, so test that relation for every viewer persona (metamorphic: ask, then try). Subscriptions and read state are per-viewer state the twin may not model; if not, `NOT_IMPLEMENTED`, not a guess.

## Done when

- [x] The fields implemented or refused with a reason, the ask-then-try relation tested across personas, docs updated, fidelity 0 unexplained, milestone 4 row updated.

## Outcome

Done 2026-12-20 ([what the viewer can do](../../docs/graphql-pull-requests.md#what-the-viewer-can-do)). No recording selects these fields, so every rule is **believed**; the captures to take are in [capture-pull-viewer-fields](../backlog/capture-pull-viewer-fields.md).

- GraphQL (`resolver_pr_viewer.go`), 32 fields:
  - `PullRequest`: `viewerDidAuthor`, `viewerCanUpdate`, `viewerCannotUpdateReasons`, `viewerCanClose`, `viewerCanReopen`, `viewerCanLabel`, `viewerCanAssign`, `viewerCanReact`, `viewerCanSubscribe`, `viewerSubscription`, `isReadByViewer` (null: no notifications), `viewerLatestReview`, `viewerLatestReviewRequest`, `viewerCanEnableAutoMerge` and `viewerCanDisableAutoMerge`.
  - `PullRequestReview` and `PullRequestReviewComment`: `viewerDidAuthor`, `viewerCanUpdate`, `viewerCannotUpdateReasons`, `viewerCanDelete`, `viewerCanReact`, `viewerCanMinimize` and `viewerCanUnminimize`.
  - `PullRequestReviewThread`: `viewerCanReply`, `viewerCanResolve` and `viewerCanUnresolve`.
  - Each `viewerCan*` comes from the write's own rules (`prdomain.Standing`, `reviewwrite`, the mutations' guards). It is true where the write is accepted and false where it is refused. Where the write's outcome isn't modelled, it answers `NOT_IMPLEMENTED` with the reason:
    - an App's token, and a viewer the owner blocked;
    - a locked reaction without write;
    - auto-merge in a merge state other than `CLEAN`, and `includeStack`;
    - reopening a fork's pull request;
    - pending reviews and comments;
    - an admin editing another's review comment, and a writer editing another's review;
    - deleting a thread root that has replies;
    - minimizing a review or a review comment;
    - replying while a team is asked, or with a pending review on an earlier head;
    - `viewerLatestReview` while the viewer has a pending review;
    - a team's review request, for `viewerLatestReviewRequest` and for a member's `viewerSubscription`.
- `updateSubscription` now takes a pull request (its issue thread).
- Projection: a submitted review subscribes its author, and a review request by name subscribes the reviewer. `Pull.HeadDeleted` is read, for `viewerCanReopen`.
- Left to card [129b](../ready/129b-graphql-pull-merge-viewer-fields.md): `viewerMergeHeadlineText`, `viewerMergeBodyText`, `viewerCanUpdateBranch`, `viewerCanMergeAsAdmin`, `viewerCanEditFiles`, `viewerCanApplySuggestion` and `viewerCanDeleteHeadRef`. `PullRequestThread` is reached by no served field; it is noted in card 130.
- Tests:
  - `TestPullViewerCanAskThenTry`, `TestPullViewerCanArchived` and `TestPullViewerCanLocked`: 8 personas × 18 field and write pairs, each asked and then tried in its own world, in the base world, in an archived repository and in locked conversations. The answer and the write agreed in every case.
  - `TestPullViewerFields`.
- The agreement suite's selection, sampling and skipping are unchanged. The 15 new `PullRequest` fields are declared GraphQL-only in `gqlUnmatched`, with the tests that cover them.
- Fidelity: 0 unexplained, total 95.7%, writes 98.1%, unchanged. Milestone 4: REST 34 of 34 (29 recorded), GraphQL 420 of 522 fields (128 recorded), 30 of 30 mutations; values 62 of 69 matched. Contracts: 30 pass.
