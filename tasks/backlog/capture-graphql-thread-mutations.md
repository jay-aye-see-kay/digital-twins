# Capture: GraphQL thread, comment and viewed-file mutations

> Record card 125's mutations on the test org, so their believed answers become observed.

Only resolving and unresolving a thread by the pull request's author is captured (`pr-bumps` 287 and 295). Record, as alpha and beta on `ghtwin-lab/sandbox-a` (never as the admin persona):

- `resolveReviewThread` and `unresolveReviewThread` by someone with write who isn't the author, by a reader, on a thread already as asked, with `resolutionReason`, and on a thread of the caller's pending review.
- `updatePullRequestReviewComment`: the author's edit (`lastEditedAt`, `editor`, `includesCreatedEdit`, the comment's `updatedAt`), someone else's with write, an admin's edit of someone else's comment, a blank body, a pending comment.
- `deletePullRequestReviewComment`: the author and a writer deleting a reply (the payload's `pullRequestReview` when the review had only that comment), a reader deleting someone else's, a thread's first comment while it has replies (what happens to them), a pending comment.
- `markFileAsViewed` and `unmarkFileAsViewed`: `viewerViewedState` for the marker and for another viewer, after a push that changes the file (`DISMISSED`) and one that doesn't, marking twice, unmarking an unmarked file, a path not in the diff, a reader, and whether the pull request's `updatedAt` moves.
- `archivePullRequest` and `unarchivePullRequest`: below triage, and what archiving changes anywhere a consumer reads (REST, GraphQL, the timeline).
- `disablePullRequestAutoMerge` on a pull request without auto-merge.

Then turn each believed rule in docs/graphql-pull-requests.md#threads-comments-and-viewed-files into a replayed recording, or fix the twin.
