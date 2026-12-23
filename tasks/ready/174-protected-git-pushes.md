# 174: Protected git pushes, lock, linear history and signatures

Depends on: 173

In parallel with: 177. Not with 175.

## Goal

`git push` to a protected branch is refused with GitHub's GH006 lines, and a rule can lock a branch, keep it linear or require signed commits, at the merge and at every update.

## Context

[What a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch) for the words and the push's shape, and [to a merge](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-merge) for the same settings there. A push's refusal goes out through the `pre-receive` hook ([git](../../docs/git.md#pushes), [push.go](../../internal/github/gitserve/push.go)): the hook prints the message, and git itself reports the ref as `pre-receive hook declined` where GitHub reports `protected branch hook declined`.

## In scope

- **The push's answer**: per refused ref, the `GH006` line, then a line per violation. Other refusals keep the twin's own words, still told apart. Try a `proc-receive` hook (git 2.29 or later) for the ref's reason; if it can't be had without moving refs outside the log, keep git's words and say so in `docs/git.md`. All or nothing stays (B16).
- **Lock**: the merge block, the update and deletion violation (even with `deletions` on), an admin past it unless included, a bypasser not. `fork_syncing` is stored and shown, with no effect until `merge-upstream` is served; the doc says so.
- **Linear history**: a merge by the `merge` method refused (not `squash` or `rebase`), an update that brings a merge commit refused, `mergeStateStatus` unmoved. Turned on where neither squash nor rebase is allowed, or both turned off under it: refused by name (B3). `POST /merges` and update-branch make merge commits, so they meet it too.
- **Signatures**: an unsigned commit blocks the merge, whatever the method, and an update. A commit that carries a signature (`gpgsig`, kept verbatim from a push) can't be verified by the twin: refused by name. REST's `repos/get-`, `create-` and `delete-commit-signature-protection`.
- All four off the refused list, in the shared functions of 169 and 173, domain and projection alike.

## Out of scope

Verifying signatures. Merge queue, rulesets.

## Done when

- [ ] A real `git push` in a test sees both lines for a writer, a force push and a deletion, and succeeds for an admin when not included; no ref moves and nothing is appended on a refusal.
- [ ] Table tests for lock, linear history and signatures at the merge and at each door.
- [ ] Workflow test `TestConsumerPushIsProtected` (clone, commit, push refused, push a branch, merge by pull request, pull), registered in `cmd/contracts`.
- [ ] Docs: [what a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch), the build state; `docs/git.md#pushes` for the hook.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
