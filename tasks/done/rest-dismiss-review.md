# REST dismiss-review

> `pulls/dismiss-review` over REST: an approval or a request for changes dismissed with a message, read back as DISMISSED everywhere, out of `reviewDecision`, with a `review_dismissed` issue event, replayed against the three recorded PUTs.

Before this card `pulls/dismiss-review` was unimplemented: a dismissal could only be seeded as `review_dismissed`. The domain (`prdomain.ReviewDismissed`: write, an approval or change request not yet dismissed, a message) and the projection (state, `reviewDecision`, the issue event, the review's and the pull request's delayed `updatedAt`) already modelled it.

## Outcome

Implemented in `internal/github/rest/service_pr_review_dismiss.go` ([REST pull requests: writes](../../docs/rest-pull-requests.md#writes)). The command handler authenticates (`writeGate`), finds the pull request (404) and the review as the viewer sees it (the node 404 for someone else's pending review, the plain 404 for an ID that is no review of this pull request), gives the archived 403, names each refusal before appending one `review_dismissed`, and answers from the projection as `pulls/get-review` reads it: `DISMISSED`, the review's own body, `submitted_at` and commit kept. `X-Accepted-OAuth-Scopes` is the captured `""`.

Named 501s before mutation: an `event` other than `DISMISS` (the decoder's refusal), and every refusal no capture shows (a caller without write, the caller's own pending review, a comment-only review, a review already dismissed by hand or as stale, an empty or blank message). Believed: anyone with write may dismiss on a protected branch, since the twin has no dismissal restriction to model.

Metadata: `operations.txt`, `accepted_scopes.txt` (captured), `accepted_permissions.txt` (`pull_requests=write`, believed), `botWrites` (unmodelled), generated ogen code and routes, and the write gate test's body. `WriteEffects` claims `review_dismissed` for `pulls/dismiss-review` (type-wide: no other operation appends it). `testdata/unsupported.txt` lost only `pr-bumps` 351, `review-decision` 88 and `review-extras` 106. No recording or declaration changed.

Tests: `TestPullRequestDismissReview` (the event, the 200 against every viewer's read, the issue event, a second dismissal refused), `TestPullRequestDismissReviewRequestForChanges`, `TestPullRequestDismissReviewRefusals` (each appends nothing; the approval and the pending reviews stand), `TestPullRequestDismissReviewSpec`, `TestPullRequestDismissReviewContract` (pr-bumps 351, review-decision 088, review-extras 106), the agreement suite's `TestReviewDismissReadsBackAcrossAPIs` (every kind of viewer, before and after), the HTTP workflow `TestConsumerDismissesApproval` (bob approves, dana is refused, alice dismisses; REST and GraphQL agree on the review, `reviewDecision` back to `REVIEW_REQUIRED`, `mergeStateStatus` `BLOCKED`, `updatedAt`, and the issue event), and `TestReviewDismissOwnership` and `TestReviewDismissOwnershipReplay` (exactly one lab act left out per recording; the twin's PUT matches its status with no not-implemented; claimed but unserved fails; told by both, the lab's dismissal is refused as already made).

Offline `mise run fidelity`: total 95.6% (unchanged at one decimal; 24,639 → 24,516 diverged values), writes 97.3% → 97.5%, `pr-bumps` 98.7% → 98.8%, `review-decision` 98.8% → 99.0%, `review-extras` 98.0% → 98.2%, 0 unexplained; whole requests exact 4,027 → 4,030. No mutation testing, and no contract registration.

Gaps: GraphQL's `dismissPullRequestReview` is not implemented. Still to capture: the refusals above, the reviewer dismissing their own review, and a branch that restricts dismissals.
