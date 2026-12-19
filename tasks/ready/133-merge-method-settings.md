# 133: Repository merge method settings

Depends on: 128b

## Goal

A repository's `allow_merge_commit`, `allow_squash_merge` and `allow_rebase_merge` are modelled settings, changeable over REST, read over both APIs, and a merge by a method that is off is refused as GitHub refuses it. Include `allow_auto_merge`, `delete_branch_on_merge`, `allow_update_branch` and the squash and merge commit title and message settings if they are still constants and cheap to model alongside.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `merge-method-settings` (folded in here):

`allow_merge_commit`, `allow_squash_merge` and `allow_rebase_merge` (GraphQL `mergeCommitAllowed`, `squashMergeAllowed`, `rebaseMergeAllowed`) are always true (`orgproj.Repo.MergeMethods`). Cards 072 and 073 answer a create or update that turns one off as "not implemented". Modelling them means three more `RepoSettings` fields (and `RepoSettingsChange`), a pull request merge by a method not allowed refused (REST 405 "Merge method … is not allowed", GraphQL's error, both to capture), GitHub's rule that at least one stays on (422, believed), and GraphQL's `updateRepository` has no input for them (REST only).

## Done when

- [ ] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.
