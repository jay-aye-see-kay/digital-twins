# 128b: Review threads and stale dismissals in a pull request's timeline

Depends on: 128

## Goal

A pull request's `timelineItems` (and REST's timeline) serve pull requests that have review threads, pending reviews and approvals a push made stale, so a consumer syncing the timeline of an ordinary reviewed pull request gets an answer instead of `NOT_IMPLEMENTED`.

## Context

Card 128 ([Outcome](../done/128-graphql-pull-timeline.md#outcome)) built the timeline but answers `NOT_IMPLEMENTED` for any pull request with review threads (base world api#1, 2, 3, 7, 9 and 10, i.e. most reviewed pull requests), for a pending review, and for an approval a push dismissed as stale. Those are the common case for a consumer, so they come before card 129.

Decide from GitHub's docs, the schema and existing captures (pr-bumps, review-extras and bump-timing read reviews and threads; check whether any recording selects `timelineItems` or REST's timeline on a reviewed pull request) where a `PullRequestReviewThread` sits in `timelineItems` (GitHub lists it as a union member; REST shows `line-commented` items), whether a pending review appears to its author only, and write the stale dismissal as the derived `review_dismissed` event the push causes. Label what isn't captured **believed**; add the captures to [capture-pull-timeline](../backlog/capture-pull-timeline.md). Also do the smaller leftovers if cheap: an empty `itemTypes`, the connection's `updatedAt`, `dismissalMessageHTML`, `pullRequestCommit`; the legacy `timeline` may stay `NOT_IMPLEMENTED` if it needs much more.

No live GitHub calls; follow the pattern and rules of cards 120 to 128.

## Done when

- [x] Base world api#1, 2, 3, 7, 9 and 10's timelines answer over GraphQL and REST, agreeing; refusals that remain are named; tests, contract registered, docs updated, fidelity 0 unexplained, milestone 4 row updated.

## Outcome

Done 2026-12-20 ([the timeline](../../docs/domain-pull-requests.md#the-timeline)). No recording selects a pull request's timeline (no capture does), so every new rule is **believed**; the captures to take are in [capture-pull-timeline](../backlog/capture-pull-timeline.md).

- Projection (`prproj`):
  - A review thread sits just after its root comment's review (`threadSlot`), threads in their root comments' order. A pending review and its threads are listed, but only to their author.
  - More than 249 threads in one review is refused as `ErrUnmodelled`.
  - A stale dismissal (`decision.go`) now writes a derived `review_dismissed` event. Its actor is whoever moved the head, it has no message, its commit is the new tip, and it is dated at the dismissal, the push's lag included.
- GraphQL:
  - `PullRequestReviewThread` items, and `itemTypes: [PULL_REQUEST_REVIEW_THREAD]`.
  - `ReviewDismissedEvent.dismissalMessageHTML` and `pullRequestCommit` were added to `fields.txt`.
- REST:
  - `line-commented` items: `{event, node_id, comments}`, the comments as `pulls/list-review-comments` gives them.
  - A stale dismissal has a null `commit_id`, with its commit at `dismissed_review.dismissal_commit_id`.
- Still `NOT_IMPLEMENTED`, by name:
  - an empty `itemTypes` (every type or none isn't recorded);
  - the connection's `updatedAt`;
  - the legacy `timeline`;
  - `dismissalMessageHTML` for a message that isn't plain text;
  - more than 249 threads in one review.
- Tests:
  - GraphQL `TestPullTimelineThreads` and `TestPullTimelineDismissalMessageHTML`.
  - A REST check that api#1, 2, 3, 7, 9 and 10 give 200 with `line-commented` items.
  - `TestPullTimelineThreadsReadBackAcrossAPIs`, an agreement test that covers a pending review's author and a stale dismissal.
  - The workflow `TestConsumerSyncsThreadedPullRequestTimeline`, registered as a contract.
- The agreement suite's selection changed. The `pull request timeline` entity now compares threaded pull requests item by item; before, it compared them as not implemented on both sides. The entity reads threads by their comments' IDs and the dismissal's commit, and declares `botLogin`. Mutants were not run (the lead runs them).
- Fidelity: 0 unexplained, total 95.7%, writes 98.1%, unchanged (`review-decision` still 0 unexplained). Milestone 4: REST 34 of 34 (29 recorded), GraphQL 388 of 522 fields (128 recorded), 30 of 30 mutations; values 62 of 69 matched. Contracts: 30 pass.
