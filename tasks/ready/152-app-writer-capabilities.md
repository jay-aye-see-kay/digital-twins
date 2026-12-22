# 152: Separate installation capabilities from repository roles

Depends on: 150, 151

## Goal

Let PR commands evaluate the required App grant without inventing repository contents write access.

## Context

`orgdomain.BotLevel` approximates a repository role. Compare `prdomain.repoAccess`, `orgdomain.CheckActing`, `PermissionOf`, `BotGrant` and `internal/eventlog/prdomain/events_status.go` with the two API gates.

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Trace narrowed token checks through API admission and installation-scoped event validation. Use operation-specific grants and ownership where necessary; preserve the distinction between token authority at request time and deterministic replay of accepted events.
- Cover permission alternatives for PR comments without extending them to plain issues. Preserve existing user checks, installation reach and explicit unsupported defaults. Keep endpoints disabled until their response and command paths are ready.

## Out of scope

Changing BotLevel globally, synthesising collaborator grants, or deciding whether an approval counts.

## Done when

- [ ] Table tests distinguish read-only, PR-write with contents-read, another App, wrong repository, wrong installation and narrowed/revoked grants.
- [ ] Denied requests append nothing. Replay of accepted events does not depend on a still-live token. Existing checks, human and repository writes remain green.
