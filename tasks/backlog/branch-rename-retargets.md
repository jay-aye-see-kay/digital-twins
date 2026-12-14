# A branch rename that retargets

Card 110's `branch_renamed` refuses, as not implemented (`prdomain.ErrRefUnmodelled`), to rename:

- the default branch, which GitHub makes the new name the default;
- a branch an open pull request uses as its base, which GitHub moves to the new name;
- a branch a pull request uses as its head, which GitHub moves too (open ones) and whose closed pull requests keep the old name;
- a branch with review rules, whose rules GitHub moves with it.

None of these is captured (`git-rest` renames a branch nothing names), so what GitHub records is unknown: whether the pull request's timeline gains a `base_ref_changed` or a rename event, whether `updatedAt` bumps, and what `head.ref` reads afterwards for a closed pull request. Capture a rename of each kind in the lab (the default branch of a throwaway repository, the base and the head of an open pull request, the head of a closed one), then model the retargeting in `applyBranchRenamed` and lift the refusals.
