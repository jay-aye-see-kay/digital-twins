# Capture: the rest of a pull request's GraphQL fields

> Record GitHub's answers for card 130's fields, so its believed rules become observed.

Card 130 serves these from milestone 2's rules, REST's and the schema, all believed ([the rest](../../docs/graphql-pull-requests.md#the-rest)). Record, on `ghtwin-lab/sandbox-a` as the write persona (never the admin persona), on an open pull request with a review, review comments and an edited body:

- `titleHTML` of a title with `<`, `&` and a `#123` reference; `bodyHTML` and `bodyText` of the pull request, a review and a review comment with plain words.
- `userContentEdits` on the pull request after editing the body (and after editing only the title: is that a row?), on a review after `updatePullRequestReview`, on a review comment after `updatePullRequestReviewComment`.
- `participants` of a pull request that someone has only reviewed (approve, and a comment-only review), and of one a user was only asked to review.
- `baseRef` and `headRef` after the head branch is deleted, after the head fork is deleted, and with the base branch renamed.
- `checksUrl`, `checksResourcePath`, `revertUrl` and `revertResourcePath` of an open and a merged pull request.
- `draftedAt` of a comment drafted in a pending review and submitted later (the twin: `createdAt`).
- `Ref.associatedPullRequests` of a branch heading an open and a merged pull request, of a tag, of `main`, and of a fork's branch heading a pull request on its parent.
- `Commit.associatedPullRequests` of a commit on the default branch, on an open pull request's head and on a fork, with `orderBy` `CREATED_AT` and `UPDATED_AT` both ways; compare with REST's `commits/{sha}/pulls`.
- `User.pullRequests`, `Label.pullRequests` and `Milestone.pullRequests` with `states`, `labels`, `baseRefName`, `headRefName` and each `orderBy`, and `User.pullRequests` of a user with pull requests in a private repository the viewer can't read.
- `ReviewRequest.asCodeOwner` with and without a CODEOWNERS file.

Card 130b's fields ([the last fields](../../docs/graphql-pull-requests.md#the-last-fields)):

- `closingIssuesReferences` and `closedByPullRequestsReferences` for a body with each keyword, with and without a colon, upper case, `owner/repo#N` to another repository, an issue URL, `Closes #1, #2`, a keyword in a code span, `#N` of a pull request, and a keyword in a commit message only.
- The same after changing the base to a non-default branch and back, after opening an issue the body already named, and after closing and merging the pull request (with and without `includeClosedPrs`), with `orderByState` over open, closed and merged pull requests, and with `userLinkedOnly` and `excludeUserLinked` after a manual link.
- `onBehalfOf` of a review by a member of an asked team, by a member of its child team, by someone in no asked team, and after the team's request was removed before the review.
- `requestedReviewersEdge` of each review request mutation naming one user, several users, and only teams, and its cursor's shape.
- `PullRequestTimelineItemsConnection.updatedAt` against the pull request's `updatedAt` and its latest item's time.

Then turn each believed rule into a replayed recording, or fix the twin.
