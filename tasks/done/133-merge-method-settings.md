# 133: Repository merge method settings

Depends on: 128b

## Goal

A repository's `allow_merge_commit`, `allow_squash_merge` and `allow_rebase_merge` are modelled settings, changeable over REST, read over both APIs, and a merge by a method that is off is refused as GitHub refuses it. Include `allow_auto_merge`, `delete_branch_on_merge`, `allow_update_branch` and the squash and merge commit title and message settings if they are still constants and cheap to model alongside.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `merge-method-settings` (folded in here):

`allow_merge_commit`, `allow_squash_merge` and `allow_rebase_merge` (GraphQL `mergeCommitAllowed`, `squashMergeAllowed`, `rebaseMergeAllowed`) are always true (`orgproj.Repo.MergeMethods`). Cards 072 and 073 answer a create or update that turns one off as "not implemented". Modelling them means three more `RepoSettings` fields (and `RepoSettingsChange`), a pull request merge by a method not allowed refused (REST 405 "Merge method … is not allowed", GraphQL's error, both to capture), GitHub's rule that at least one stays on (422, believed), and GraphQL's `updateRepository` has no input for them (REST only).

## Done when

- [x] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

`allow_merge_commit`, `allow_squash_merge` and `allow_rebase_merge` are now modelled `RepoSettings`. They are true by default, as captured. They change on `repo_settings_changed` and `repo_created`, over REST only, because `updateRepository` has no input for them. REST reads them (to push and above) and so does GraphQL's `mergeCommitAllowed` and the others (to every reader). All the rules below are **believed**: no capture shows them.

- Refusals:
  - A merge by a method that is off: REST `pulls/merge` 405 "Merge commits are not allowed on this repository." (or "Squash merges", "Rebase merges"; `prdomain.MethodNotAllowed`), GraphQL `mergePullRequest` `UNPROCESSABLE` in the same words, and `merge-async` an unrecorded 501. Checked in the domain after the async check.
  - No method left on: 422 with a `custom` error on `allow_merge_commit` ("You must select at least one option for merging pull requests."; "Repository creation failed." on a create; `orgdomain.ErrNoMergeMethod`).
- Merges with no title or message now follow the commit title and message settings (`PR_TITLE`, `PR_BODY`, `BLANK`, `COMMIT_MESSAGES`, `prdomain.MergeText`). So 129b's NOT_IMPLEMENTED on `viewerMergeHeadlineText` and `viewerMergeBodyText` under non-default settings is lifted. Both a method that's off and `REBASE` stay NOT_IMPLEMENTED there.
- `delete_branch_on_merge`: a merge under it is refused by name (`pullwrite.MergeDeletesBranch`, `prdomain.ErrMergeUnmodelled`) rather than leave the branch behind. Card [133b](../ready/133b-delete-branch-on-merge.md) models the deletion, and card 131 now depends on it. `allow_auto_merge` and `allow_update_branch` were already modelled (card 066); `allow_update_branch` gates nothing in the API (believed).
- Tests:
  - REST: `TestMergeMethodSettings`, `TestCreateWithMergeMethods`, `TestMergeFollowsCommitSettings`, `TestMergeDeletingBranchRefused`, and the refusal tables.
  - GraphQL: `TestMergeTextFollowsSettings` and `TestMergeMethodNotAllowedOverGraphQL`. `TestNoMergeMethodCause` became `TestNoAutoMergeCause`.
  - Agreement: `TestRepoSettingsWritesReadBackAcrossAPIs` now turns two methods off before `entityAgrees`.
  - Workflow and contract: `TestConsumerFollowsSquashOnlyPolicy`.
- Capture tasks were added to [merge-endpoint](../backlog/merge-endpoint.md) and [capture-pull-viewer-fields](../backlog/capture-pull-viewer-fields.md).
- Fidelity is unchanged: 0 unexplained, offline total 95.7%, writes 98.1%. No recording turns a method off or merges under non-default settings.
- Contracts: 32 of 32 pass.
- The agreement suite's selection, sampling and skipping are unchanged. One existing test's PATCH body grew, and no entity, column or shard changed.
