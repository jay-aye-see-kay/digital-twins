# 155: Submit and dismiss App reviews

Depends on: 152, 153

## Goal

Support bot review lifecycle commands without silently changing protected-branch outcomes.

## Context

See [review model](../../docs/domain-pull-requests.md), `service_pr_review_create.go`, `mutation_pr_review.go` and `prdomain` pending review ownership. Coordinate with 156 for standing reviews.

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Cover direct submission and pending create, edit, submit and discard; approval, comment and changes requested; dismissal with reason where supported. Distinguish own and other reviews, the PR author, head changes and a fresh token for the same App.
- Use existing review events. Check pending visibility and submitted review reads across REST and GraphQL. Retain explicit refusals for unresolved team-request effects. Until 156 handles an ambiguous protected case, reject it before appending rather than returning a false merge decision.

## Out of scope

Auto-merge, inline thread lifecycle and assuming all App approvals satisfy branch rules.

## Done when

- [ ] Synthetic App reviews round-trip across both APIs, including state, author, commit and timeline. Dismissal is tested independently of stale dismissal on push.
- [ ] Tests cover denied and unsupported paths, pending ownership, human parity and replay. Unresolved semantics are named, not silently treated as success.
