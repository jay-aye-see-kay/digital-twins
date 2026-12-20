# 137: refs/pull/N/merge in clones

Depends on: 128b

## Goal

A clone advertises and serves `refs/pull/<n>/merge` for open pull requests that merge cleanly, holding the test merge commit the APIs already name, and drops it on a conflict, close or merge.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `test-merge-refs` (folded in here):

Card 031 made GitHub's test merge (`test_merges` in prproj, `gitmodel.Store.TestMergeCommit`), served as REST's `merge_commit_sha` and GraphQL's `potentialMergeCommit`, but a clone doesn't advertise `refs/pull/<n>/merge` and doesn't hold the commit (it isn't in `git_commits`, and the merged tree isn't kept). GitHub advertises the ref for open pull requests that merge cleanly (observed on `octocat/Hello-World`). Serving it needs the merged tree's blobs and trees written by `gitrepo`, and a rule for when the ref goes (a conflict, a close, a merge). The twin's SHAs are its own (GitHub's test merges hash from no unsigned candidate), so a clone would agree with the twin's APIs, not GitHub's.

## Done when

- [x] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

`refs/pull/<n>/merge` is served in clones, the REST refs API and GraphQL's `Repository.ref` and `refs`, all believed: GitHub advertising merge refs for some pull requests is observed (`octocat/Hello-World`, 2026-11-30), but no capture says when one comes and goes.

- **The rule.** An open pull request whose test merge is readable now has the ref, at the commit `merge_commit_sha` and `potentialMergeCommit` name at that moment (`shownMergeSHA`, so it follows the push lag and the mergeable window). A conflict, a close, a merge or a null `mergeable` drops it; a reopen or either side moving makes it again. Drafts keep it (believed).
- **The commit.** No new stored state: a read makes each test merge again from its parents and the identities and dates `test_merges` holds, and checks its SHA against the stored one (`prproj/read_testmerge.go`). So a clone, `commits/{sha}`, `commits/refs/pull/N/merge`, git data reads and GraphQL's `Ref.target` all serve the same bytes. Old test merges stay readable by SHA, as on GitHub until its gc (believed).
- **Refs APIs.** `refs/pull/` was refused 501 and `NOT_IMPLEMENTED` where a listing would include a merge ref; both now list `refs/pull/N/head` and `/merge`.
- **Still refused:** writes to `refs/pull/` (501, as before). A write naming a test merge SHA (a ref at it, a commit with it as parent) answers 422 "Object does not exist", because the write side's store doesn't hold test merges; GitHub is believed to accept it. Both are in [capture-pull-extras](../backlog/capture-pull-extras.md), with the ref's lifetime to capture.
- **Fidelity:** 0 unexplained; offline total 95.8%, writes 98.1%, unchanged. No recording reads a merge ref, and the unsupported request baseline is unchanged.
- **Tests:** `TestPullMergeRefs` (REST and GraphQL), `TestCloneAgreesWithAPIs` (the clone's merge refs against `merge_commit_sha` and `potentialMergeCommit`, byte for byte), `TestRefReads` and `TestGitRef` updated, and the workflow `TestConsumerChecksOutTestMerge` (a CI runner fetching and checking out the merge ref with git), registered as a contract.

The agreement suite's selection, sampling and skipping are unchanged.
