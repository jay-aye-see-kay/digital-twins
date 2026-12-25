# The next shared write commands

What is left of card [283](../done/283-shared-update-commands.md): writes that could be one command both APIs call, as merging and updating a pull request are ([commands](../../docs/event-log.md#commands)). In this order:

1. **Submitting a review**: `pulls/create-review` and `pulls/submit-review`, `addPullRequestReview` and `submitPullRequestReview`. `reviewwrite` already has each refusal; what is still written twice is their order. The order may differ between the APIs today, so write the ladder test first and record any difference.
2. **Updating a branch**: `pulls/update-branch` and `updatePullRequestBranch`. Short, but the check of the expected head is made in both handlers. Do it when one of them next changes.

Updating a plain issue waits on [a decision about its differences](update-issue-differences.md).

For each, first write the test that climbs every refusal with each API's answer side by side (`TestMergeAnswers` and `TestPullUpdateAnswers` are the examples) against the code as it is.
