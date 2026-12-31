# 090: Issue types

Depends on: none

Needs test org: to record GraphQL `createIssueType`'s permitted case (admin's token lacked the scope in card 050's part 1; it needs `write:org`, or `admin:org` if that is what GitHub asks), and every operation as an App's installation.

Shared files: `internal/eventlog/orgdomain` (a new `events_issue_type.go`), `internal/projection/orgproj` (a new `schema_issue_type.go`), `operations.txt`, `graphql/fields.txt`, `accepted_scopes.txt`, `accepted_permissions.txt`, `botWrites`, `mutationWrites`, `fieldScopes`, `WriteEffects`. Card 089 runs beside this one and touches `prdomain` and `prproj`, not these.

## Goal

An organisation's issue types can be listed, created, updated and deleted over REST and GraphQL, and read from the repository and the viewer, so issues can be given a type once cards 091 and 092 are in.

## Context

- Issue types belong to the organisation, not to issues: on the Free plan an organisation has GitHub's defaults (`Task`, `Bug`, `Feature`) and its owners manage them. A user account has none: `GET /user/issue-types` answers 403 "Must have admin rights to Repository." (card 050, captured), which is why its create, update and delete are `out` ([milestone scopes](../../docs/milestones-scope.md#milestone-2-issues)).
- Recorded: `issues-rest`'s "issue types" section (create, update, assign to an issue, delete; both versions) and `issues-graphql`'s "issue types" (`createIssueType` refused for want of a scope, `updateIssueType`, `deleteIssueType`, `Organization.issueTypes`, `Repository.issueTypes`). The values are under `causeM2` in `declarations_050_milestone2.go`.
- The write pattern: [event log: the pieces every write uses](../../docs/writes.md#the-pieces-every-write-uses), and [server: Apps](../../docs/server.md#apps) for `botWrites` and `mutationWrites`. An organisation-level write as an App is `organization_administration` or `issue_types` (believed from the description's permissions; check `x-github` in `specs/github`).

## In scope

- Events `issue_type_created`, `issue_type_updated`, `issue_type_deleted` (owner of the organisation; name unique per organisation, case-insensitive, believed), and the organisation's default types made by a system when it is created (as `prproj`'s `default_labels` makes a repository's labels; dates and IDs as the captures show).
- REST: `orgs/list-issue-types`, `orgs/create-issue-type`, `orgs/update-issue-type` (PUT, the whole type), `orgs/delete-issue-type`, `repos/list-issue-types` (the owner's types the viewer may see, enabled only, believed), `users/list-issue-types-for-authenticated-user` (the recorded 403). Bodies, 422s and 404s as recorded, in both versions.
- GraphQL: `IssueType` (`id`, `name`, `description`, `color`, `isEnabled`; `issues` is card 093's), `IssueTypeConnection` and `IssueTypeEdge`, `Organization.issueTypes`, `Repository.issueTypes`, `Repository.issueType`, `User.issueTypes` as GitHub answers it for a user, and the mutations `createIssueType`, `updateIssueType`, `deleteIssueType` with their payloads.
- Deleting a type in use clears it from its issues (believed): record the rule in the doc so card 091 implements the issue side.
- `WriteEffects` lines; the lab drops the acts the replay now sends. Agreement: `writes_issue_type_test.go`, and the type as an entity compared between REST and GraphQL.
- Docs: a section in `docs/domain-issues.md` (card 089 makes the file; if 089 isn't merged yet, add the section in [domain](../../docs/domain.md#organisation-domain) and move it after) and the REST and GraphQL organisation docs.

## Out of scope

- Giving an issue a type (cards 091 and 092: `type` on create and update, `updateIssueIssueType`) and the timeline's type events (card 100). Issue fields and `IssueType.pinnedFields` (later).

## Done when

- [x] The six REST operations, the three mutations and the `IssueType` fields are implemented; their recorded steps replay and match, or each remaining divergence is declared with its cause.
- [x] `TestWriteEffects` covers the new lines, and the agreement suite reads each write back through the other API.
- [x] No new unexplained divergence, and `mise run verify` passes.

## Outcome

Done 2026-12-09, offline from `captures/` (`issues-rest`' and `issues-graphql`'s issue type sections) and the specs. Every recorded issue type step replays and matches but `issues-graphql` 117 and 118 (`updateIssueIssueType`, card 092's), which stay under card 050's blanket declaration.

- **Model** (`internal/eventlog/orgdomain/events_issue_type.go`). `issue_type_created {org, name, description, color, enabled}`, `issue_type_updated {org, type (current name), name?, description?, color?, enabled?}` and `issue_type_deleted {org, type}`, each by an active owner.
  - Refusals: an empty name, or one over 50 characters (believed), is `ErrInvalid`, as is a colour outside GitHub's eight. A name already taken in the organisation, in any case (believed), is `ErrExists`. No such type is `ErrReference`.
  - Defaults: GitHub's Task (yellow), Bug (red) and Feature (blue) come with `org_created`, with no event of their own. Their IDs are children of `org_created`'s sequence, and in the projection they are dated 2 s after the organisation (captured). A created type's ID is its event's first child, so ordering by ID is creation order.
  - Believed: a create's default colour is gray. No limit on how many types an organisation may have is modelled.
- **Projection.** The table is `orgproj`'s `issue_types` (`schema_issue_type.go`, `apply_issue_type.go`, `read_issue_type.go`), unique on `(org_id, name_key)`. None of the three events bumps anything (`issueTypeBumpRules`).
- **REST, both versions** (`service_issue_type.go`): all six operations.
  - An organisation's list is for its active members (captured). Anyone else gets a 404, and an anonymous caller a 401.
  - Create, update (PUT) and delete are for owners; anyone else gets a 404. Create answers 200 with a strong ETag and private caching (captured). A body missing a required key gets GitHub's schema wording, "object is missing required key: is_enabled" (captured).
  - A repository's list gives the owner's enabled types to a signed-in viewer who can read the repository. An anonymous caller gets a 404, even on a public repository (captured). A user's repository has none (believed).
  - `/user/issue-types` is a 403 "Must have admin rights to Repository." (captured).
  - A name that is taken or refused answers 501, because GitHub's 422 wasn't recorded. A PUT's null colour keeps the type's colour (believed).
- **GraphQL** (`resolver_issue_type.go`, `mutation_issue_type.go`).
  - Served: `IssueType` (`id` `IT_`, also through `node(id:)`, plus `name`, `description`, `color` and `isEnabled`), the connection and its edge, `Organization.issueTypes`, `Repository.issueTypes` and `Repository.issueType(name:)`, and the three mutations.
  - The connections are ordered by creation or by `NAME`, and page by position (believed).
  - Not implemented, conservatively, because GitHub's answers weren't recorded:
    - `Organization.issueTypes` for a non-member is `NOT_IMPLEMENTED`;
    - `User.issueTypes` is left gated, although the card asked for it "as GitHub answers it for a user", which no capture shows;
    - `createIssueType` with a user's `ownerId` is `NOT_IMPLEMENTED`;
    - a name that is taken or refused is `NOT_IMPLEMENTED`.
  - Captured: `createIssueType` needs `admin:org` or `user` (`fieldScopes`; believed for update and delete). A member who isn't an owner gets `FORBIDDEN` (believed).
- **Apps** (believed, from the specs' permissions): `issue_types` read for the lists and `Organization.issueTypes`, write for the writes. All three writes are `unmodelled` in `botWrites` and `mutationWrites` (501 or `NOT_IMPLEMENTED` for an App holding the permission, 403 for one without it). `accepted_scopes.txt` and `accepted_permissions.txt` each gain their own card 090 block.
- **New SQL reads and their scoping.**
  - `Reader.IssueTypes(orgID, enabledOnly)`, `IssueTypeByID(orgID, id)` and `IssueTypeByName(orgID, name)` read `issue_types` only. They are keyed by an organisation ID that every caller first gets from a viewer-scoped read:
    - `OrgByLogin` or `OrgByID` with the viewer, plus the membership or ownership check, for the organisation's routes and fields and for `node(id:)`;
    - `RepoByID` or REST's repository lookup with the viewer, for the repository's.
  - A private repository's types are therefore unreadable to anyone who can't read the repository. charlie, an outside collaborator, gets the organisation's list as a 404 (captured).
  - The projection's writes find the organisation through `orgIDOf` (login, kind `Organization`). That is apply-side and not a viewer read.
- **For cards 091 and 092: linking an issue's type.**
  - Give `prproj`'s issue row a nullable `type_id` holding `issue_types.id`. No foreign key is needed across modules, and nothing here touches 089's tables.
  - At the write, resolve the name with `orgdomain.Domain.IssueType(owner, name)`, which returns `{ID, Name, Enabled}` and false for a user's repository or an unknown name. Refuse a disabled type.
  - Read the type for REST's `type` (the `issue-type` schema, now served whole) and GraphQL's `issueType` with `orgproj.Reader.IssueTypeByID(orgID, typeID)` and `issueTypeModel`.
  - Card 091 implements the documented rule in `docs/domain.md#issue-types`: a `prproj` handler on `issue_type_deleted` sets `type_id` to NULL on that organisation's issues holding the deleted ID, to be resolved before the row goes (believed). Disabling a type leaves it on its issues.
  - That section should move into `docs/domain-issues.md` once 089 creates the file.
- **Fidelity.**
  - `WriteEffects` gains the six writes in its own block.
  - The new `declarations_090_issue_types.go` adds `causeNodeMessage` for `issues-graphql` step 120, whose `NOT_FOUND` message embeds GitHub's node ID.
  - Card 050's milestone 2 blanket now leaves out the issue type requests and GraphQL steps (`NotRequest`, and a new `NotSteps` field on `declared`), so they must match.
  - `mise run fidelity`'s milestone 2 block:

```
  2 Issues: not met
      REST operations   65 in scope: 15 implemented, recorded 65 in 2022-11-28, 64 in 2026-03-10
      GraphQL           563 fields in scope, 87 implemented; 38 mutations, 3 implemented
      values            86897 compared: 17209 matched, 0 not implemented, 69684 fixable, 4 nothing to fix, 0 unexplained
      of which writes   23142 compared: 9297 matched (40.2%)
```

Total: 78.4% (4592 steps, 530900 values, 114848 diverged), 0 unexplained across all milestones.

- **Agreement: selection, sampling and skips changed.**
  - The new entities "organization issue types" and "repository issue types" go in shard `teams` (`org_entities_issue_type.go`).
  - A new outcome `notImplemented` comes from GraphQL's `NOT_IMPLEMENTED`.
  - Three declared differences: a non-member's not implemented against REST's 404 or 401; REST's anonymous 404 on a repository's list; and the App without `issue_types` getting REST's 403 against GraphQL's not found for a missing organisation (believed).
  - `TestIssueTypeWritesReadBackAcrossAPIs` sends every write over both APIs and reads back both lists.
  - The bump test gains the three events (`issueTypeBumpCases`), and `restUnmatched` and `gqlUnmatched` each gain one card 090 line (`users/list-issue-types-for-authenticated-user`, `Repository.issueType`).
  - No sampler or skip was changed. Mutants: run by the orchestrator at the end.
- **Tests.** `TestIssueTypeRules` (domain), `TestIssueTypesProject` (projection), `TestIssueTypeNode` (ids), `TestIssueTypesREST` and `TestIssueTypeRefusalsREST`, and `TestIssueTypesGraphQL`. The write gate test's body and placeholder were extended for the two body ops.
- **Checks.** `mise run check` passes (after splitting three over-long functions and other lint fixes), as do `mise run verify` and `mise run fidelity`. `RecordingVersion` is unchanged.
- **Merge risk with 089.** These are shared lines rather than own blocks:
  - `rest/fields.txt`: the `issue-type` schema leaves the unserved and never-produced lines, and gains a line of its own;
  - `gqlgen.yml`: the Organization and Repository resolver flags;
  - `agreement/registry.go` and `shards.go`, and `model.go`'s outcome;
  - `orgproj/schema.go` and `module.go`, and `OrgCreated.apply`'s one line.

## Addendum (review fixes)

A review of 9010733 found four things; all four are fixed, in "Review fixes for 090".

- **Updates and deletes are keyed by ID** (medium). `issue_type_updated` and `issue_type_deleted` named the type by its current name. That had two problems:
  - card 091 couldn't clear issues' `type_id` on delete. A prproj module can't also own `issue_type_deleted`, and a system runs after orgproj has deleted the row, with no ID in the event to go on;
  - a rename between a handler's read and its append could send a PUT or DELETE to another type that had taken the old name.
  - Now both events carry `id` (the type's database ID) **instead of** `type`: `{org, id, name?, description?, color?, enabled?}` and `{org, id}`. The domain keys on the ID alone, refusing an ID that isn't one of the organisation's types (`ErrReference`). Keying on ID alone was chosen over checking that ID and name agree because GitHub keys both writes on the ID (REST's path, GraphQL's node ID). An agreement check would refuse a write GitHub accepts after a concurrent rename.
  - orgproj's UPDATE and DELETE are keyed on `id` (and the organisation).
  - No fixture or log held these events except the bump test's fixed JSON, which now looks the ID up through REST. The domain's and the projection's stories compute the created type's ID from its sequence.
  - `docs/domain.md#issue-types`'s handover for card 091 is rewritten: a `prproj` _system_ on `issue_type_deleted` sets `type_id = NULL` where `type_id` is the event's `id`.
  - Tests: `TestIssueTypeByIDNotName` (domain: rename, then a new type with the old name, then the write by ID lands on the renamed one; another organisation's ID is refused) and the same case in `TestIssueTypesProject`.
- **An App's REST list is 501, not 404** (low-medium). An installation is never a member (`orgColumns`), so an App holding `issue_types:read` got a confident 404 for `GET /orgs/{org}/issue-types`, where GraphQL answers `NOT_IMPLEMENTED`. `issueTypeOrg` now answers 501 for a bot's read (believed). Test: `TestIssueTypesToAnAppREST` (an App with `issue_types` read gets 501; without it, the integration 403).
- **`Organization.issueTypes` scopes** (low). It is now in `fieldScopes` as `admin:org`, `read:org` or `write:org`, what REST's list accepts (believed), mirroring `Team.invitations`. Test: `TestIssueTypesScopes` (a `repo`-only token gets `INSUFFICIENT_SCOPES`; one with `read:org` reads them).
- **Default types' timing note** (low). The defaults are stamped 2 s after the organisation but exist at once. A believed note in `apply_issue_type.go` and `docs/domain.md` says GitHub likely makes them asynchronously. No behaviour changed.
- Agreement: selection, sampling and skips are unchanged. Mutants: run by the orchestrator at the end.
- `mise run check`, `verify` and `fidelity` pass. Fidelity's milestone 2 block is unchanged from the Outcome above (17209 of 86897 values matched, 0 unexplained), and the total is still 78.4% with 0 unexplained across milestones.
