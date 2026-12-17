# REST delete-pending-review

> `pulls/delete-pending-review` over REST: a pending review deleted by its author with its comments, answered as it was, visible only to its author before deletion and to nobody afterwards, replayed against the recorded DELETE.

Before this card `pulls/delete-pending-review` was unimplemented: a pending review made by `pulls/create-review` could only be deleted by a seeded `review_deleted`. The domain (`prdomain.ReviewDeleted`: the pending review's author; a submitted review refused) and the projection (the review, its comments and their threads removed; no `updatedAt` bump, captured) already modelled it.

## Outcome

Implemented in `internal/github/rest/service_pr_review_delete.go` ([REST pull requests: writes](../../docs/rest-pull-requests.md#writes)). The command handler authenticates (`writeGate`), finds the pull request (404) and the review as the viewer sees it (the node 404 for someone else's pending review, the plain 404 for an ID that is no review of this pull request, or one already deleted), gives the archived 403, refuses a submitted review, reads the review as `pulls/get-review` shows it, and appends one `review_deleted`; the 200 is that read (still `PENDING`, no `submitted_at`). `X-Accepted-OAuth-Scopes` is the captured `public_repo, repo`.

Named 501 before mutation: deleting a submitted review (the description documents a 422 whose message isn't captured). Believed: the author may delete on a locked pull request without write and after the head moved (the domain allows both).

Metadata: `operations.txt`, `accepted_scopes.txt` (captured), `accepted_permissions.txt` (`pull_requests=write`, believed), `botWrites` (unmodelled), generated ogen code and routes. `WriteEffects` claims `review_deleted` for `pulls/delete-pending-review` (type-wide: no other operation appends it). `testdata/unsupported.txt` lost only `review-extras` 79. No recording or declaration changed.

Tests: `TestPullRequestDeletePendingReview` (the event, the 200 as read before, gone for its author, nobody else's reads moved, a new pending review allowed, a second deletion the plain 404), `TestPullRequestDeletePendingReviewBelieved` (locked, after a push), `TestPullRequestDeletePendingReviewRefusals` (each appends nothing; the pending review, its comment and dana's submitted review stand), `TestPullRequestDeletePendingReviewSpec`, `TestPullRequestDeletePendingReviewContract` (review-extras 066 and 079), the agreement suite's `TestReviewDeleteReadsBackAcrossAPIs` (non-authors while pending, every viewer after), the HTTP workflow `TestConsumerDiscardsPendingReview` (alice is refused bob's draft; bob deletes it; REST and GraphQL show nothing of it, `updatedAt` and the review request stand; a fresh draft approved ends the request and makes `reviewDecision` APPROVED), and `TestReviewDeleteOwnership` and `TestReviewDeleteOwnershipReplay` (only 04:10:01 left out; the twin's 066 and 079 match their status with no not-implemented; claimed but unserved fails; told by both, the lab's deletion is refused).

Offline `mise run fidelity`: total 95.6% → 95.7% (24,516 → 24,476 diverged values), writes 97.5% (unchanged at one decimal), `review-extras` 98.2% → 98.4%, 0 unexplained; whole requests exact 4,030 → 4,031. No mutation testing, and no contract registration.

Gaps: GraphQL's `deletePullRequestReview` is not implemented. Still to capture: deleting a submitted review, someone else's pending review, and a locked pull request.
