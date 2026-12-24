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

- [ ] Items 1 and 2 only (updating a pull request, then an issue), each as one command both APIs call, as `pullwrite.Merge` is.
- [ ] For each, the test that climbs every refusal with each API's answer side by side is written first, against the code as it is, and passes unchanged after.
- [ ] Items 3 and 4 go back to `tasks/backlog/` as a note.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
