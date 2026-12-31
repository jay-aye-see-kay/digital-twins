# Capture: GraphQL pull request lifecycle and review request mutations

> Record card 123's mutations on the test org, so their believed answers become observed.

No capture sends `createPullRequest`, `updatePullRequest`, `closePullRequest`, `reopenPullRequest`, `requestReviews`, `requestReviewsByLogin` or `rerequestReviews`. Record, as alpha on `ghtwin-lab/sandbox-a` (never as the admin persona):

- `createPullRequest` from a branch, with `draft`, and from bravo's fork as `bravo:branch` with and without `headRepositoryId`; the payload, and what `maintainerCanModify` reads for a same-repository head.
- Its refusals: a blank title, a branch that isn't there, an open pull request already joining the branches, a reader opening from the base's own branch.
- `updatePullRequest` with title, body, labels, assignees, milestone (and `milestoneId: null`) and state together: the order of the timeline items, `updatedAt`, and the payload's `actor`. A field at its current value. `baseRefName` changed (the `base_ref_changed` item), `maintainerCanModify` changed.
- Base changes (card 132, all believed), over both `updatePullRequest(baseRefName:)` and REST's `pulls/update` with `base`: a 200 on an open pull request without approvals and the `base_ref_changed` item over both APIs (`previousRefName`, `currentRefName`, REST's fields), its `updatedAt` bump, `commits`, `changed_files` and `mergeable` after it; whether a review thread whose file leaves the diff reads `isOutdated`, and its `original_position` and `diff_hunk` after (the twin keeps the diff it was written on); and the refusals, each the twin answers not implemented: a closed and a merged pull request, a base that isn't there, the head branch itself, `owner:branch`, a base another open pull request from the same head already has, a base that has every commit of the head, and a reader who isn't the author. Above all, with a stale-approval rule on the old or the new base, whether an approval is dismissed (and the `review_dismissed` item's actor and commit), which the twin refuses rather than guess.
- `closePullRequest` on a closed and a merged pull request; `reopenPullRequest` on an open and a merged one.
- `requestReviews` with and without `union`, replacing a user and a team; `requestReviewsByLogin` with `org/slug`; the `requestedReviewersEdge` after asking several.
- `rerequestReviews` of a user who reviewed, one who didn't, one already asked, the author who has commented in a review, and a team.
- Who may not: a reader updating, closing or asking.

Then turn each believed rule in docs/graphql-pull-requests.md#lifecycle-and-review-requests into a replayed recording, or fix the twin.
