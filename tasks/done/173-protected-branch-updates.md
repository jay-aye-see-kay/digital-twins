# 173: Updating a protected branch over the APIs

Depends on: 169

In parallel with: 172, or 177. Not with 174 or 175.

## Goal

Moving, deleting or committing to a protected branch through the APIs is allowed or refused as GitHub does, in its words, for writers, admins and bypassers; `allow_force_pushes` and `allow_deletions` work.

## Context

[What a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch): the violations, their order and words, and how each door wraps them. `git-rest` 252 to 263 and 579 to 590 recorded it: the refs API's 422s, contents' 409, an admin with `enforce_admins` on and off. Today [events_ref.go](../../internal/eventlog/prdomain/events_ref.go) ignores protection, contents and `createCommitOnBranch` refuse a writer by name, and `branches_merged` refuses any protected base.

## In scope

- **The function**, pure, in `prdomain`: rule, actor, and what is asked (an update with the commits it brings and whether it is a fast-forward, a creation, a deletion) in; violations in order out, or `ErrProtectionUnmodelled`. Built here: pull request required, required checks on the new tip (`Gate`, without a pull request), force push, deletion. 174 adds lock, merge commits and signatures, 175 restrictions. The domain's error carries the violations.
- **The doors**: `ref_updated`, `ref_deleted`, `commits_pushed`, `file_committed`, `file_deleted`, `branch_committed`, `branches_merged`, and a pull request's update-branch onto a protected head. REST: `git/update-ref` and `delete-ref` 422 with `documentation_url`, contents 409 with its prefix. GraphQL: `UNPROCESSABLE`. `POST /merges` and update-branch: allowed when nothing is violated, else a named 501 (B15). A push of a pull request's own head onto its base: by name (B14).
- `force_pushes`, `deletions` and `force_pushers` off the refused list. Both are for everyone, admins included; `force_pushers` can only come from a seed until 177.
- `delete_branch_on_merge` with a head that may not be deleted: refused by name before the merge (B11). Renaming a protected branch needs admin.
- **Seeds**: a story or test that has a writer push to a protected branch now fails, as on GitHub. Fix the story (the owner pushes, or the rule comes after), moving no sequence number in `base.jsonl` if it can be helped.
- **The replay**: `git-rest` 252 to 263 and 579 to 590 match; `causeBranchProtection` goes.

## Out of scope

`git push`'s answer to the client (174: until then it prints the domain's error, as now). Creations (nothing refuses one until 175).

## Done when

