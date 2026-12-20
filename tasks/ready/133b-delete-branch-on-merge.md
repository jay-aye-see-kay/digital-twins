# 133b: Delete the head branch on merge

Depends on: 133

## Goal

A merge in a repository with `delete_branch_on_merge` on deletes the pull request's head branch, as GitHub does, over REST (`pulls/merge`, `pulls/merge-async`) and GraphQL (`mergePullRequest`), instead of the named NOT_IMPLEMENTED card 133 left (`pullwrite.MergeDeletesBranch`, `prdomain.ErrMergeUnmodelled`).

## Context

Card 133 models the merge methods and the commit title and message settings; `delete_branch_on_merge` is a modelled setting (card 066) that a merge doesn't yet obey, so it refuses by name rather than leave the branch behind. The deletion is the `head_ref_deleted` cause (`prdomain.HeadRefDeleted`, card 099): decide whether the merge appends it after `pr_merged` in the same command, who its actor is (believed: the merger), what happens to other open pull requests from the same branch and to pull requests based on it (GitHub retargets those to the merged pull request's base: card 135's machinery), and a head in a fork (not deleted). All believed until captured; add the capture tasks to `backlog/merge-endpoint.md`.

## Done when

- [ ] A merge under the setting deletes a same-repository head, with the `head_ref_deleted` timeline item over both APIs, the ref gone in a clone, and the pull request's `head.repo` as GitHub's button leaves it; the NOT_IMPLEMENTED is lifted; tests, a contract and docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.
