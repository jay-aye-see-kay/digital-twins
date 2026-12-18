# 122b: Threads and replies added to a pending review

Depends on: 122

## Goal

A thread or a reply can join a review that is already pending, over GraphQL (`addPullRequestReviewThread` with `pullRequestReviewId` or for a viewer with a pending review, `addPullRequestReviewThreadReply` and `addPullRequestReviewComment` with `pullRequestReviewId`) and over REST where GitHub allows it (a reply or a review comment while the viewer has a pending review).

## Context

Card 122 built the review mutations on the domain events REST uses. In the domain a pending review gets its comments only when it starts (`prdomain.ReviewStarted`), and `ReviewSubmitted` is refused while the actor has a pending review. So card 122 answers `NOT_IMPLEMENTED` before appending for every write that would add a comment to a pending review ([graphql-pull-requests.md#reviews](../../docs/graphql-pull-requests.md#reviews)). gh's and GitHub's web UI add threads one at a time to a pending review, so a GraphQL review tool needs this.

Add a domain event (for example `review_comment_drafted`: a comment, or a reply to a published thread, added to the actor's pending review), its projection (the comment pending and visible only to its author, published with its review, the thread's `isOutdated` and place rules as for a started review), and use it in the three mutations. Decide from the schema and docs whether a reply while pending joins the pending review (GitHub's UI does) or is refused. Keep the shared refusals in `internal/github/reviewwrite`. Everything here is believed until [the capture task](../backlog/capture-graphql-review-mutations.md) records it.

## Done when

- [ ] The domain event, its projection and the three mutations' pending paths, with tests (handler, refusals appending nothing, agreement after each write, an HTTP workflow), contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.
