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

- [ ] Both REST versions and GraphQL exercise the supported lifecycle. Repeated updates to the same marker do not create extra comments.
- [ ] Insufficient grants and unsupported targets leave no changes. Cross-actor edits follow documented moderation rules or are explicitly unsupported.
