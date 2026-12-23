# Capture: what the viewer can do on a pull request

> Record GitHub's viewer fields on pull requests, so card 129's believed rules become observed.

Card 129 serves the `viewerCan*`, `viewerCannotUpdateReasons`, `viewerSubscription`, `viewerLatestReview` and `viewerLatestReviewRequest` fields of `PullRequest`, `PullRequestReview`, `PullRequestReviewComment` and `PullRequestReviewThread` from the write rules, all believed. Record, on `ghtwin-lab/sandbox-a` (never as the admin persona), each field as each persona (write, read, an outsider, the App's installation token), then try the write it predicts:

- The App's token: every field (the twin: NOT_IMPLEMENTED, as its pull request writes are), and `viewerSubscription` (the twin: null).
- A locked pull request: `viewerCanReact` for a viewer without write, and whether `addReaction` is then accepted (the twin's write accepts; GitHub's comment rule would refuse: the field is NOT_IMPLEMENTED).
- `viewerCanEnableAutoMerge` on a repository that allows auto-merge, for a pull request that is `BLOCKED`, `UNKNOWN` and `CLEAN` (the twin: true for `BLOCKED`, false for `CLEAN`, NOT_IMPLEMENTED for `UNKNOWN`).
- `viewerCanReopen` for a closed pull request whose head branch was deleted, whose head is in a fork, and with another open pull request on the same branches.
- An admin editing someone else's review comment (`viewerCanUpdate`, then the write), and a writer editing someone else's review.
- A pending review and its comments: `viewerCanUpdate`, `viewerCanDelete`, `viewerCanReact` and `viewerLatestReview` (the twin: NOT_IMPLEMENTED for the last while one is pending).
- `viewerCanMinimize` on a review and a review comment, then `minimizeComment` on each.
- `viewerCanReply` on a thread while a team is asked to review, and with a pending review started before a push.
- `viewerLatestReviewRequest` for a member of a team asked to review, and `viewerSubscription` for that member (the twin: NOT_IMPLEMENTED for both).
- `viewerSubscription` for a reviewer and for a user asked to review by name (the twin: SUBSCRIBED for both), and after `updateSubscription` on the pull request.
- Card 129b's fields, on an open pull request behind its base, one that conflicts, a draft, and a merged one whose head is still there, as write, admin and read: `viewerCanUpdateBranch` (then `updatePullRequestBranch`), `viewerCanMergeAsAdmin` on a protected base with the review missing and with it given, and on an unprotected base (the twin: NOT_IMPLEMENTED), `viewerCanEditFiles` and `viewerCanApplySuggestion` on a closed pull request and on a fork's head with `maintainerCanModify`, and `viewerCanDeleteHeadRef` on an open pull request (the twin: NOT_IMPLEMENTED for each).
- `viewerMergeHeadlineText` and `viewerMergeBodyText` for `MERGE`, `SQUASH` (one commit, several, and commits by other authors) and `REBASE`, with no `mergeType`, as a read viewer, after the merge, and under each non-default `squash_merge_commit_*` and `merge_commit_*` setting (card 133 follows them, believed), and with the method turned off (the twin: NOT_IMPLEMENTED); then merge and compare with the commit.

Then turn each believed rule in docs/graphql-pull-requests.md#what-the-viewer-can-do into a replayed recording, or fix the twin.
