# REST create-review

> `pulls/create-review` over REST: submitted reviews with inline comments, pending reviews without an event, the author's refused approval, replayed against every recorded POST.

Before this card `pulls/create-review` was unimplemented. `TestSubmittedReviewProjectionAcrossAPIs` exercises a submitted `review_submitted` event through the control plane and checks its review and inline comment through REST and GraphQL; it is **not** a REST write workflow or recorded evidence.

## Replay ownership resolved

`review_submitted` represents create-review, pending-review submission, standalone review comments and replies. The lab now attributes each such act to its recorded operation in `internal/fidelity/lab/review_sources.go`; missing or ambiguous attribution fails lab construction. `WriteEffects` still lists only implemented writes, and ownership of this event requires both its source operation and its event type to be claimed by an operation sent in the recording. Other event types keep their existing type-wide rules. An act moves only as a whole; other chapters and unimplemented writes remain in the lab.

Offline tests compare the exact removed events in `pr-bumps`, `review-extras` and `diffs`. A **test-only** create-review stand-in replays `pr-bumps` including its inline comments, reply, dependent deletion at step 303, approval, refused self-approval and change request. Tests also check missing and doubled ownership fail. This is not a REST handler or recorded evidence, and no create-review effect is registered in production.

Offline `mise run fidelity`: 95.5% overall, 0 unexplained; `pr-bumps` 98.3% and `review-extras` 97.0%, both 0 unexplained. `go test ./...` and fidelity-package lint passed. No mutation testing or contract registration.

## The work (as checkpointed)

- Route and generated REST code, scope and permission metadata, and the handler: authenticate, respect visibility and domain permissions, validate before append, append `ReviewSubmitted` once, and read the answer from the projection. Unmodelled input must be rejected before mutation.
- Recorded submitted cases include approval, comment and change request, inline comments at lines, explicit current-head `commit_id`, and the author's refused self-approval (`pr-bumps` 319). Pending reviews without an event are a separate case and must not silently become submissions.
- Check the semantics of review requests, pending reviews, invalid bodies, diff positions, cross-side ranges, non-head commits and locked conversations rather than dropping input or guessing. The event model places comments on the current diff/head; unsupported states need explicit refusals.
- Add ordinary REST-create-to-GraphQL/REST workflow and refusal/atomicity tests, register the implemented operation in `WriteEffects`, and run targeted replay and regression tests without changing recordings. Register contracts separately only when requested.

## Outcome

Implemented in `internal/github/rest/service_pr_review_create.go` ([REST pull requests: writes](../../docs/rest-pull-requests.md#writes)). The command handler authenticates (`writeGate`), finds the pull request as the viewer sees it (404), gives the archived 403, and checks the body before it appends. It appends one event: `review_submitted` with an `event`, `review_started` without one. The 200 is read from the projection, as `pulls/get-review` shows the review. The domain's rules are its refusals. The author's approval gives the captured 422 (`prdomain.ErrOwnPull`, `pr-bumps` 319). Every other refusal, and what the event can't hold, is a named 501 before mutation: a non-head `commit_id`, `position`, no `line`, a range across the sides, a `start_side` without `start_line`, a `start_line` below 1, a request for changes with no body, a team asked to review, a locked pull request without write, an empty or off-diff review, and a second review while one is pending.

Pending reviews: the recorded POSTs without an event (`review-extras` 007, 066) become `review_started`, the domain's modelled and captured pending review. They do not become submissions. `WriteEffects` lists `pulls/create-review` for `review_submitted` (source-aware) and `review_started` (type-wide; only those two lab acts). The checkpoint said pending creation was separate. Without it, though, the replay gate fails, because an implemented write answers 501 on a recorded request.

Review requests: a user's review now ends their own review request, in the domain (`ReviewSubmitted.apply`) and the projection (`endOwnReviewRequest`). This is believed, from the description of `pulls/list-requested-reviewers`. It applies to seeded reviews too, so the base world has no standing review request any more: every reviewer asked there reviewed afterwards. Tests that relied on one now make one (`TestPullRequestReviewersRefusals`), or expect none (`TestPullRequestConnections`, #3). The prproj story re-asks carol before withdrawing her request. A team's request is unchanged, and the REST review refuses while one stands (`prproj.Reader.TeamReviewRequested`, ignoring team visibility).

Metadata: `operations.txt`, `accepted_scopes.txt` (captured `""`), `accepted_permissions.txt` (`pull_requests=write`, believed), `botWrites` (unmodelled), generated ogen code and routes. `testdata/unsupported.txt` lost only the 22 create-review steps (diffs 61, merge-gate 111, merge-ok 14 63, pr-bumps 239 311 319 335 343, review-decision 15 23 31 39 47 64 80 113 121, review-extras 7 66 93). No recording or declaration changed.

Tests: `TestPullRequestCreateReview`, `TestPullRequestCreateReviewOwnApproval`, `TestPullRequestCreateReviewRefusals` (every refusal appends nothing), `TestPullRequestCreateReviewSpec`, `TestPullRequestCreateReviewContract` (captures 239, 061, 319), the agreement suite's `TestReviewCreateReadsBackAcrossAPIs`, the HTTP workflow `TestConsumerCreatesReview`, and `TestReviewSourceOwnershipReplay`, now on the real handler (pr-bumps 239, 311, 319, 335, 343, the dependent deletion at 303, and both double-telling and claimed-but-unserved failing).

Offline `mise run fidelity`: 95.5% → 95.6% overall, writes 96.2% → 97.3%, 0 unexplained. `pr-bumps` 98.3 → 98.7%, `review-decision` 96.6 → 98.8%, `diffs` 98.4 → 99.4%, `merge-gate` 98.3 → 98.4%, `merge-ok` 95.3 → 96.5%, `review-extras` 97.0 → 97.7%. The 444 `not implemented: pulls/create-review` divergences are gone, and no new cause appeared. No mutation testing, and no contract registration.

Gaps: the agreement suite compares no pending review yet. REST leaves out `submitted_at` where GraphQL has null, and doesn't list a pending comment, and neither is declared. Still to capture are the refusals listed in the doc, and whether a team member's review ends the team's request.
