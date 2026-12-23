# 124: Merge mutations over GraphQL

Depends on: 120, 121

## Goal

`mergePullRequest`, `updatePullRequestBranch`, `revertPullRequest`, `enablePullRequestAutoMerge` and `disablePullRequestAutoMerge` over GraphQL.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)). Since 2026-12-17 the approach is pragmatic ([contracts](../../docs/contracts.md), [milestones: evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs plus existing captures, label unobserved rules **believed**, refuse unsupported cases with a named 501 / `NOT_IMPLEMENTED` before appending anything, and leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of the Dec 17 REST write cards in `done/` (e.g. [rest-create-review](../done/rest-create-review.md), [rest-create-reply-for-review-comment](../done/rest-create-reply-for-review-comment.md)): command handler, metadata lists, tests (handler, refusals, spec, contract against captures where they exist, agreement, an HTTP client workflow), registered offline contracts, docs.

Merge and update-branch reuse 120 and 121's machinery. `revertPullRequest` opens a new pull request from a real revert commit. Auto-merge depends on checks and branch protection, which are later milestones: model what the docs determine without them (enable on a mergeable PR with no required checks merges or queues as documented, the `autoMergeRequest` field) and refuse the rest by name; if it can't be done honestly, implement it as explicit `NOT_IMPLEMENTED` with a backlog card and say why in the Outcome.

## Done when

- [x] Each mutation implemented or honestly refused, tested, contracts registered, docs updated; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Done 2026-12-18 ([GraphQL merging](../../docs/graphql-pull-requests.md#merging)); no capture sends these mutations, so everything is **believed**.

- `mergePullRequest` appends `pr_merged` as REST's `pulls/merge` does (method, `expectedHeadOid`, headline and body). A stale head, a conflict and an unmet review rule are `UNPROCESSABLE`; REST's unrecorded refusals moved into `pullwrite.Merge` so both APIs share them.
- `updatePullRequestBranch` appends `branches_merged` as `pulls/update-branch` does (`pullwrite.UpdateBranch`, `UpdateBranchMerge`). A stale `expectedHeadOid` is `UNPROCESSABLE`; `REBASE` is not implemented.
- `revertPullRequest` is a new domain event, `commit_reverted`. It is a real git revert (`gitmodel.PlanRevert`, `RevertMessage`) and matches `git revert [-m 1]` byte for byte (`TestRevertMatchesGit`). It goes on `revert-<n>-<head>`, followed by `pr_opened`, both or neither. The projection now keeps a merged pull request's `MergeMethod`, so a rebase of several commits is refused.
- `enablePullRequestAutoMerge` only refuses. It is `UNPROCESSABLE` when the repository doesn't allow it or the pull request is clean, and `NOT_IMPLEMENTED` otherwise, because merging later would need a twin-caused event. It is listed in `fidelity.RefusingWrites`.
- `disablePullRequestAutoMerge` stays outside the gate. Backlog: [auto-merge](../ready/222-auto-merge.md) and [captures](../backlog/capture-graphql-merge-mutations.md).
- Tests:
  - handler tests (`pr_merge_mutation_test.go`)
  - agreement read-back (`writes_pr_merge_graphql_test.go`) and a bump case for `commit_reverted`
  - a workflow, `TestConsumerMergesOverGraphQL`, registered as a contract (24 of 24)
- What the agreement suite selects, samples or skips is unchanged. Mutants were not run.
- Fidelity is unchanged: total 95.7%, writes 97.9%, 0 unexplained. Milestone 4 now stands at GraphQL 238 of 522 fields and 21 of 30 mutations.
