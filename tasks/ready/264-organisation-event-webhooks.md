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

- [ ] A workflow test: a user is invited and joins, a team is made, gets the member and a repository, is renamed and deleted; a collaborator is added and removed; a user is blocked and unblocked. Every delivery validates, and each object equals its `GET` with the installation's token where there is one.
- [ ] An App without the permission gets nothing and can't subscribe.
- [ ] A row in `cmd/contracts/contracts.txt`.
- [ ] The rows in `docs/webhooks.md`'s two tables, the order sentence and the "Later" paragraph.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with 263, and any merge queue card.
