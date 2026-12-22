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

- [x] Table tests distinguish read-only, PR-write with contents-read, another App, wrong repository, wrong installation and narrowed/revoked grants.
- [x] Denied requests append nothing. Replay of accepted events does not depend on a still-live token. Existing checks, human and repository writes remain green.

## Outcome

An App's comments, reviews and threads are now checked for grant and reach, on both APIs and in the domain. All of those writes stay closed to Apps. [App writers](../../docs/app-writers.md#what-the-code-does-now) has the table of which piece asks what.

- **The API checks the token.** `orgproj.Reader.GrantCovers` adds a selected installation's repositories to the token's own narrowing. REST asks it in `installationGate` for comment, review and review comment writes; GraphQL asks it once the subject is found. Comments on plain issues are refused: the integration's 403 or `FORBIDDEN` without `issues:write`, and "not implemented" with it.
- **The domain checks the event's installation.** `commentAccess`, `reviewAccess` and `threadAccess` ask `BotGrant`, besides the role. Their refusal, `ErrAppPermission`, reads as the integration's on both APIs. `BotLevel` is unchanged.
- **Resolving a thread** needs `contents:write` as well as `pull_requests:write`, on the token and the installation (inferred).

**Testing before enabling.** `f.openToApps(...)` in each API's `app_access_test.go` serves the twin with a copy of `botWrites` or `mutationWrites` that has the named writes open. The table is an argument of the unexported `newAPI`; `New`, which the binary uses, always passes the real one. To enable a write, 154, 155 and 157 change its row and take it out of the `openToApps` calls, which fail for a write already open.

**The base seed changed.** The domain's rule refused it: `acme-reader` reviewed `acme/api#3` with `pull_requests:read`. The App now holds write at that point in the story, and two events at the end of the seed take it down to read, so tests still meet a read-only App. Base IDs are the same; IDs in the layered stories move by two. No other seed, story or recording was refused, and no recording changed.

For later cards:

- An accepted comment by an App still appends and then answers 501 over REST, until 153. The tests here judge accepted writes by their events.
- 154 needn't add the plain issue guard. The domain accepts an App's comment on a plain issue with `issues:write`; only the APIs refuse it.
- 157 has the grants for resolving. It still needs the ownership refusal and `resolvedBy`.
- A new REST conversation operation must be added to `conversationWrite` ([apps_auth.go](../../internal/github/rest/apps_auth.go)); nothing fails if it is forgotten.

Every rule here is believed, none recorded. Agreement selection, sampling and skipping code is unchanged, but the suite's base world has two more events. New backlog idea: [an App's settings writes where it isn't installed](../backlog/app-administration-reach.md), left alone because existing repository writes were not to change.

`mise run verify`, `mise run contracts` and offline `mise run fidelity` (0 unexplained) passed.
