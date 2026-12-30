# 122b: Threads and replies added to a pending review

Depends on: 122

## Goal

A thread or a reply can join a review that is already pending, over GraphQL (`addPullRequestReviewThread` with `pullRequestReviewId` or for a viewer with a pending review, `addPullRequestReviewThreadReply` and `addPullRequestReviewComment` with `pullRequestReviewId`) and over REST where GitHub allows it (a reply or a review comment while the viewer has a pending review).

## Context

Card 122 built the review mutations on the domain events REST uses. In the domain a pending review gets its comments only when it starts (`prdomain.ReviewStarted`), and `ReviewSubmitted` is refused while the actor has a pending review. So card 122 answers `NOT_IMPLEMENTED` before appending for every write that would add a comment to a pending review ([graphql-pull-requests.md#reviews](../../docs/graphql-pull-requests.md#reviews)). gh's and GitHub's web UI add threads one at a time to a pending review, so a GraphQL review tool needs this.

Add a domain event (for example `review_comment_drafted`: a comment, or a reply to a published thread, added to the actor's pending review), its projection (the comment pending and visible only to its author, published with its review, the thread's `isOutdated` and place rules as for a started review), and use it in the three mutations. Decide from the schema and docs whether a reply while pending joins the pending review (GitHub's UI does) or is refused. Keep the shared refusals in `internal/github/reviewwrite`. Everything here is believed until [the capture task](../backlog/capture-graphql-review-mutations.md) records it.

## Done when

- [x] The domain event, its projection and the three mutations' pending paths, with tests (handler, refusals appending nothing, agreement after each write, an HTTP workflow), contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Done 2026-12-18. Everything here is believed, because no capture sends a review mutation.

- Domain: the new `review_comment_drafted` (`prdomain.ReviewCommentDrafted`: review, one `InlineComment`) adds a thread, or a reply to a published comment, to the actor's pending review. Someone else's pending review, or a missing one, is ErrReference. A submitted review is ErrInvalid. A reply to a pending comment (one's own included) is refused, and the places are checked as for `review_started`. The projection inserts the comment pending, under the review's ID (`insertComments`, shared with `insertReview`), and the submission publishes it with the rest. The bump rule is none (believed, as for `review_started`). Mentions are taken from its body. The story builder has `Review.Add`, and the prproj story and the child `updated_at` oracle cover it.
- GraphQL: `addPullRequestReviewThread` with `pullRequestReviewId`, or with `pullRequestId` while the viewer has a pending review, appends it. So do `addPullRequestReviewThreadReply` and `addPullRequestReviewComment`, with `pullRequestReviewId` or while the viewer has a pending review. Decision: a reply joins the pending review, as GitHub's web UI does. The shared refusal is `reviewwrite.Draft`: a submitted review is unrecorded, and a pending review started on an earlier head isn't modelled. GraphQL also refuses another pull request's review or thread with `NOT_IMPLEMENTED`. Someone else's pending review is `NOT_FOUND`.
- REST: unchanged. Its comment endpoints can't name a pending review, and the twin believes GitHub answers 422 "User can only have one pending review per pull request", so a commenter with a pending review still gets the named 501.
- Tests: the domain's rejections and allowances; `TestReviewMutationsGraphQL` (the pending threads and replies, with what bob and alice each see, and refusals that append nothing); `reviewwrite.TestDraft`; a bump agreement case; agreement `TestReviewMutationsReadBackAcrossAPIs` (dana's drafted thread and reply, compared while pending and after submission); the HTTP workflow `TestConsumerReviewsOverGraphQL`, which adds a second thread by the review's ID (its contract limits are updated, 22 of 22 pass).
- Docs: [GraphQL reviews](../../docs/graphql-pull-requests.md#reviews), [domain](../../docs/domain-pull-requests.md#pending-reviews-file-level-comments-and-dismissals), [events](../../docs/domain-pull-requests.md), REST's create-review-comment refusals; [the capture task](../backlog/capture-graphql-review-mutations.md) lists what to record for 122b.

Fidelity (offline) is unchanged: total 95.7%, writes 97.9%, 0 unexplained. Milestone 4's counts are unchanged (209 of 522 fields, 10 of 30 mutations), because the change is to behaviour, not to new fields. The agreement suite's selection, sampling and skipping are unchanged (new cases only), so no mutation run was needed.

For cards 125 and 126: editing or deleting a pending comment (a drafted one included) is still refused. A drafted comment's ID is `ids.Child(seq, 1)`.
