# 264: `member`, `membership`, `organization`, `team`, `team_add` and `org_block` webhooks

Depends on: 250, 253.

## Goal

An App learns of who is in an organisation and its teams, and who may reach a repository: collaborators added and removed, members invited, added and removed, teams made, changed and deleted, repositories given to teams, and users blocked.

## Context

[Webhooks](../../docs/webhooks.md#adding-an-event) says how a family is added; cards 250 and 253 are the latest examples. The causes are the organisation domain's own events ([domain](../../docs/domain.md)). Card 253 left `collaborator_removed`, `outside_collaborator_removed` and `user_blocked` in the `star` family, owing `member` and `org_block`. Everything here is believed: the pinned webhook schemas and GitHub's docs.

## In scope

- `member` (`added`, `edited` with `changes`, `removed`), `membership` (`added`, `removed`, with `scope` and `team`), `organization` (`member_invited`, `member_added`, `member_removed`, `renamed`, `deleted`: whichever have a cause), `team` (`created`, `edited` with `changes`, `deleted`, `added_to_repository`, `removed_from_repository`), `team_add`, `org_block` (`blocked`, `unblocked`).
- Their permissions (Members, Administration of the organisation: from the docs) and who gets each: several have no `repository` and go to the organisation's installation, whatever repositories it covers.
- An action GitHub has whose cause the twin doesn't model, or whose payload no document settles, is `withheld` by name with an open question numbered from W140.

## Out of scope

Organisation hooks (card 263), `workflow_run`, `workflow_job`, `sub_issues`, `issue_dependencies`.

## Done when

- [x] A workflow test: a user is invited and joins, a team is made, gets the member and a repository, is renamed and deleted; a collaborator is added and removed; a user is blocked and unblocked. Every delivery validates, and each object equals its `GET` with the installation's token where there is one.
- [x] An App without the permission gets nothing and can't subscribe.
- [x] A row in `cmd/contracts/contracts.txt`.
- [x] The rows in `docs/webhooks.md`'s two tables, the order sentence and the "Later" paragraph.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with 263, and any merge queue card.

## Outcome

An App is told who is in an organisation and its teams, and who may reach a repository: `organization` (`member_invited`, `member_added`), `team` (all five actions), `membership` (both), `team_add`, `member` (all three) and `org_block` (both). Everything about GitHub here is believed: from the pinned schemas and the descriptions beside them, which are GitHub's docs. How it works is in [webhooks](../../docs/webhooks.md#events).

**Built**

- A `webhook/family_<event>.go` for each of the six, and `rest/payload_organization.go`. The rules compare teams, places in teams and grants before and after (`orgproj/read_org_state.go`, for no viewer).
- An event that is an organisation's goes to `Owner`, which there was; its payload now has `organization` and `installation` without a repository (`Payload.Org`). `Audience.Beside` puts a repository in one, and withholds it from an installation that doesn't cover it.
- `orgdomain.WebhookEvent.Organizations` marks the four that a repository's own webhook can't subscribe to (documented: `supported-webhook-types`): `organization`, `team`, `membership` and `org_block`. An organisation's webhook can have all six.
- The payload validator knows `maxItems`, which a membership's schema has.
- Tests: `TestOrganizationEventWebhooks` (the contract), `TestOrganizationEventWebhookAudience`, `TestOrganizationEventWebhooksWithheld`.

**Settled by the docs**: `org_block` takes the organisation's Administration (`organization_administration`), the rest Members, `member` and `team_add` too, though they are about a repository.

**Withheld, by name**: access given without an invitation (W140), an edit to or from maintain or triage (W141), access lost to several repositories at once (W142), `member_removed` (W143), places in a team that come or go with something else (W145), the repositories a team is made with (W146), another parent (W147), a child team deleted (W148), a repository the installation doesn't cover (W150). A team's first description is W85, which now names teams.

**Sent on a reading of the docs, with its question**: a team's `permission` (W149), `user` beside an invitation (W151), a team's other permission as `edited` (W152). **Nothing is sent** for an invitation that comes to nothing, or for another role (W144).

**To know**: a team made always has a `withheld` `membership` beside it, for its creator, so a test that asserts nothing is withheld must allow for it. GitHub adds a member of the organisation to a repository without an invitation, so that one is W140 over REST too.

**Not modelled, so never sent**: `organization`'s `renamed` and `deleted`.

**Differs from the card's story**: the collaborator is invited and accepts, as `added` is described.

**Tests changed**: `TestUnbuiltCausesNameTheirRepository` lets the six be, as they find who is told in other ways. The `app-reviewer` story's App has neither permission, so its story is the same.

**Agreement suite**: nothing it selects, samples or skips changed.

**Capture**: item 19 of the [capture idea](../backlog/capture-app-webhooks.md).
