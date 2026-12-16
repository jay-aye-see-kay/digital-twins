# REST create-review checkpoint

> Source-aware replay ownership is in place; the REST write remains to be implemented.

`pulls/create-review` remains unimplemented. `TestSubmittedReviewProjectionAcrossAPIs` exercises a submitted `review_submitted` event through the control plane and checks its review and inline comment through REST and GraphQL; it is **not** a REST write workflow or recorded evidence.

## Replay ownership resolved

`review_submitted` represents create-review, pending-review submission, standalone review comments and replies. The lab now attributes each such act to its recorded operation in `internal/fidelity/lab/review_sources.go`; missing or ambiguous attribution fails lab construction. `WriteEffects` still lists only implemented writes, and ownership of this event requires both its source operation and its event type to be claimed by an operation sent in the recording. Other event types keep their existing type-wide rules. An act moves only as a whole; other chapters and unimplemented writes remain in the lab.

Offline tests compare the exact removed events in `pr-bumps`, `review-extras` and `diffs`. A **test-only** create-review stand-in replays `pr-bumps` including its inline comments, reply, dependent deletion at step 303, approval, refused self-approval and change request. Tests also check missing and doubled ownership fail. This is not a REST handler or recorded evidence, and no create-review effect is registered in production.

Offline `mise run fidelity`: 95.5% overall, 0 unexplained; `pr-bumps` 98.3% and `review-extras` 97.0%, both 0 unexplained. `go test ./...` and fidelity-package lint passed. No mutation testing or contract registration.

## Implementation remaining

- Route and generated REST code, scope and permission metadata, and the handler: authenticate, respect visibility and domain permissions, validate before append, append `ReviewSubmitted` once, and read the answer from the projection. Unmodelled input must be rejected before mutation.
- Recorded submitted cases include approval, comment and change request, inline comments at lines, explicit current-head `commit_id`, and the author's refused self-approval (`pr-bumps` 319). Pending reviews without an event are a separate case and must not silently become submissions.
- Check the semantics of review requests, pending reviews, invalid bodies, diff positions, cross-side ranges, non-head commits and locked conversations rather than dropping input or guessing. The event model places comments on the current diff/head; unsupported states need explicit refusals.
- Add ordinary REST-create-to-GraphQL/REST workflow and refusal/atomicity tests, register the implemented operation in `WriteEffects`, and run targeted replay and regression tests without changing recordings. Register contracts separately only when requested.