- [x] A table test of the function, and one of each door's status and body, for a writer, an admin with `enforce_admins` on and off, and a bypasser.
- [x] `declarations_051_milestone3.go` no longer declares protection, and the fidelity report's score doesn't fall.
- [x] Workflow test `TestConsumerIsKeptOffMain` in `internal/server` (a bot account's `updateRef`, contents write and branch deletion are refused in GitHub's words, and the same work through a pull request lands), registered in `cmd/contracts`.
- [x] Docs: [what a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch), the build state; `docs/domain-git.md`'s Contents and Branches paragraphs on protection link there.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** One pure function, `prdomain.Violations` ([update.go](../../internal/eventlog/prdomain/update.go)), says what a branch's rule refuses an update, a creation or a deletion for: a pull request required, the required checks, a force push, a deletion. Every event that moves or deletes a branch asks it, whatever its source. The error is `ErrBranchProtected`, with the violations (`ProtectionWords` gives GitHub's message), and each API wraps it: the refs API's 422, contents' 409 with its prefix, GraphQL's `UNPROCESSABLE`, a named refusal for `POST /merges` and the two update-branches (B15). `force_pushes`, `deletions` and `force_pushers` are off the refused list; the first two are written and read over REST.

`viewerCanEditFiles`, `viewerCanApplySuggestion` and `viewerCanDeleteHeadRef` are now false where the rule refuses the viewer, and "not implemented" only where the answer isn't known. `viewerCanUpdateBranch` stays "not implemented" where the rule refuses, as its mutation is.

**Captured**: the refs API's 422s, the forced update's two messages, the deletion, contents' create, an admin's write with `enforce_admins` off. **Believed**: the rest, GraphQL's answers among them.

**Decisions**, all believed, in [the domain doc](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch):

- What is wrong with the request itself (a stale `sha`, not a fast-forward without `force`) is answered before the rule is asked.
- The checks are named only to someone the rule doesn't send to a pull request.
- One unknown (B12, B13) makes the whole answer a named refusal.
- Deleting the default branch stays refused by name, protected or not.

**Seed.** Event 59 of `base.jsonl`, the scaffold on `main`, was pushed by alice under a rule that holds her. Owen pushes it now, as her commit. That line alone changed, in the base and in the eight stories that start with it. No sequence number, ID or SHA moved: the refs, commits, pull requests and repositories read byte for byte the same over REST from the old seed and the new.

**Tests that changed, and why**

- A writer pushed straight to `acme/api`'s protected `main`; owen does now: `TestBumpRulesThroughTheAPIs`, `TestUpdateCheckSuitePreferencesGraphQL`, `TestGitExtrasReads` (as alice's commits), `TestCommunityFiles`, both `TestPullFilesRenamedAndBinary`, `TestPullRebaseable`, `TestPullDiffAndPatchOfABinaryFile`, `TestMergeAnswers`. In `TestAppMergesPull` alice's push comes before the rule.
- `TestBranchRenameOntoDeletedNameWithRule`: the rule on the name allows deletions, or the name couldn't go.
- `TestProtectedContentsWrites`, `TestContentsWritesPastProtection`, `TestCommitsPastARule`: held writers get GitHub's words, not a named refusal. In the last, owen and mia are bypassers with admins included, so they stay refused by name (B12).
- `TestDirectBranchMergeRefusesChecksOnlyProtection` is now `TestDirectBranchMergeAsksForChecks`: bob is refused for the check, and an admin merges.
- `TestUnbuiltProtectionSettings` and `TestProtectionUnbuilt` lose the settings now built.
- `TestMergeDeletion` and `TestMergeKeepsHeadBranch`: under `delete_branch_on_merge` a head its rule keeps from deletion refuses the merge by name (B11), where the merge went ahead and kept the branch. One whose rule allows deletions goes.

**Fidelity**: 95.8% before and after, up by 0.04 of a point: 23,632 values diverged of 562,801 before, 23,404 of 562,749 now, 0 unexplained. `causeBranchProtection` is gone, with its steps. 252 to 263 and 579 to 590 match whole, but for the branch reads 253 and 580: GitHub's signature on, and account for, the commit it made, declared before under their own causes.

**Agreement suite.** Nothing it selects, samples or skips changed. One event in its bump table is told by owen instead of alice.

**For later cards**

- [174](../ready/174-protected-git-pushes.md): a push asks the function already (`checkUpdate` from `commits_pushed`, `checkDeletion` from `ref_deleted`), and the client reads the domain's error. Lock, linear history and signatures go in `Violations`, in the doc's order; `BranchChange` has the new commits' SHAs only, so it needs what each commit is. Its message for `git push` is one line per violation, so take the list, not `ProtectionWords`.
- [175](../ready/175-push-restriction-lists.md): `Violations` allows every creation. A push that makes a branch asks it; `ref_created` and `commit_reverted` don't yet.
- [177](../ready/177-graphql-protection-mutations.md): `force_pushers` works from a seed.
- [192](../ready/192-example-reviewer-app.md): an App's token can't write contents or refs, so its attempt to get round the pull request is refused by name before the rule is asked. To show a refusal in GitHub's words, use a bot account, as `TestConsumerIsKeptOffMain` does, or the App's own refused merge.
- 164, 167 and 169 link this card in `ready/`.
