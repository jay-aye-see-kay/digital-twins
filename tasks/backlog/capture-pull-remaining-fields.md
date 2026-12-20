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

Then turn each believed rule into a replayed recording, or fix the twin.
