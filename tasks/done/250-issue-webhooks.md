# 250: `issues`, `label` and `milestone` webhooks

Depends on: 182 to 192 (delivery and the App's slice), and the issues domain.

## Goal

An App with Issues read learns of what happens to issues, labels and milestones, so a triage bot can run against the twin without polling.

## Context

[Webhooks](../../docs/webhooks.md#adding-an-event) says how a family is added: its own two files and one line in each list. The causes are the issue domain's own events ([domain-issues](../../docs/domain-issues.md)). Everything here is believed: the pinned webhook schemas, GitHub's docs and the published samples.

## In scope

- `issues`: every action whose cause the twin already has as an event (`opened`, `edited` with `changes`, `closed`, `reopened`, `deleted`, `assigned`, `unassigned`, `labeled`, `unlabeled`, `milestoned`, `demilestoned`, `locked`, `unlocked`, `pinned`, `unpinned`, `transferred`, `typed`, `untyped`: whichever exist). The issue is `GET /issues/{n}`'s object.
- `label` and `milestone`: `created`, `edited` with `changes`, `deleted`; a milestone's `closed` and `opened`.
- An action GitHub has whose cause the twin doesn't model, or whose payload no document settles, is `withheld` by name with an open question. One on a pull request goes to `pull_request`, not `issues`: say which the twin sends, from the docs.
- Their rows in `orgdomain.WebhookEvents` (permission from GitHub's docs), `families`, `events.txt`, `omitted.txt`.

## Out of scope

`sub_issues`, `issue_dependencies`, `pull_request`'s remaining actions (card 252), repository and organisation hooks (card 251).

## Done when

- [x] A workflow test: an App subscribed to all three sees an issue opened, labelled, assigned, edited and closed, and a label and a milestone made, changed and deleted; every payload validates, and each object equals its `GET` with the installation's token.
- [x] An App without the permission gets nothing and can't subscribe.
- [x] A row in `cmd/contracts/contracts.txt`.
- [x] The rows in `docs/webhooks.md`'s two tables, the order sentence, and the "Later" paragraph; new open questions numbered from W80.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with 251, 252.

## Outcome

An App is told of a repository's issues, labels and milestones: 17 `issues` actions, `label`'s three and `milestone`'s five. Everything about GitHub here is believed: from the pinned schemas and the summaries beside them, which are GitHub's docs. How it works is in [webhooks](../../docs/webhooks.md#payloads).

**Built**

- `webhook/family_issues.go`, `family_label.go` and `family_milestone.go`, and `rest/payload_issues.go` for the three payloads. The rules read `prproj/read_issue_state.go`: issues, a label and a milestone for no viewer.
- `orgdomain.WebhookEvent.Or`: `milestone` takes Issues **or** Pull requests. `label` takes Metadata, so nearly every App can have it, as GitHub's docs say.
- `prproj.PlanningOf`: the rule for an issue's status, moved out of `rest`, so that the webhook can see it move.
- Tests: `TestIssueWebhooks` (the contract), `TestIssueWebhookAudience`, `TestIssueWebhooksWithheld`. The first compares each object whole with the installation's own `GET`.

**An issue or a pull request**: what is done to a pull request's facets sends `pull_request` and never `issues`.

**Withheld, by name**: what an issue is opened with (W80), one milestone or type in place of another (W81), a transfer, both ends (W82), another reason for a close (W83), `status_changed` (W84), a first description or due date (W85), a new repository's labels (W86), an issue type deleted (W87), an issue a merge closes on GitHub (W88). A first body and a label or milestone deleted are W21 and W25, which now name issues too. W89 is sent: a milestone edited and closed at once is both.

**To know**: a close, a reopening and a first assignee each have a `withheld` `status_changed` beside them, so a test that asserts nothing is withheld must allow for it.

**Not modelled, so never sent**: `field_added`, `field_removed`, and a label's `archived` and `unarchived`.

**Tests changed**: the `app-reviewer` story's App subscribes to all its permissions let it have, so it now has the three. `TestAppEvents` and `TestAppWebhookEvents` list them. Two tests that make a repository expect W86 besides, and the one that names an event the twin doesn't send names `sub_issues`.

**Agreement suite**: nothing it selects, samples or skips changed.

**Capture**: item 17 of the [capture idea](../backlog/capture-app-webhooks.md).

**After card 252**: moving to another milestone owes the `demilestoned` first, as that card has it for a pull request (W100), and an issue's milestone is as it is just after (W101).
