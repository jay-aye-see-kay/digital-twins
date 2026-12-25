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

- [x] A refused `updateIssue` appends no event, in each case the note lists, and a test says so.
- [x] One `updateIssue` moves a step clock once.
- [x] `issues/update` answers not implemented, by name, to both reopenings; no path here answers a twin error.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recorded value that moves is explained in the Outcome, with no recording or declaration edited to hide it. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A refused `updateIssue` appends nothing.** `issueWrites` now appends through `commandAll`, so its events are one batch: all or none, at one second, with one step of a step clock. The order is as it was, and so is each refusal's answer. Every mutation that goes through it is mended with it: `addLabelsToLabelable`, `removeLabelsFromLabelable`, `clearLabelsFromLabelable`, `addAssigneesToAssignable`, `removeAssigneesFromAssignable` and `replaceActorsForAssignable`.

**The label mutations had the refusal fault too**, by one input: a label named twice. `addLabelsToLabelable` put it on, then answered a twin error; `removeLabelsFromLabelable` took it off, then answered NOT_FOUND. A label named twice now counts once, as an assignee named twice and `updateIssue`'s `labelIds` already did (believed). No refusal part way was found for the assignee mutations; theirs was the clock alone.

**`issues/update` reopening a pull request** is not implemented, by name, for a merged one and for one another open one duplicates, and appends nothing. The merged one now reaches the domain as `pulls/update`'s does, so the refusal of an edit or a facet sent with it comes first. Closing a merged one still changes nothing.

**Expectations of card 283 that moved**, each one of the faults it recorded:

- `TestIssueUpdateAnswers`, `updateIssue`: "a facet of one's own, without triage", "an assignee who can't be" and "a type turned off" keep their answers and list no events.
- `TestIssueUpdateChoices`, `updateIssue`: "reopened, retitled", "sets replaced", "sets emptied" and "everything" have the same events in the same order, all at `+0`.
- `TestPullUpdateAnswers`, `issues/update`: "a merged one reopened" was a 200 with the retitle, and "reopened beside another from its head" a 500. Both are 501, by name, with no events.

**Tests added**: `climb` checks that each write steps the clock once, or not at all if it appended nothing, so every ask of card 283's tables does. `TestFacetUpdates` (`internal/server/facet_update_answers_test.go`) sends the label and assignee mutations; it failed on the old code for the clock and for the label named twice.

**Left as it is**: `issues/update` reopening a pull request whose head branch is missing would be named "a duplicate it can't find", which is a plain issue's words. It is a 501, and card 283 found no world that reaches it.

`mise run verify` passes, and `mise run fidelity` has 0 unexplained, with no recording or declaration edited. Its whole report is the same as before the card, so no recorded value moved. Nothing changed in what the agreement suite selects, samples or skips, and no text a mutant names was touched.
