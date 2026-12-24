# 253: `create`, `delete`, `repository`, `fork`, `public`, `star` and `watch` webhooks

Depends on: 182 to 192, 250 (for the pattern of several families in one card).

## Goal

An App learns of what happens to a repository itself: branches and tags made and deleted, the repository made, changed, archived or deleted, forked, made public, starred and watched.

## Context

[Webhooks](../../docs/webhooks.md#adding-an-event) says how a family is added. The causes are events the twin already has ([domain](../../docs/domain.md), [domain-git](../../docs/domain-git.md)); `push` already compares the repository's refs before and after, and `create` and `delete` go by the same comparison. Everything here is believed: the pinned webhook schemas and GitHub's docs.

## In scope

- `create` and `delete` (`ref`, `ref_type`, `master_branch`, `pusher_type`, `description`), one per branch or tag made or deleted, whatever the cause, with `push`'s caps where the docs give `create` and `delete` the same.
- `repository`: each action whose cause the twin has as an event (`created`, `deleted`, `archived`, `unarchived`, `edited`, `renamed`, `privatized`, `publicized`, `transferred`: whichever exist). `public` beside `publicized`.
- `fork` (to the parent's hooks, with `forkee`), `star` (`created`, `deleted`, with `starred_at`) and `watch` (`started`: it means a star, say so).
- Their permissions and who gets each (some go to the organisation's installation, not the repository's: from the docs), in `orgdomain.WebhookEvents`, `families`, `events.txt`, `omitted.txt`.
- An action GitHub has whose cause the twin doesn't model, or whose payload no document settles, is `withheld` by name with an open question numbered from W110.

## Out of scope

`member`, `membership`, `organization`, `team`, `team_add`, `org_block` (the next card), `workflow_run`, `workflow_job`, repository hooks (card 251).

## Done when

- [ ] A workflow test: a repository is made, gets a branch and a tag, is starred, forked, made public, archived, loses the tag and is deleted; every delivery validates, and each object equals its `GET` with the installation's token where one can still be made.
- [ ] An App without the permission gets nothing and can't subscribe.
- [ ] A row in `cmd/contracts/contracts.txt`.
- [ ] The rows in `docs/webhooks.md`'s two tables, the order sentence and the "Later" paragraph.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with 251.
