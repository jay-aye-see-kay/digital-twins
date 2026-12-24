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

- [ ] A workflow test: an App subscribed to all three sees an issue opened, labelled, assigned, edited and closed, and a label and a milestone made, changed and deleted; every payload validates, and each object equals its `GET` with the installation's token.
- [ ] An App without the permission gets nothing and can't subscribe.
- [ ] A row in `cmd/contracts/contracts.txt`.
- [ ] The rows in `docs/webhooks.md`'s two tables, the order sentence, and the "Later" paragraph; new open questions numbered from W80.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with 251, 252.
