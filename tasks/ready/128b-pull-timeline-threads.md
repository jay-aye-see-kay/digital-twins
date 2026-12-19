# 128b: Review threads and stale dismissals in a pull request's timeline

Depends on: 128

## Goal

A pull request's `timelineItems` (and REST's timeline) serve pull requests that have review threads, pending reviews and approvals a push made stale, so a consumer syncing the timeline of an ordinary reviewed pull request gets an answer instead of `NOT_IMPLEMENTED`.

## Context

Card 128 ([Outcome](../done/128-graphql-pull-timeline.md#outcome)) built the timeline but answers `NOT_IMPLEMENTED` for any pull request with review threads (base world api#1, 2, 3, 7, 9 and 10, i.e. most reviewed pull requests), for a pending review, and for an approval a push dismissed as stale. Those are the common case for a consumer, so they come before card 129.

Decide from GitHub's docs, the schema and existing captures (pr-bumps, review-extras and bump-timing read reviews and threads; check whether any recording selects `timelineItems` or REST's timeline on a reviewed pull request) where a `PullRequestReviewThread` sits in `timelineItems` (GitHub lists it as a union member; REST shows `line-commented` items), whether a pending review appears to its author only, and write the stale dismissal as the derived `review_dismissed` event the push causes. Label what isn't captured **believed**; add the captures to [capture-pull-timeline](../backlog/capture-pull-timeline.md). Also do the smaller leftovers if cheap: an empty `itemTypes`, the connection's `updatedAt`, `dismissalMessageHTML`, `pullRequestCommit`; the legacy `timeline` may stay `NOT_IMPLEMENTED` if it needs much more.

No live GitHub calls; follow the pattern and rules of cards 120 to 128.

## Done when

- [ ] Base world api#1, 2, 3, 7, 9 and 10's timelines answer over GraphQL and REST, agreeing; refusals that remain are named; tests, contract registered, docs updated, fidelity 0 unexplained, milestone 4 row updated.
