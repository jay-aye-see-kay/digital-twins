# 267: `sub_issues` and `issue_dependencies` webhooks

Depends on: 250.

## Goal

An App with Issues read learns when an issue gains or loses a sub-issue or a parent, and when one issue starts or stops blocking another.

## Context

[Webhooks](../../docs/webhooks.md#adding-an-event) says how a family is added; [card 250](../done/250-issue-webhooks.md) is the model for issue payloads. The causes are the issue links' own events (`internal/eventlog/prdomain/events_issue_links.go`, [domain-issues](../../docs/domain-issues.md)). Everything here is believed: the pinned webhook schemas and GitHub's docs.

## In scope

- `sub_issues`: `sub_issue_added`, `sub_issue_removed`, `parent_issue_added`, `parent_issue_removed`, with both issues and their repositories as the schema has them. Which repository's hooks each goes to when the two issues are in different repositories: from the docs, else a question.
- `issue_dependencies`: `blocked_by_added`, `blocked_by_removed`, `blocking_added`, `blocking_removed`, the same way.
- Whether a change of a sub-issue's place in its list, or a parent replaced in one write, sends anything: from the docs, else `withheld` by name.
- Their rows in `orgdomain.WebhookEvents`, `families`, `events.txt`, `omitted.txt`. Open questions numbered from W180.

## Out of scope

`issues`' own actions (done), projects, issue fields.

## Done when

- [ ] A workflow test: an issue gains and loses a sub-issue, and a blocker, in the same repository and across two; every delivery validates, and each issue equals its `GET` with the installation's token.
- [ ] An App without the permission gets nothing and can't subscribe.
- [ ] A row in `cmd/contracts/contracts.txt`.
- [ ] The rows in `docs/webhooks.md`'s two tables, the order sentence and the "Later" paragraph.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with any merge queue card but 258.
