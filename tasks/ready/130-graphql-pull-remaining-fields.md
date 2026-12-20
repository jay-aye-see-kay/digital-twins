# 130: The rest of milestone 4's GraphQL fields

Depends on: 129

## Goal

Every remaining milestone 4 GraphQL field is implemented or answers `NOT_IMPLEMENTED` for a recorded reason, so the field count reads 522 of 522 or each shortfall is named in the Outcome.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)): after cards 120 to 127 every REST operation and every mutation is implemented or refused by name, but 263 of its 522 GraphQL fields still answer `NOT_IMPLEMENTED` (list them: compare the milestone 4 `in` lines of `docs/scope/graphql.txt` with `internal/github/graphql/fields.txt`; `MILESTONE=4 go run ./cmd/fidelity graphql-coverage` shows what recordings select). The approach is pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from the pinned schema, docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model (answer `NOT_IMPLEMENTED` and say why); leave concrete capture tasks in `backlog/`. No live GitHub calls. Reuse what milestone 2 built for issues wherever the same field exists on `Issue` (card 089 to 101 in `done/`).

What is left after 128 and 129, roughly: rendered text (`bodyHTML`, `bodyText`, `titleHTML`) and `userContentEdits` (milestone 2 renders these for issues); `baseRef`/`headRef`; `participants`, `assignedActors`, suggested reviewers; `closingIssuesReferences` and `Issue.closedByPullRequestsReferences`; the reverse connections `Commit.associatedPullRequests` (REST's card 127 has the rule; then drop its `restUnmatched` line), `Ref.associatedPullRequests`, `Label.pullRequests`, `Milestone.pullRequests`, `User.pullRequests`, `PullRequestCommit.pullRequest`; the `PullRequestThread` type (its `viewerCan*` fields by card 129's rules, `resolver_pr_viewer.go`); the `requestedReviewersEdge` payload fields; `repository` on reviews, comments and threads; URLs and resource paths; and constants or unmodelled features (`canBeRebased`, `isMergeQueueEnabled`, Copilot review fields, `onBehalfOf`, `resolutionReason`, `draftedAt`, `AutoMergeRequest`). If this is too much for one card, do the most consumer-relevant first and leave a ready card for the rest.

## Done when

- [ ] The fields implemented or refused with a reason, agreement tests for anything REST also serves, docs updated, fidelity 0 unexplained, milestone 4 row updated.
