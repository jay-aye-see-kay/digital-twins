# Capture: what the viewer can do on a pull request

> Record GitHub's viewer fields on pull requests, so card 129's believed rules become observed.

Card 129 serves the `viewerCan*`, `viewerCannotUpdateReasons`, `viewerSubscription`, `viewerLatestReview` and `viewerLatestReviewRequest` fields of `PullRequest`, `PullRequestReview`, `PullRequestReviewComment` and `PullRequestReviewThread` from the write rules, all believed. Record, on `ghtwin-lab/sandbox-a` (never as the admin persona), each field as each persona (write, read, an outsider, the App's installation token), then try the write it predicts:

- The App's token: every field (the twin: NOT_IMPLEMENTED, as its pull request writes are), and `viewerSubscription` (the twin: null).
- A locked pull request: `viewerCanReact` for a viewer without write, and whether `addReaction` is then accepted (the twin's write accepts; GitHub's comment rule would refuse: the field is NOT_IMPLEMENTED).
- `viewerCanEnableAutoMerge` on a repository that allows auto-merge, for a pull request that is `BLOCKED`, `UNKNOWN` and `CLEAN` (the twin: false for `CLEAN`, NOT_IMPLEMENTED otherwise).
- `viewerCanReopen` for a closed pull request whose head branch was deleted, whose head is in a fork, and with another open pull request on the same branches.
- An admin editing someone else's review comment (`viewerCanUpdate`, then the write), and a writer editing someone else's review.
- A pending review and its comments: `viewerCanUpdate`, `viewerCanDelete`, `viewerCanReact` and `viewerLatestReview` (the twin: NOT_IMPLEMENTED for the last while one is pending).
- `viewerCanMinimize` on a review and a review comment, then `minimizeComment` on each.
- `viewerCanReply` on a thread while a team is asked to review, and with a pending review started before a push.
- `viewerLatestReviewRequest` for a member of a team asked to review, and `viewerSubscription` for that member (the twin: NOT_IMPLEMENTED for both).
- `viewerSubscription` for a reviewer and for a user asked to review by name (the twin: SUBSCRIBED for both), and after `updateSubscription` on the pull request.

Then turn each believed rule in docs/graphql-pull-requests.md#what-the-viewer-can-do into a replayed recording, or fix the twin.
