# 130: The rest of milestone 4's GraphQL fields

Depends on: 129

## Goal

Every remaining milestone 4 GraphQL field is implemented or answers `NOT_IMPLEMENTED` for a recorded reason, so the field count reads 522 of 522 or each shortfall is named in the Outcome.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)): after cards 120 to 127 every REST operation and every mutation is implemented or refused by name, but 263 of its 522 GraphQL fields still answer `NOT_IMPLEMENTED` (list them: compare the milestone 4 `in` lines of `docs/scope/graphql.txt` with `internal/github/graphql/fields.txt`; `MILESTONE=4 go run ./cmd/fidelity graphql-coverage` shows what recordings select). The approach is pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from the pinned schema, docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model (answer `NOT_IMPLEMENTED` and say why); leave concrete capture tasks in `backlog/`. No live GitHub calls. Reuse what milestone 2 built for issues wherever the same field exists on `Issue` (card 089 to 101 in `done/`).

What is left after 128 and 129, roughly: rendered text (`bodyHTML`, `bodyText`, `titleHTML`) and `userContentEdits` (milestone 2 renders these for issues); `baseRef`/`headRef`; `participants`, `assignedActors`, suggested reviewers; `closingIssuesReferences` and `Issue.closedByPullRequestsReferences`; the reverse connections `Commit.associatedPullRequests` (REST's card 127 has the rule; then drop its `restUnmatched` line), `Ref.associatedPullRequests`, `Label.pullRequests`, `Milestone.pullRequests`, `User.pullRequests`, `PullRequestCommit.pullRequest`; the `PullRequestThread` type (its `viewerCan*` fields by card 129's rules, `resolver_pr_viewer.go`); the `requestedReviewersEdge` payload fields; `repository` on reviews, comments and threads; URLs and resource paths; and constants or unmodelled features (`canBeRebased`, `isMergeQueueEnabled`, Copilot review fields, `onBehalfOf`, `resolutionReason`, `draftedAt`, `AutoMergeRequest`). If this is too much for one card, do the most consumer-relevant first and leave a ready card for the rest.

## Done when

- [x] The fields implemented or refused with a reason, agreement tests for anything REST also serves, docs updated, fidelity 0 unexplained, milestone 4 row updated.

## Outcome

Done 2026-12-20. 37 more of milestone 4's GraphQL fields are served (GraphQL 464 of 522, from 427), all **believed** ([the rest](../../docs/graphql-pull-requests.md#the-rest); [capture task](../backlog/capture-pull-remaining-fields.md)):

- In [`resolver_pr_remaining.go`](../../internal/github/graphql/resolver_pr_remaining.go): `PullRequest.titleHTML`, `bodyHTML`, `bodyText`, `userContentEdits`, `participants`, `assignedActors`, `suggestedActors`, `baseRef`, `headRef`; `bodyHTML`, `bodyText`, `userContentEdits` and `repository` on `PullRequestReview` and `PullRequestReviewComment`; `PullRequestReviewThread.repository`; the reverse connections `User.pullRequests`, `Label.pullRequests`, `Milestone.pullRequests` (sharing `Repository.pullRequests`' argument handling, now `pullQueryOf` and `pullConnection`, over the new `prproj.Reader.PullsAcross`), `Ref.associatedPullRequests` (a fork's branch `NOT_IMPLEMENTED`) and `Commit.associatedPullRequests` (card 127's rule moved from REST into `prproj.Reader.AssociatedPulls`, which both APIs call; a fork's commit `NOT_IMPLEMENTED` on both).
- In the converters: `checksUrl`, `checksResourcePath`, `revertUrl`, `revertResourcePath`, `isMergeQueueEnabled` (false), the Copilot review fields (false and null), `draftedAt` (`createdAt`), `resolutionReason` (null), `ReviewRequest.asCodeOwner` (false) and `pullRequest`, `PullRequestCommit.pullRequest`.
- Projection: `content_edits` now records pull request body, review and review comment edits (two new columns); a pull request's participants include whoever submitted a review.
- `gh pr status` now gets past `PullRequest.baseRef` and stops at `Ref.branchProtectionRule` (no milestone models branch protection); `TestGhCLI` and the gh differential declaration name it.

Left `NOT_IMPLEMENTED`, each with its reason, for [card 130b](../ready/130b-graphql-pull-last-fields.md) (58 fields): `closingIssuesReferences` and `Issue.closedByPullRequestsReferences`, `PullRequestReview.onBehalfOf`, the suggested reviewer fields and types, the three `requestedReviewersEdge` payload fields, `AutoMergeRequest`'s 7 fields (unreachable: auto-merge is never enabled), `PullRequestTimelineItemsConnection.updatedAt`, and types no served field reaches (`PullRequestThread`, the deprecated timeline's connection and edge, `RequestedReviewerConnection` and edge). `PullRequest.canBeRebased` is card 136's.

Agreement suite: it now selects one more entity, `commit pull requests` (REST `repos/list-pull-requests-associated-with-commit` against `Commit.associatedPullRequests`, in the `pulls` shard), and its `restUnmatched` line is gone; 15 GraphQL-only fields are declared in `gqlUnmatched`. Its sampling and skipping are unchanged. Fidelity: 0 unexplained; offline total 95.7%, writes 98.1%, unchanged (no recording selects these fields); milestone 4 values 62 of 69 matched; not MET. `mise run verify` and `mise run contracts` (30 of 30) pass.
