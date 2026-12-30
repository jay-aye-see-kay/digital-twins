# 399: Repositories, Apps and tokens

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Repositories, collaborators, stars, Apps, tokens, webhooks' configuration and Actions' settings are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `orgdomain`: `events_repo`, `_template`, `_topics`, `_star`, `_app…`, `_token`, `_repo_webhook`, `_org_webhook`, `_actions_…`, `_workflow_…`, `job_token`.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- From [405](../done/405-rules-merges-queue.md#for-the-later-cards): `KnowRules`, `KnowQueues`, `KnowAutoMerges` and `strandsAutoMerge` go with the checks of settings, visibility and plan.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [ ] The area's tests are green, over REST and GraphQL.
- [ ] None of its state is left in Go maps.
