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

- [x] A workflow test: an issue gains and loses a sub-issue, and a blocker, in the same repository and across two; every delivery validates, and each issue equals its `GET` with the installation's token.
- [x] An App without the permission gets nothing and can't subscribe.
- [x] A row in `cmd/contracts/contracts.txt`.
- [x] The rows in `docs/webhooks.md`'s two tables, the order sentence and the "Later" paragraph.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

Parallel: with any merge queue card but 258.

## Outcome

An App with Issues read is told when an issue gains or loses a sub-issue, a parent, a blocker or something it blocks. Everything about GitHub here is believed: from the pinned schemas and the summaries beside them. How it works is in [webhooks](../../docs/webhooks.md#payloads).

**Built**

- `webhook/family_sub_issues.go` (with what the two share) and `family_issue_dependencies.go`, and `rest/payload_issue_links.go` for both payloads. The rules read `prproj/read_issue_link_state.go`: the links of an issue or a repository, for no viewer.
- One write makes two deliveries, one at each end. **Which repository's hooks each goes to follows from the schemas**: each action's has the repository of the _other_ issue besides (`sub_issue_repo` for `sub_issue_added`), so the envelope's is the one the action is about.
- Another place in the parent's list sends nothing: GitHub has no action for it.
- Tests: `TestIssueLinkWebhooks` (the contract), `TestIssueLinkWebhookAudience`, `TestIssueLinkWebhooksWithheld`, `TestIssueLinkWebhooksOfAUser`.

**Withheld, by name**: the parent that is replaced in one write (W180), a link that goes with a deleted or transferred issue or a deleted repository (W181), an issue the installation can't read (W182), a dependency in a user's repository (W183). **Sent, with a question**: a removal's issues are as they are just after (W184), and the other issue's repository is there within one repository too (W185). W186 to W189 are unused.

**To know**: deleting or transferring an issue that has links now also owes `withheld` deliveries of these two events.

**The schema check**: `corrected.txt` takes several values for one list, a line each, since an App's events in a check suite now lack three names in GitHub's list. The first webhook of a user's own repository in a test showed that `custom_properties` is an organisation's alone, now in `omitted.txt`.

**Tests changed**: the `app-reviewer` story's App has both events, and `TestAppWebhookEvents` lists them. The test that names an event the twin doesn't send names `workflow_run`.

**Agreement suite**: nothing it selects, samples or skips changed.

**Capture**: item 20 of the [capture idea](../backlog/capture-app-webhooks.md).
