# 133b: Delete the head branch on merge

Depends on: 133

## Goal

A merge in a repository with `delete_branch_on_merge` on deletes the pull request's head branch, as GitHub does, over REST (`pulls/merge`, `pulls/merge-async`) and GraphQL (`mergePullRequest`), instead of the named NOT_IMPLEMENTED card 133 left (`pullwrite.MergeDeletesBranch`, `prdomain.ErrMergeUnmodelled`).

## Context

Card 133 models the merge methods and the commit title and message settings; `delete_branch_on_merge` is a modelled setting (card 066) that a merge doesn't yet obey, so it refuses by name rather than leave the branch behind. The deletion is the `head_ref_deleted` cause (`prdomain.HeadRefDeleted`, card 099): decide whether the merge appends it after `pr_merged` in the same command, who its actor is (believed: the merger), what happens to other open pull requests from the same branch and to pull requests based on it (GitHub retargets those to the merged pull request's base: card 135's machinery), and a head in a fork (not deleted). All believed until captured; add the capture tasks to `backlog/merge-endpoint.md`.

## Done when

- [x] A merge under the setting deletes a same-repository head, with the `head_ref_deleted` timeline item over both APIs, the ref gone in a clone, and the pull request's `head.repo` as GitHub's button leaves it; the NOT_IMPLEMENTED is lifted; tests, a contract and docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

- **Decision: the deletion is its own cause.** The merge handlers (REST `pulls/merge` and `pulls/merge-async`, GraphQL `mergePullRequest`) append `head_ref_deleted` by the merger right after `pr_merged`, in one batch, both or neither (`pullwrite.MergeCauses`). The projection doesn't derive it. GitHub shows the deletion as its own timeline event with an actor, the same as the "Delete branch" button's. The setting is a policy for that button, not a rule of the merge. A seed tells such a merge as two events. `prdomain.ErrMergeUnmodelled` and `pullwrite.MergeDeletesBranch` are gone. The reasons are in [pull request events](../../docs/pull-request-events.md#decisions).
- **Served, believed:** a same-repository head branch is deleted:
  - it is gone from the branches API and from a clone;
  - `refs/pull/N/head` stays;
  - `head` keeps its `ref`, `sha` and `repo`;
  - the events and timeline end `merged`, `closed`, `head_ref_deleted`.

  A fork's head, the default branch and a branch with a review rule are kept, and the merge appends only `pr_merged` (`pullwrite.MergeDeletion`, `prproj.Reader.HeadBranchUse`).

- **Refused by name**, appending nothing:
  - a head branch another open pull request also heads (`MergeDeletesSharedHead`, unrecorded);
  - a head branch another pull request is based on (`MergeRetargets`). GitHub retargets those, which is new card [133c](../ready/133c-merge-retargets-stacked.md), and card 131 now depends on it.
- **Tests:**
  - REST, merge-async and GraphQL handler tests;
  - a unit table for `MergeDeletion`;
  - a clone test in gitserve;
  - a workflow test, `TestConsumerMergesDeletingHeadBranch`, with a contract;
  - an agreement read-back, `TestPullMergeDeletingHeadReadsBackAcrossAPIs`.

  `fidelity.WriteEffects` lists `head_ref_deleted` for the three merge operations. No lab repository turns the setting on, so fidelity is unchanged: 0 unexplained. The capture tasks are in [merge-endpoint](../backlog/merge-endpoint.md).

- **Agreement suite:** what it selects, samples and skips is unchanged. No entity, shard, sampling or trace rule changed; the suite gains one ordinary read-back test.
