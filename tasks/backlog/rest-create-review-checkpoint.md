# REST create-review checkpoint

> Submitted review writes need source-aware replay ownership before enabling the route.

`pulls/create-review` remains unimplemented. `TestSubmittedReviewProjectionAcrossAPIs` exercises a submitted `review_submitted` event through the control plane and checks its review and inline comment through REST and GraphQL; it is **not** a REST write workflow or recorded evidence.

## Replay blocker

`internal/fidelity/writes.go` currently claims entire event types for each operation present anywhere in a recording. `review_submitted` also represents submission of a pending review, review-comment creation and replies, whose API operations are not implemented. Claiming it for `pulls/create-review` therefore suppresses unrelated lab acts. In an offline experiment with that claim and a create handler, `go run ./cmd/fidelity report` failed at `pr-bumps` step 303: `review_comment_deleted` refers to missing comment `118001`. Do not work around this by weakening replay, leaving both copies, or claiming unsupported operations. Preserve each unimplemented write's acts and their dependent IDs while moving only actual create-review acts to replay; cover mixed-source recordings with tests.

## Implementation remaining

- Route and generated REST code, scope and permission metadata, and the handler: authenticate, respect visibility and domain permissions, validate before append, append `ReviewSubmitted` once, and read the answer from the projection. Unmodelled input must be rejected before mutation.
- Recorded submitted cases include approval, comment and change request, inline comments at lines, explicit current-head `commit_id`, and the author's refused self-approval (`pr-bumps` 319). Pending reviews without an event are a separate case and must not silently become submissions.
- Check the semantics of review requests, pending reviews, invalid bodies, diff positions, cross-side ranges, non-head commits and locked conversations rather than dropping input or guessing. The event model places comments on the current diff/head; unsupported states need explicit refusals.
- Add ordinary REST-create-to-GraphQL/REST workflow and refusal/atomicity tests, transition the relevant lab acts without changing recordings, and run targeted replay and regression tests. Register contracts separately as requested by the user.
