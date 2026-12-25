# 283: The next shared write commands

Depends on: 275

Card [162](../done/162-shared-write-commands.md) made merging one command (`pullwrite.Merge`) that REST and GraphQL both call ([commands](../../docs/event-log.md#commands)). It is worth doing where both APIs choose between causes or repeat an ordered list of checks. In this order:

1. **Updating a pull request**: `pulls/update` (`pullUpdateCauses`) and `updatePullRequest` (`pullUpdates`). Both compare what was sent with what is there, drop what is unchanged, put the title, body and base in one edit, then close or reopen. It is the same function written twice, and the smallest step. `closePullRequest`, `reopenPullRequest` and the state in `issues/update` on a pull request make some of the same causes.
2. **Updating an issue**: `issues/update` (`issueUpdate`) and `updateIssue` (`issueUpdates`). The same again, with labels, assignees, the milestone and the type as sets to replace. The most duplicated of all, but after the pull request, as the APIs differ more: REST drops what a caller without triage may not set and takes a close reason, and GraphQL takes node IDs. The command should take names already resolved.
3. **Submitting a review**: `pulls/create-review` and `pulls/submit-review`, `addPullRequestReview` and `submitPullRequestReview`. `reviewwrite` already has each refusal; what is still written twice is their order. The order may differ between the APIs today, so write the ladder test first and record any difference.
4. **Updating a branch**: `pulls/update-branch` and `updatePullRequestBranch`. Short, but the check of the expected head is made in both handlers. Do it when one of them next changes.

Leave the rest: a write of one event whose rules are the domain's (a comment, a reaction, a label, a ref, a team or a repository setting) already shares its rules through the domain's `check`. Opening a pull request is close to that: what differs is how each API names the head.

For each, first write the test that climbs every refusal with each API's answer side by side (`TestMergeAnswers` is the example) against the code as it is.

## Done when

- [ ] Items 1 and 2 only (updating a pull request, then an issue), each as one command both APIs call, as `pullwrite.Merge` is. Item 1 is; item 2 stopped at its test (Outcome).
- [x] For each, the test that climbs every refusal with each API's answer side by side is written first, against the code as it is, and passes unchanged after.
- [x] Items 3 and 4 go back to `tasks/backlog/` as a note.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Updating a pull request is one command**, `pullwrite.Update` ([update.go](../../internal/github/pullwrite/update.go)), called by REST's `pulls/update` and `issues/update` on a pull request, and GraphQL's `updatePullRequest`, `closePullRequest` and `reopenPullRequest`. It holds the comparison with what is there, the two checks before appending (a base change, maintainers' access), the one edit, the state, the order of all of them, and which event a refusal was of. Each API keeps its words, in a `switch` on the result.

**Updating an issue is not shared**: the code decides as it did. The test shows the two APIs append its events in a different order, and GraphQL one at a time with a second between them on a step clock, where REST appends a batch. A command would have to take the order and the way of appending from its caller, which are what a command is for; what is left to share is comparing a title and a body and replacing a set. Making them agree changes answers, so it is [a decision first](../backlog/update-issue-differences.md). `issues/update`'s handler did change shape, as its pull request half is now the command.

**Tests, written and passing against the old code first** (their own commit), and every expectation unchanged after: `TestPullUpdateAnswers` and `TestPullUpdateChoices` (`internal/server/pr_update_answers_test.go`), `TestIssueUpdateAnswers` and `TestIssueUpdateChoices` (`issue_update_answers_test.go`). Each ask goes each way to a twin of its own, and what is compared is the answer and every event appended, with its second.

**Differences recorded and kept**, a pull request's:

- An empty title: `updatePullRequest` refuses it before who is asking and before it looks up any ID; `pulls/update` after who is asking (the domain); `issues/update` first of all, with its captured 422. A title of spaces is refused by GraphQL alone.
- Reopening a merged one: `updatePullRequest` and `reopenPullRequest` refuse it up front; `pulls/update` in the domain, after the edit's refusals; `issues/update` ignores it with a 200. Closing a merged one changes nothing, but `closePullRequest` refuses it.
- Facets: `issues/update` appends the milestone, labels, assignees and drops them without triage; `updatePullRequest` appends labels, assignees, the milestone and is FORBIDDEN.
- A viewer the owner blocked is refused by name over GraphQL, and as anyone else over REST.
- `body: null` clears it through `issues/update`, changes nothing over GraphQL and is not implemented through `pulls/update`.

A plain issue's, besides the order and the batch: 410 with issues off, over REST alone; an archived repository is REST's 403 first and GraphQL's FORBIDDEN last; a bad title is REST's first check, and GraphQL's after every ID is found; a title of spaces, a null body and facets without triage as above; a close reason, and labels made on the fly, over REST alone.

**Not in the tests**: `pulls/update`'s words for a head branch that is missing, as the world that would reach them can't be told (`ref_deleted` of a branch that heads a pull request is refused as not modelled).

**Suspected, not fixed**: a refused `updateIssue` leaves the events before the refused one ([note](../backlog/update-issue-differences.md)); `issues/update` answers a 500 to reopening a pull request another open one duplicates ([card 284](../ready/284-refused-updates-whole.md)).

**Items 3 and 4** are [a note again](../backlog/shared-write-commands-next.md).

`mise run verify` passes, and `mise run fidelity` has nothing unexplained and no recording moved. Nothing changed in what the agreement suite selects, samples or skips, and no text a mutant names was touched.
