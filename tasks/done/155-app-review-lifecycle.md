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

- [x] Synthetic App reviews round-trip across both APIs, including state, author, commit and timeline. Dismissal is tested independently of stale dismissal on push.
- [x] Tests cover denied and unsupported paths, pending ownership, human parity and replay. Unresolved semantics are named, not silently treated as success.

## Outcome

An App's installation token can review a pull request: `pulls/create-review`, `submit-review`, `update-review`, `dismiss-review` and `delete-pending-review` in both REST versions, and `addPullRequestReview`, `submitPullRequestReview`, `updatePullRequestReview`, `dismissPullRequestReview` and `deletePullRequestReview`. [App writers](../../docs/app-writers.md#reviews) has the contract.

- **Open.** Comment and pending reviews, edits of its own and discards, with `pull_requests:write`. Approvals, requests for changes and dismissals (its own review or another's), only with `contents:write` on both the token and the installation, and a base branch with no review rule.
- **Refused by name, appending nothing.** Any other verdict or dismissal, sent at once or for a pending review (`reviewwrite.AppVerdict`, `AppDismissal`): they ask the token's `contents`, not its role, which `administration:write` raises too. A rule that requires no approval counts as a rule. A review with inline comments or threads (`AppInline`): its threads are 157's.
- **Viewer fields.** A review's `viewerCanUpdate`, `viewerCannotUpdateReasons` and `viewerCanDelete` ask their mutations' own gate and guards for an App.

`app_review_workflow_test.go` runs each write over the public server through both REST versions and GraphQL and reads it back through all three: states, authors, commits, times, the timeline, decisions, two Apps, pending ownership, pushes, stale dismissal apart from dismissal by hand, people's own answers, and replay with the writing tokens revoked. Removing the contents check, the rule check, the inline refusal and pending ownership one at a time each failed it.

**Left for 156: a rule that comes after a verdict.** An App's verdict accepted before its base had a review rule counts under the rule as a person's with write: its approval lets a member merge, its request for changes blocks. The same verdict sent afterwards is refused. No policy was added; `TestAppVerdictBeforeRule` pins what happens, for a new rule and for a change of base.

For later cards: 156 must decide that case besides new verdicts, and `AppDismissal`'s rule check with it. 157 drops `AppInline`; a verdict with threads must still pass `AppVerdict`. No card is made wrong.

Found: `deletePullRequestReview` answers `NOT_FOUND` for a selected `commit`, for people too, though it deleted the review ([backlog](../backlog/deleted-review-payload.md)). Left alone, as people's answers were not to change.

Every App rule here is inferred, none recorded. Agreement selection, sampling and skipping are unchanged.

`mise run verify`, `mise run contracts` (51 of 51) and offline `mise run fidelity` (0 unexplained) passed.
