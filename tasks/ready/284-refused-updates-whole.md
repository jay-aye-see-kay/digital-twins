# 284: A refused update changes nothing

Depends on: 283

## Goal

An update that is refused leaves the world as it was, and none answers a twin error or a silent 200 for something it doesn't do.

## Context

Card [283](../done/283-shared-update-commands.md) set the ways to update an issue and a pull request side by side and found three faults, which its tests record as they are (`TestIssueUpdateAnswers`, `TestIssueUpdateChoices`, `TestPullUpdateAnswers` in `internal/server`). Nothing here is captured: the rules are believed.

**A refused `updateIssue` changes the issue.** Its events are appended one at a time (`issueWrites`), so those before the refused one stay ([the cases](../backlog/update-issue-differences.md)). REST's `issues/update` and `updatePullRequest` append all or none. For the same reason one `updateIssue` moves a step clock once for each event.

**A 500.** `PATCH /repos/{o}/{r}/issues/{n}` with `{"state":"open"}` on a closed pull request, while another open one joins the same branches, answers "twin error: the domain refused a write its operation doesn't map": `issueUpdate.stateRefusals` maps no `exists`. `pulls/update` and both GraphQL mutations answer not implemented, by name. The fix is one more entry in `pullRefusal`'s case for a refused reopening.

**A merged pull request reopened** through `issues/update` is a 200 that ignores the state. `pulls/update`, `updatePullRequest` and `reopenPullRequest` refuse it by name, as GitHub's answer isn't recorded. Ignoring it is a silent guess.

## In scope

- `updateIssue` checks everything it will append, then appends all or none, as one request on the clock. The label and assignee mutations that go through `issueWrites` too, if they have the same fault.
- `issues/update` reopening a pull request: the two cases above answer as the other three ways do.
- The tests of card 283 change only where they recorded these faults; say which expectations moved.
- [domain-issues](../../docs/domain-issues.md) and the backlog note say what is so now.

## Out of scope

- The order of `updateIssue`'s events against `issues/update`'s, and what only one API refuses (issues turned off, a title of spaces, facets without triage). They stay in [the note](../backlog/update-issue-differences.md), as no capture settles them.
- Making updating an issue one shared command.

## Done when

- [ ] A refused `updateIssue` appends no event, in each case the note lists, and a test says so.
- [ ] One `updateIssue` moves a step clock once.
- [ ] `issues/update` answers not implemented, by name, to both reopenings; no path here answers a twin error.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recorded value that moves is explained in the Outcome, with no recording or declaration edited to hide it. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
