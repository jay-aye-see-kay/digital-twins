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

- [x] A workflow test: a repository is made, gets a branch and a tag, is starred, forked, made public, archived, loses the tag and is deleted; every delivery validates, and each object equals its `GET` with the installation's token where one can still be made.
- [x] An App without the permission gets nothing and can't subscribe.
- [x] A row in `cmd/contracts/contracts.txt`.
- [x] The rows in `docs/webhooks.md`'s two tables, the order sentence and the "Later" paragraph.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with 251.

## Outcome

An App is told of what happens to a repository: `repository` (`created`, `edited`, `archived`, `unarchived`, `publicized`, `privatized`), `public`, `fork`, `create`, `delete`, `star` (both) and `watch` `started`. Everything about GitHub here is believed: from the pinned schemas and the descriptions beside them, which are GitHub's docs. How it works is in [webhooks](../../docs/webhooks.md#events).

**Built**

- A `webhook/family_<event>.go` for each of the seven, and `rest/payload_repository.go`. `create` and `delete` go by `push`'s comparison of the refs, now shared (`refCauses`).
- `orgproj/read_repo_state.go`: a repository's four editable fields, and a user's stars, for no viewer.
- Tests: `TestRepositoryEventWebhooks` (the contract), `TestRepositoryEventWebhookAudience`, `TestRepositoryEventWebhooksWithheld`. The caps and the odd refs are in `TestPushWebhooksAtTheEdges`.

**Settled by the docs**

- **No App and no repository's own webhook is told that a repository was deleted**: "GitHub Apps and repository webhooks will not receive this event." An organisation's own webhook is, which matters to whoever builds those.
- `edited` is of the topics, default branch, description and homepage. Another setting sends nothing.
- `create`, `delete` and `fork` take Contents, the rest Metadata.

**Withheld, by name**: a branch renamed (W110), a new repository's first branches (W111), refs over a cap the docs don't settle (W112), a fork as a repository created (W113), the first topics (W114), the default branch renamed (W115), a fork the App can't read (W116), a star GitHub takes back (W118), a subscription as a `watch` (W119).

**Sent on a reading of the docs, with its question**: `forkee`'s shape (W117), nothing for a repository an installation doesn't cover (W120), an App's `pusher_type` (W121).

**Not modelled, so never sent**: `renamed` and `transferred`.

**From memory, not read offline**: that `watch` means a star, in the docs of the workflow trigger ([S16](../../docs/webhooks.md#sources)); and the short name in `ref`, in the published samples. The pinned description of `watch` speaks of subscribing instead.

**Differs from the card's story**: the test makes the repository public before it is forked, as a private fork is W116, unarchives it before the tag goes, as an archived one is read-only, and deletes the fork first, as the twin refuses to delete a repository with forks.

**Tests changed**: the `app-reviewer` story's App subscribes to all its permissions let it have, so it has the seven. A new branch or tag is a `create` beside its `push`, a new repository a `repository` `created`: the push, reviewer and "can't be made" tests expect them.

**For the next card**: `collaborator_removed`, `outside_collaborator_removed` and `user_blocked` are in `star`'s family, for the stars they take, so they are no longer in `silent.go` as `member`'s and `org_block`'s. They still owe those.

**A repository's own webhook** (card 251) can subscribe to the seven, and gets them by the same rules.

**Agreement suite**: nothing it selects, samples or skips changed.

**Capture**: item 18 of the [capture idea](../backlog/capture-app-webhooks.md).
