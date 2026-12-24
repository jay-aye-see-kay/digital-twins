# 272: Organisation write extras the pinned specs settle

## Goal

Serve what the pinned specs and docs settle without a capture from the backlog notes `team-write-extras.md`, `membership-write-extras.md`, `collaborator-write-extras.md` and `block-effects-extras.md`.

## Context

Each note lists writes, inputs or effects refused by name today. Some need evidence the twin doesn't have: those stay refused. Card 270 did the same for reads.

## In scope

- For each item in those four notes: serve it over both APIs where both have it, with its webhook and events-feed effects where the catalogue has them, if the pinned description or schema and GitHub's docs settle its behaviour (believed, with its source); otherwise leave it refused and say why in the note.
- The agreement suite's coverage for what is newly served, as earlier cards did.
- Cut each note to what is left, or delete it when nothing is.

## Done when

- [x] Each item is served or still refused by name with its reason in the note; a workflow test as a consumer and a [contract](../../docs/contracts.md) row for what is served.
- [x] The home docs say what is built, how sure we are, and the open questions.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Six of the notes' items are served, all believed from the pinned descriptions (no recording shows any of them); the rest stay refused, or as they were, with what isn't known.

**Served**

- **The base permission floor.** An active member can't be given less than the organisation's base permission: 422 "Cannot assign {login} permission of {role_name}". The domain refuses it too. REST only: GraphQL has no such mutation.
- **50 invitations to a repository in 24 hours**, then 422. An organisation's members are added without one and don't count.
- **An organisation's invitation limit is 500** when it is over a month old or on a paid plan, 50 otherwise ([invitations](../../docs/rate-limits.md#invitations)). `GET /_twin/limits` now has `invitation_rate_limit: null` until the harness sets one.
- **A team's default permission** (REST's `permission` on create and edit, [teams](../../docs/domain.md#teams)): what `repo_names` and a repository put without a permission are given. GraphQL has no such field; its edges show the grants.
- **Removing a collaborator unassigns them** from the repository's issues and pull requests, over both APIs ([assignees](../../docs/domain-issues.md#assignees-and-reactions)).
- **A team's edit is 201** when it changes something, and 200 when it doesn't.
- Webhooks: no document settles either new effect, so `unassigned` ([W205](../../docs/webhooks.md#open-questions)) and `edited` for the default permission alone (W206) are `withheld` by name. The [events feed](../../docs/events-feed.md) builds no `unassigned` or `edited` for anything yet (E1).
- Tests: `TestConsumerRunsAnOrganisationsAccess` (the contract), `TestTeamDefaultPermission`, `TestTeamDefaultPermissionValues`, `TestMemberBelowBasePermission`, `TestMemberGrantsStartAtTheBase`, `TestRepoInvitationLimit`, `TestInvitationLimitFollowsAgeAndPlan`, `TestRemovedCollaboratorIsUnassigned`, `TestRemoveCollaboratorWithFork`, `TestRemovedCollaboratorIsAssignedNowhere`.

**Newly refused**: removing a collaborator who has a fork of the private repository is a 501. GitHub deletes the fork; the twin kept it and said nothing.

**Already done, the note was stale**: a blocked non-member added to a team is a 422.

**Refused, and why**

- A non-member as a team's maintainer, a pending invitee and another team, inviting again at another role or permission, and removing a pending invitee by `remove-member` or as a collaborator: no description says what becomes of the invitation.
- `moderate` and custom roles: no document maps them to the `permissions` flags. `billing_manager` and `reinstate`: billing isn't modelled, and what is reinstated isn't said.
- Every effect on forks of private repositories: it needs a repository's deletion as an effect, with its cascade.
- Left as believed, with the question in its note: refusals' wording, what bumps a team's `updated_at`, review assignment's reads while off, `filled_seats`, the order of pending invitations, who sees a team's, and the blocks' interplays.

**Agreement suite: its selection changed little.** `TestRemovedCollaboratorIsAssignedNowhere` is new in the suite's own package. `TestTeamWritesReadBackAcrossAPIs` makes its team with `permission: push`, so its edges are compared at a default that isn't pull. `teamOnlyREST`'s reason for `permission` is reworded; the field was already REST-only. No entity, variant, sample, step of the change tests or skip changed, and the mutation gate has no mutant for these yet.

**Baseline**: no step of a recording newly answered; no recording or declaration changed.

**Capture**: left in the four notes.
