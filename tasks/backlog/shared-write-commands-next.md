# The next shared write command

What is left of cards [283](../done/283-shared-update-commands.md) and [288](../done/288-shared-review-submission.md): a write that could be one command both APIs call, as merging, updating and reviewing a pull request are ([commands](../../docs/event-log.md#commands)).

**Updating a branch**: `pulls/update-branch` and `updatePullRequestBranch`. Short, but the check of the expected head is made in both handlers. Do it when one of them next changes. First write the test that climbs every refusal with each API's answer side by side, against the code as it is (`TestMergeAnswers`, `TestPullUpdateAnswers` and `TestReviewCreateAnswers` are the examples).

Updating a plain issue waits on [a decision about its differences](update-issue-differences.md).
