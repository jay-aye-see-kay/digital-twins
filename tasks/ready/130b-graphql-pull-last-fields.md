# 130b: The last of milestone 4's GraphQL fields

Depends on: 130

## Goal

Every milestone 4 GraphQL field card 130 left answering `NOT_IMPLEMENTED` is implemented, ruled out of scope with a reason, or named in the Outcome with its owner, so the count reads 522 of 522 (or the denominator's change is explained).

## Context

Card 130 served 37 more of milestone 4's fields (from 427 to 464 of 522; [the rest](../../docs/graphql-pull-requests.md#the-rest)). Left, all believed where implemented, no live GitHub calls, capture tasks in `backlog/`:

- **Closing references.** `PullRequest.closingIssuesReferences` and `Issue.closedByPullRequestsReferences` (with `userLinkedOnly`, `excludeUserLinked`, `includeClosedPrs`, `orderByState`): GitHub's closing keywords (`close`, `closes`, `closed`, `fix`, `fixes`, `fixed`, `resolve`, `resolves`, `resolved`, then `#N`, `owner/repo#N` or an issue URL) in the body of a pull request against the default branch, plus manual links (not modelled: `NOT_IMPLEMENTED` for `userLinkedOnly: true`). A projection table of references, recomputed when the body or the base changes. Whether merging closes them is a separate backlog question (milestone 2's issue close cause).
- **`PullRequestReview.onBehalfOf`**: the teams a review was requested of that the reviewer satisfied (needs the team request at submission time; the review request tables have it).
- **Suggested reviewers**: `PullRequest.suggestedReviewers`, `suggestedReviewerActors`, `SuggestedReviewer.*`, `SuggestedReviewerActor*`. GitHub's algorithm is blame-based and unpublished: likely stays `NOT_IMPLEMENTED`, say so in the scope rules (`later` with the reason) or model the documented part (recent committers to the changed lines, excluding the author).
- **`requestedReviewersEdge`** on `RequestReviewsPayload`, `RequestReviewsByLoginPayload` and `RerequestReviewsPayload` (a `UserEdge`, card 123's open question: which user it is when several are asked).
- **`AutoMergeRequest.*`** (7 fields): unreachable while no cause enables auto-merge (`autoMergeRequest` is always null; tasks/backlog/auto-merge.md). Mark `later` in `internal/scope/graphql.rules` with that reason, or leave named.
- **`PullRequestTimelineItemsConnection.updatedAt`**: as `IssueTimelineItemsConnection.updatedAt`, what GitHub means by it isn't recorded.
- **Types no served field reaches**: `PullRequestThread` (17 fields; no field of the schema returns it, only `node` with an ID the twin never hands out), `PullRequestTimelineConnection` and `PullRequestTimelineItemEdge` (reached only from the deprecated `PullRequest.timeline`, which is `out`), `RequestedReviewerConnection` and `RequestedReviewerEdge` (reached only from Projects v2's `ProjectV2ItemFieldReviewerValue`). Mark them `out` in `internal/scope/graphql.rules` with these reasons (and regenerate `docs/scope/graphql.txt`), or serve them.
- `PullRequest.canBeRebased` is card 136's; don't duplicate it.

## Done when

- [ ] Each field above served, ruled out with a reason, or owned by a named card; docs and the capture task updated; agreement for anything REST also serves; fidelity 0 unexplained; milestone 4 row updated.
