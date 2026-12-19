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

- [ ] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.
