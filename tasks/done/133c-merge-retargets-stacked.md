# 133c: Retarget stacked pull requests when a merge deletes their base

Depends on: 133b

## Goal

A merge under `delete_branch_on_merge` whose head branch is another pull request's base, or another open pull request's head, is accepted as GitHub does it, instead of the named NOT_IMPLEMENTED card 133b left (`pullwrite.MergeRetargets`, `pullwrite.MergeDeletesSharedHead`), over REST (`pulls/merge`, `pulls/merge-async`) and GraphQL (`mergePullRequest`).

## Context

Card 133b appends the head branch's `head_ref_deleted` by the merger after `pr_merged` (`pullwrite.MergeCauses`), and keeps a fork's head, the default branch and a branch with a review rule. Two cases are still refused by name, because the domain's `head_ref_deleted` refuses deleting a branch any pull request is based on (`prdomain.ErrRefUnmodelled`, card 128) and GitHub's answer to a shared head isn't known:

- **A stacked pull request.** GitHub's docs ("Managing the automatic deletion of branches"; the 2020 changelog on retargeting) say open pull requests based on the deleted branch are retargeted to the merged pull request's base, with an `automatic_base_change_succeeded` timeline item (`AutomaticBaseChangeSucceededEvent`, or `..._failed` when the retarget can't be made), which card 128 answers as an empty connection today. Model it as a cause or causes appended in the same batch (a base change by the merger, reusing card 132's `pr_edited` base machinery, or a new event if the timeline item needs it), lift the domain's refusal for those, and decide what a closed pull request based on the branch keeps (believed: its base name).
- **A shared head.** Another open pull request from the same branch: whether GitHub deletes the branch (closing that one, as a deleted head does) or keeps it. Believed until captured; the capture tasks are in [merge-endpoint](../backlog/merge-endpoint.md).

All believed until captured, labelled so, with tests, the agreement read-back and a contract.

## Done when

- [x] Both cases served over both APIs, or the shared head kept refused by name with the reason documented; the stacked pull request reads its new base and the timeline item over both APIs; tests, a contract and docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

- **Decision: the retarget is derived, not its own cause.** It is GitHub's rule, applied by the deletion of a merged pull request's head (`head_ref_deleted`). The domain (`prdomain/retarget.go`) and the projection (`prproj/apply_retarget.go`) each derive it, so a seed tells a stacked merge as `pr_merged` and `head_ref_deleted` only. It covers every deletion of a merged head: `delete_branch_on_merge`, `DELETE git/refs` and `deleteRef`. Card 135 can reuse the helpers. The reasons are in [pull request events](../../docs/domain-pull-requests.md#pull-request) and [retargets](../../docs/domain-pull-requests.md#retargets).
- **Served, believed:** each open pull request based on the deleted branch moves onto the merged pull request's base, checked as its own base change. Its merge base, commits, files, outdated threads and test merge follow, and it gets an `updatedAt` bump and an `automatic_base_change_succeeded` event by the deleter (REST events and timeline, GraphQL `AutomaticBaseChangeSucceededEvent` with `oldBase` and `newBase`). A closed pull request based on the branch keeps its base's name, and reopening it is refused (not allowed) while that branch is gone. `viewerCanDeleteHeadRef` is true for a merged pull request's head.
- **Still refused by name:**
  - a retarget that would fail (`pullwrite.MergeRetargetUnmodelled`: GitHub's `automatic_base_change_failed` isn't known);
  - a shared head (`MergeDeletesSharedHead`, unrecorded);
  - a closed, unmerged pull request's head that an open one is based on (GitHub closes those, `base_ref_deleted`).

  `pullwrite.MergeRetargets` is gone. No card 133d was needed: the shared head stays refused, with the reason documented.

- **Tests:**
  - REST, merge-async and GraphQL handler tests, including the refusal;
  - projection tests with the bump oracle extended;
  - a workflow test, `TestConsumerMergesStackedPullRequestBase`, with a contract;
  - an agreement read-back, `TestPullMergeRetargetingReadsBackAcrossAPIs`.

  The capture tasks are in [merge-endpoint](../backlog/merge-endpoint.md). Fidelity is unchanged: 0 unexplained.

- **Agreement suite:** what it selects, samples and skips is unchanged. The timeline entity lists one more item type, and the suite gains one ordinary read-back test.
