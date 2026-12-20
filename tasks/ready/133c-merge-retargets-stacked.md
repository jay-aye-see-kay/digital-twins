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

- [ ] Both cases served over both APIs, or the shared head kept refused by name with the reason documented; the stacked pull request reads its new base and the timeline item over both APIs; tests, a contract and docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.
