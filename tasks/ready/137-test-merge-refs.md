# 137: refs/pull/N/merge in clones

Depends on: 128b

## Goal

A clone advertises and serves `refs/pull/<n>/merge` for open pull requests that merge cleanly, holding the test merge commit the APIs already name, and drops it on a conflict, close or merge.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `test-merge-refs` (folded in here):

Card 031 made GitHub's test merge (`test_merges` in prproj, `gitmodel.Store.TestMergeCommit`), served as REST's `merge_commit_sha` and GraphQL's `potentialMergeCommit`, but a clone doesn't advertise `refs/pull/<n>/merge` and doesn't hold the commit (it isn't in `git_commits`, and the merged tree isn't kept). GitHub advertises the ref for open pull requests that merge cleanly (observed on `octocat/Hello-World`). Serving it needs the merged tree's blobs and trees written by `gitrepo`, and a rule for when the ref goes (a conflict, a close, a merge). The twin's SHAs are its own (GitHub's test merges hash from no unsigned candidate), so a clone would agree with the twin's APIs, not GitHub's.

## Done when

- [ ] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.
