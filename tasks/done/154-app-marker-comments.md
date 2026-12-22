# 154: Let Apps maintain PR marker comments

Depends on: 152, 153

## Goal

Create, find, edit and remove a bot-authored PR conversation comment without a proxy.

## Context

Use [issue comments](../done/094-issue-comments.md), `issues/*-comment`, GraphQL `addComment`, `updateIssueComment`, `deleteIssueComment` and the operation matrix in `docs/app-writers.md`.

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Enable the supported PR paths through the normal command handlers and one event log. Check the PR versus plain issue boundary explicitly. Test ownership after fresh token issuance and distinguish same App from a different actor.
- Read the marker back through the other API; verify body, attribution, ordering, timestamps and deletion. Include a human comment that must survive the lifecycle.

## Out of scope

Pinning, reactions, review diff comments and expanding unrelated plain-issue writes.

## Done when

- [x] Both REST versions and GraphQL exercise the supported lifecycle. Repeated updates to the same marker do not create extra comments.
- [x] Insufficient grants and unsupported targets leave no changes. Cross-actor edits follow documented moderation rules or are explicitly unsupported.

## Outcome

An App's installation token can post, edit and delete its own conversation comments on a pull request: `issues/create-comment`, `update-comment` and `delete-comment` in both REST versions, and `addComment`, `updateIssueComment` and `deleteIssueComment`. Nothing else opened. [App writers](../../docs/app-writers.md#marker-comments) has the contract.

- **Lifecycle.** `TestAppMarkerLifecycle` plays a consumer over the public server on `acme/shop#1`, once writing through each REST version and once through GraphQL, with a new token per run: find no marker, post, edit twice, delete, post again. Every write is read back through both REST versions and GraphQL, and the log replays with the writing tokens revoked.
- **Ownership and refusals.** `TestAppMarkerOwnership` and `TestAppMarkerRefusals` try all three writes for each case and check that nothing is appended. Another actor's comment, a locked conversation and a plain issue with `issues:write` are refused by name: what GitHub does there is unknown. `TestAppMarkerModeration` pins that people moderate a bot's comment by the existing rules.
- **`viewerCan*` on an issue comment** answered an App from its role. Each now asks its mutation's own gate and guards: true, false where that is no-grant, or the mutation's `NOT_IMPLEMENTED`. Pin, minimize and react therefore promise nothing. `TestAppCommentViewerCan` asks, then tries the write. A person's answers are unchanged.

The checks themselves are 152's and 153's; only the six table rows, the viewer fields and `writeGateOf` are new code. The tests that opened these writes early now meet them as served: REST's `closedConversationOps()` and GraphQL's `openConversation` leave out what is open.

Found: an App with `issues:write` alone may post but not read the pull request, so `addComment` makes the comment and answers `subject` as `FORBIDDEN` beside it. That follows from the twin's read rule; `TestAppMarkerSubject` pins it. It is inferred, like every App rule here: nothing is recorded.

For later cards: a `viewerCan*` that asks a mutation's guards needs a record of reach of its own (`withReached`), because a query's fields resolve side by side. No later card is made wrong.

Agreement selection, sampling and skipping are unchanged: the suite samples no write by an App here, and no comparison reads an issue comment's `viewerCan*`.

`mise run verify`, `mise run contracts` (51 of 51) and offline `mise run fidelity` (0 unexplained) passed.
