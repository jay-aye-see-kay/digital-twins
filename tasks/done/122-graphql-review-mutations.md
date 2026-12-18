# 122: Review mutations over GraphQL

Depends on: none

## Goal

GraphQL's review mutations work on the domain commands REST's review writes already use: `addPullRequestReview`, `submitPullRequestReview`, `deletePullRequestReview`, `dismissPullRequestReview`, `updatePullRequestReview`, `addPullRequestReviewThread`, `addPullRequestReviewThreadReply`, `addPullRequestReviewComment`.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

GraphQL mutations so far: only `convertPullRequestToDraft` and `markPullRequestReadyForReview` ([GraphQL pull requests: draft and ready](../../docs/graphql-pull-requests.md#draft-and-ready)), and milestones 1 and 2's mutations show the established pattern. Share validation with the REST handlers rather than duplicating it; the payload fields go in `fields.txt`. GraphQL error shapes (`errors` with `type`, partial `data`) come from captures where they exist.

## Out of scope

Editing or deleting individual review comments, thread resolution (card 125); lifecycle and merge mutations (123, 124).

## Done when

- [x] Each mutation implemented, with metamorphic tests that REST and GraphQL agree on what each wrote, an HTTP workflow test, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Done 2026-12-18, except adding a thread or reply to a review that is already pending, left to [122b](../ready/122b-pending-review-threads.md).

- The eight mutations are in [`mutation_pr_review.go`](../../internal/github/graphql/mutation_pr_review.go): command handlers on the events REST's review writes append (`review_started`, `review_submitted`, `review_deleted`, `review_dismissed`, `review_edited`; a thread reply is a comment-only `review_submitted`, as REST's reply). Payloads come from the projection, including `reviewEdge` and `commentEdge` cursors.
- Shared validation: the new [`internal/github/reviewwrite`](../../internal/github/reviewwrite/reviewwrite.go) holds every not-implemented case REST's review writes had (other commit, request for changes without a body, team asked, places, submission, dismissal, deletion, edit, reply). The REST handlers now use it with their wording unchanged; GraphQL turns the same cases into `NOT_IMPLEMENTED`.
- All believed (no capture sends a review mutation). The author's own approval or request for changes is `UNPROCESSABLE` with REST's captured text. `event: DISMISS`, deprecated position-based comments, a thread without a path, any `pullRequestReviewId` on the thread and comment mutations, and a thread while the viewer has a pending review are `NOT_IMPLEMENTED` before appending.
- Metadata: `fields.txt` (8 mutations and their payload fields), `mutationWrites` (App writes not modelled), scopes (`repo`/`public_repo`), `WriteEffects`.
- Tests: `TestReviewMutationsGraphQL` (events, payloads, 17 refusals appending nothing); agreement `TestReviewMutationsReadBackAcrossAPIs`; HTTP workflow `TestConsumerReviewsOverGraphQL`, registered in `cmd/contracts` (22 of 22 pass). Lint made `reviewsAgree` and `reviewCommentsAgree` take acme/api#7 as a constant. The agreement suite's selection, sampling and skipping are unchanged (new tests only), so there was no mutation run.
- Docs: [GraphQL pull requests: reviews](../../docs/graphql-pull-requests.md#reviews), a pointer in [REST pull requests: writes](../../docs/rest-pull-requests.md#writes).

Fidelity (offline) is unchanged, as no recording sends these mutations: total 95.7%, 0 unexplained. Milestone 4's GraphQL went from 191 to 209 of 522 fields implemented and from 2 to 10 of 30 mutations.

Gaps: [capture-graphql-review-mutations](../backlog/capture-graphql-review-mutations.md) lists what to record. Cards 125 and 126 can reuse `reviewwrite.Edit` for comment edits' refusals.
