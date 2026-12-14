# 110: Branches: list, get, rename, merge, merge upstream

Depends on: 107, 109

Needs test org: no for REST: `git-rest`'s branches section, `merge-ok` and `new-repos` (`repos/get-branch`, `repos/list-branches`). `repos/merge-upstream` has no recording yet (card 051 part 2); until it does, its answers are believed. GraphQL's `mergeBranch` needs `git-graphql`.

Shared files: `internal/eventlog/prdomain` (`events_branch.go`), `internal/github/rest/service_branch.go`, `internal/github/graphql/mutation_branch.go`, `operations.txt`, both `fields.txt`, `internal/fidelity/declarations_110_branches.go`.

## Goal

`repos/list-branches`, `repos/get-branch`, `repos/rename-branch`, `repos/merge` and `repos/merge-upstream` answer as GitHub's do, and GraphQL's `mergeBranch` matches `repos/merge`.

## Context

- A branch's body is its name, its commit (the full repository commit body on a get), `protected`, and `protection`/`protection_url`. Branch protection is its own later milestone, so read `protected` from the model's review rules and declare what protection itself needs.
- Renaming a branch moves open pull requests' bases and heads that name it, and the default branch if it is the one renamed. GitHub also leaves a redirect, which is believed. `git-rest` records the rename's answer.
- `repos/merge` makes a merge commit with GitHub's message (`Merge <head> into <base>`), committed by GitHub. It answers 201 with the commit, 204 when there is nothing to merge, 409 for a conflict and 404 for a missing base or head. `gitmodel.MergeTrees` already makes pull request merges.
- `merge-upstream` fast-forwards a fork's branch to its source's, or answers with GitHub's merge type.

## In scope

- Events `branch_renamed` and `branches_merged`, with GitHub's refusals, and `merge-upstream` as a merge or fast-forward event on the fork.
- The five REST operations, both versions.
- GraphQL: `mergeBranch`, with its payload.

## Out of scope

- Branch protection reads and writes (a later milestone). `protection` is a constant or declared.

## Done when

- [x] The branch steps of `git-rest`, `merge-ok` and `new-repos` replay with their divergences fixed or declared.
- [x] `mise run verify` passes.

## Outcome

- **Domain** (`prdomain/events_branch.go`): `branch_renamed` (write; the new name valid and free; the default branch, a pull request's branch or a protected one not implemented, see [a branch rename that retargets](../backlog/branch-rename-retargets.md)) and `branches_merged` (write; a head by branch or SHA; nothing to merge, base or head missing and conflicts as sentinels; a merge commit by `PlanMerge`, committed by GitHub; a push to the base, so pull requests react as to any push). The projection keeps `renamed_branches` for the old names' redirects; `Reader.Branches` adds `protected` (review rules) and the renames. Bumps: a rename none, a merge as a push to the base (both believed).
- **REST** (`service_branch.go`): list (with `protected=`), get (with the 301 of an old name), rename and merge, both versions, with `git-rest`'s messages. A 301 now carries GitHub's OAuth and media headers (captured 657); branches-where-head reads `protected` from the review rules.
- **GraphQL** (`mutation_branch.go`): `mergeBranch`, the same event. Unrecorded refusals are not implemented.
- **Replay**: `git-rest` 298 to 337 and 625 to 664, but for the steps reading or merging into `contents-a`/`contents-b` (card 111's contents API made their commits), replay with no unexplained divergence, as do `merge-ok`'s and `new-repos`' branch reads; `fidelity diff all` has 0 unexplained. Declared: step 330's old name still answering before the redirect existed (asynchronous, `declarations_110_branches.go`); the web-flow and outside-account committers extend card 109's causes to branch reads and merges.
- **Agreement**: `repository branches` and `branch` entities (against `Repository.refs` and `Repository.ref`), and `TestBranchRESTWritesReadBackAcrossAPIs` sends rename, merge and `mergeBranch`.
- **Deferred**: `repos/merge-upstream` stays not implemented (no recording, and a cross-repository write): [merge upstream](../backlog/merge-upstream.md).
