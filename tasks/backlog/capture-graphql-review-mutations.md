# Capture the GraphQL review mutations

> Record real GitHub's answers to card 122's review mutations, all believed so far.

In the test org, as a writer reviewing another persona's throwaway PR, record:

- `addPullRequestReview` without an event, with `threads` (a line, a range, `side: LEFT`), and with each event, including the payload's `reviewEdge` cursor;
- `submitPullRequestReview` by `pullRequestReviewId`, and by `pullRequestId` alone;
- `updatePullRequestReview`, `dismissPullRequestReview`, `deletePullRequestReview` on a pending review;
- `addPullRequestReviewThread` with and without a pending review, and `subjectType: FILE`;
- `addPullRequestReviewThreadReply` with and without `pullRequestReviewId`, and while the replier has a pending review;
- `addPullRequestReviewComment` with `inReplyTo`, with and without `pullRequestReviewId`;
- card 122b's additions to a pending review: `addPullRequestReviewThread` with `pullRequestReviewId`, and with `pullRequestId` while the viewer has a pending review; a reply without `pullRequestReviewId` while pending (the twin believes it joins the pending review, as the web UI's do); a reply in the viewer's own pending thread; a `pullRequestId` other than the review's; a submitted review's ID; a pending review started on an earlier head; whether the drafted comment bumps the PR's `updatedAt` (the twin believes not); and REST's `pulls/create-review-comment` and reply while the caller has a pending review (the twin believes 422 "User can only have one pending review per pull request").

Then record the refusals, with their error `type` and message: the author's `APPROVE` and `REQUEST_CHANGES` (the twin answers `UNPROCESSABLE` "Review Can not approve your own pull request" and "... request changes on ..."), `event: DISMISS`, a stale `commitOID`, `REQUEST_CHANGES` without a body, a reply to a reply, deleting a submitted review, dismissing a comment-only review, a read-only persona's dismissal, editing someone else's review, a blank body or message, someone else's pending review's node ID, an archived repository, and an installation token with and without `pull_requests=write`. Also note whether a pending review's thread or reply bumps the PR's `updatedAt`. Compare with [the twin's rules](../../docs/graphql-pull-requests.md#reviews) before lifting any refusal.
