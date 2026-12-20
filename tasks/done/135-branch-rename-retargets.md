# 135: Branch renames that move pull requests

Depends on: 128b

## Goal

Renaming a default branch, or a branch an open pull request uses as its base or head, is accepted and moves what GitHub's docs say it moves ("Renaming a branch": pull requests retargeted, the default branch updated), believed until captured.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `branch-rename-retargets` (folded in here):

Card 110's `branch_renamed` refuses, as not implemented (`prdomain.ErrRefUnmodelled`), to rename:

- the default branch, which GitHub makes the new name the default;
- a branch an open pull request uses as its base, which GitHub moves to the new name;
- a branch a pull request uses as its head, which GitHub moves too (open ones) and whose closed pull requests keep the old name;
- a branch with review rules, whose rules GitHub moves with it.

None of these is captured (`git-rest` renames a branch nothing names), so what GitHub records is unknown: whether the pull request's timeline gains a `base_ref_changed` or a rename event, whether `updatedAt` bumps, and what `head.ref` reads afterwards for a closed pull request. Capture a rename of each kind in the lab (the default branch of a throwaway repository, the base and the head of an open pull request, the head of a closed one), then model the retargeting in `applyBranchRenamed` and lift the refusals.

## Done when

- [x] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

`branch_renamed` now accepts a rename of the default branch, of a branch with review rules, and of a branch that pull requests use. It moves what GitHub's docs say it moves. All of this is **believed**: no capture has it ([retargets](../../docs/domain-pull-requests.md#retargets)).

- **Open pull requests based on the branch** are retargeted onto the new name through card 133c's machinery (`retargetsOf` and `applyRetargets`).
  - The rename moves no commit, so `base_sha` is kept and there is no git recompute.
  - Each gets a `base_ref_changed` event (`BaseRefChangedEvent`) by the renamer.
  - Each bumps `updatedAt` at once (a new rule in `bump.go`, which the oracle follows).
- **Open pull requests from the branch**, forks included, follow the new name with no event and no bump.
- **Closed and merged pull requests** keep the old names.
- **The default branch** follows the rename in the organisation domain, in the projection and in the clone's `HEAD`. So do the branch's **review rules**.
- **What stays refused:** a writer (not admin) renaming the default branch. It is refused by name, as `prdomain.ErrDefaultBranchNeedsAdmin`, a REST 501, because GitHub's answer isn't captured.
- **Tests:**
  - `TestBranchRenameRetargets` (REST).
  - `TestBranchRenameReadsBackAcrossAPIs` (agreement).
  - Four new cases in `TestBumpRulesThroughTheAPIs`.
  - Renames in the prproj oracle story.
  - The workflow `TestConsumerRenamesDefaultBranch`, registered as a contract.
- **Capture tasks:** [capture-branch-rename](../backlog/capture-branch-rename.md).

The agreement suite's selection, sampling and skipping are unchanged. It gains only one read-back test and bump cases, and adds no new entity or comparison.
