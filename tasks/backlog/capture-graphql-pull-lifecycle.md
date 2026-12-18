# Capture: GraphQL pull request lifecycle and review request mutations

> Record card 123's mutations on the test org, so their believed answers become observed.

No capture sends `createPullRequest`, `updatePullRequest`, `closePullRequest`, `reopenPullRequest`, `requestReviews`, `requestReviewsByLogin` or `rerequestReviews`. Record, as alpha on `ghtwin-lab/sandbox-a` (never as the admin persona):

- `createPullRequest` from a branch, with `draft`, and from bravo's fork as `bravo:branch` with and without `headRepositoryId`; the payload, and what `maintainerCanModify` reads for a same-repository head.
- Its refusals: a blank title, a branch that isn't there, an open pull request already joining the branches, a reader opening from the base's own branch.
- `updatePullRequest` with title, body, labels, assignees, milestone (and `milestoneId: null`) and state together: the order of the timeline items, `updatedAt`, and the payload's `actor`. A field at its current value. `baseRefName` changed (the `base_ref_changed` item), `maintainerCanModify` changed.
- `closePullRequest` on a closed and a merged pull request; `reopenPullRequest` on an open and a merged one.
- `requestReviews` with and without `union`, replacing a user and a team; `requestReviewsByLogin` with `org/slug`; the `requestedReviewersEdge` after asking several.
- `rerequestReviews` of a user who reviewed, one who didn't, one already asked, and a team.
- Who may not: a reader updating, closing or asking.

Then turn each believed rule in docs/graphql-pull-requests.md#lifecycle-and-review-requests into a replayed recording, or fix the twin.
