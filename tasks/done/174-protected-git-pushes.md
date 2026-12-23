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

- [x] A real `git push` in a test sees both lines for a writer, a force push and a deletion, and succeeds for an admin when not included; no ref moves and nothing is appended on a refusal.
- [x] Table tests for lock, linear history and signatures at the merge and at each door.
- [x] Workflow test `TestConsumerPushIsProtected` (clone, commit, push refused, push a branch, merge by pull request, pull), registered in `cmd/contracts`.
- [x] Docs: [what a rule does to a branch](../../docs/domain-branch-protection.md#what-a-rule-does-to-a-branch), the build state; `docs/git.md#pushes` for the hook.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**Built.** A real `git push` a branch's rule refuses reads, for a person and for an App's installation token alike:

```
remote: error: GH006: Protected branch update failed for refs/heads/main.
remote: error: Changes must be made through a pull request.
 ! [remote rejected] main -> main (protected branch hook declined)
```

A force push adds `remote: error: Cannot force-push to this branch`; a deletion says `remote: error: Cannot delete this branch`. A push of several refs says why for every one refused, moves none and appends nothing. The reason beside the ref comes from a `proc-receive` hook, in a run on a scratch copy of the repository ([git](../../docs/git.md#pushes)). It could be had without moving a ref outside the log. Any other refusal, a rule's unknown case among them, keeps the twin's words and `pre-receive hook declined`.

`lock`, `linear_history`, `signatures` and `fork_syncing` are off the refused list. The first three hold a merge ([signatures.go](../../internal/eventlog/prdomain/signatures.go)) and an update (`Violations`), in the doc's order; `fork_syncing` is stored and shown only. A locked base and an unsigned commit are `BLOCKED`, a signature the twin can't verify `UNKNOWN`. `asyncBypass`, `viewerCanUpdateBranch` and the deletion of a merged head follow. REST's three `commit-signature-protection` operations are served.

**Captured**: which commits GitHub signs (its own merges, squashes and first commits, not the contents API's), and three of the violations' words, over REST. **Documented**: the GH006 line, and what the three settings mean. **Guessed**: the reason beside the ref, one line per violation, the words for a merge commit and an unsigned one. The lock's words are a third party's.

**Decisions**, all believed, in [the domain doc](../../docs/domain-branch-protection.md):

- A commit GitHub made counts as verified under the rule, though the twin still serves it as `unsigned`.
- B3 is refused by name on both sides.
- Two new open questions, both refused by name: a rebase merge of verified commits (B26), and renaming a locked branch (B27).

**Tests that changed, and why**

- `TestUnbuiltProtectionSettings` and `TestProtectionUnbuilt` lose the settings now built.
- Extended, no expectation loosened: `TestViolations`, `protectionCalls` (three more operations), `TestCommitFromObject`, the projection's oracle `checkPull`, `TestProtectionRESTWritesReadBackAcrossAPIs`.

No seed, fixture, recording or event type changed.

**Fidelity**: 95.8% before and after: 562,749 values compared, 23,404 diverged, 0 unexplained.

**Agreement suite.** `repos/get-commit-signature-protection` joins the reads it leaves out (`gitRESTUnmatched`), as `get-admin-branch-protection` is, and the protection writes test compares that part with the whole rule. Nothing else it selects, samples or skips changed.

**For later cards**

- [175](../ready/175-push-restriction-lists.md): what a change goes against is a list, `BranchChange.against`; the restricted violation goes after the lock, and a creation returns nothing there today. A push then prints it with no change to `gitserve`. At a merge, `ruleGates` is the order.
- [192](../ready/192-example-reviewer-app.md): an App with `contents:write` can push with its installation token, so its bypass attempt reads the lines above (`TestConsumerPushIsProtected` does it with `mender`). Over the REST and GraphQL contents and refs writes an App is still refused by name first.
- 164 and 173 link this card in `ready/`.
