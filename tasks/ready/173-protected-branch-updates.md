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

- [ ] A table test of the function, and one of each door's status and body, for a writer, an admin with `enforce_admins` on and off, and a bypasser.
- [ ] `declarations_051_milestone3.go` no longer declares protection, and the fidelity report's score doesn't fall.
- [ ] Workflow test `TestConsumerIsKeptOffMain` in `internal/server` (a bot account's `updateRef`, contents write and branch deletion are refused in GitHub's words, and the same work through a pull request lands), registered in `cmd/contracts`.
- [ ] Docs: [what a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch), the build state; `docs/domain-git.md`'s Contents and Branches paragraphs on protection link there.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
