# 175: Push restrictions and block creations

Depends on: 173, 174 (both change the update function)

In parallel with: 179.

## Goal

A rule can say who may push to a branch and who may create one that matches, and REST reads and edits those lists of users, teams and Apps.

## Context

[Who gets past](../../docs/domain-branch-protection.md#who-gets-past): an admin, and an App with `administration:write`, is always past a restriction, `enforce_admins` or not; everyone else must be listed, and still needs the pull request and the checks. [What a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch) for creations: only `block_creations` with restrictions stops one, tested by a third party in five cases.

## In scope

- `pushers` and `block_creations` off the refused list. The restricted violation on updates and creations (`ref_created`, a first `commits_pushed`, `createCommitOnBranch`, `commit_reverted`'s new branch, a rename's new name if a rule matches it), first after the lock; the restricted block on a merge by someone not listed (B6: `mergeStateStatus` doesn't move). A creation refused over `POST /git/refs`: a named 501 (B15); over `git push`, the GH006 lines.
- `block_creations` without restrictions is taken and reads back false.
- `restrictions` in `PUT` and in the rendered rule (`url`, `users_url`, `teams_url`, `apps_url` and the lists, in the spec's objects), null to turn it off.
- The 14 operations under `/restrictions`: get and delete it; get, add, set and remove `users`, `teams` and `apps`, each answering the whole list. Read [the spec's bodies](../../docs/domain-branch-protection.md#reading-and-writing-rules): `teams` takes a bare array too. An unknown login, someone without write, an App that isn't installed with `contents:write`, more than 100 in all: a 422 if the spec's description says it, else refused by name.
- `restrictions/apps` for an App: listing itself doesn't grant it anything it hasn't.

## Out of scope

GraphQL's `pushAllowances` (176 and 177 read and write what this enforces).

## Done when

- [ ] Table tests: writer listed, not listed, by team, an App listed and not, an admin with `enforce_admins`, for an update, a creation and a merge; with and without a pull request required.
- [ ] Workflow test `TestConsumerReleaseBranchesAreRestricted` in `internal/server` (a release App alone may create and push `release/*`; a writer's push and branch creation are refused; the lists are edited over REST and it follows), registered in `cmd/contracts`. Its rule is a wildcard: made by a seeded event, or GraphQL if 177 is done.
- [ ] Docs: the restriction rows of [who gets past](../../docs/domain-branch-protection.md#who-gets-past) and of what a rule does to a branch; the build state.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
