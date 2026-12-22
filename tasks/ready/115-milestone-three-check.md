# 115: Check milestone 3

Depends on: 106 to 114, and card 051's remaining recordings

Needs test org: yes, for any recapture this check finds it needs.

## Goal

Milestone 3 reads MET in `mise run fidelity`, as [milestone scopes](../../docs/milestones-scope.md#how-a-milestone-is-scored) defines it. `causeM3`'s scenario-wide blanket (`declarations_051_milestone3.go`) is gone, and what it covered is fixed or declared by its causes, as card 103 did for milestone 2.

## In scope

- Remove `causeM3` and declare what is left by root cause.
- Every milestone 3 REST operation is recorded in both versions, or the gap has a note saying why.
- Update [milestones.md](../milestones.md) if the milestone's status changed, and the domain's doc if its shape did.

## Done when

- [ ] Milestone 3 reads MET, or the card's Progress names each shortfall with its owner.
- [ ] `mise run verify` passes.

## Progress

2026-12-14 (offline; card 051's remaining recordings need the test org, and admin is flagged):

- **`causeM3` is gone.** What it still covered in `git-rest` is declared in `declarations_051_milestone3.go` by root cause, and fixed where it could be:
  - Fixed: `repos/get-hash-algorithm` sends `X-Accepted-OAuth-Scopes: repo`, as captured (324, 651). Admin's flag is told in the lab at 15:40:19 on 2026-12-03, the second before its commit search's 422 (326, 653); its issue search had answered at 15:26:50 (`issues-rest` 666), and no admin search answered after. It was told on 2026-12-13 before; no other scenario's score moved.
  - Declared under card 109's causes, widened: the Git Data API's commits GitHub signed (`causeWebFlow`), a comparison's abbreviated SHAs in `permalink_url` (`causeShortSHAURL`), and the web-flow and helli33 committers in a merge's commit list (645).
  - New causes: branch protection is not modelled (252 to 263 and 579 to 590, its own milestone); GitHub's contributors list empty while it computes it (325, 652); and the repository's `updated_at` moving at the end of [a] by a write the capture can't single out (the [b] reads' `Last-Modified`, from 344; a recapture with a read between the writes would say which).
  - Replay: 0 unexplained, no stale declaration; `git-rest` diverged 1,508 → 1,484 values.
- `mise run fidelity`'s milestone 3 block: REST 34 of 35 implemented, recorded 33 in `2022-11-28` and 32 in `2026-03-10`; GraphQL 143 of 192 fields, 6 of 6 mutations; values 25,349 compared, 23,865 matched, 0 not implemented, 1,364 fixable, 120 nothing to fix, 0 unexplained. Not MET.
- **Shortfalls, with their owners:**
  - `repos/merge-upstream`: not implemented and unrecorded ([merge upstream](../backlog/merge-upstream.md)).
  - Recordings: `repos/create-using-template` in both versions and `repos/create-fork` in `2026-03-10` (card 051 part 2).
  - 49 GraphQL fields gated: the four signature types' fields (34), `Commit.messageHeadlineHTML`, `messageBodyHTML`, `tarballUrl`, `zipballUrl`, `viewerCanSubscribe`, `viewerSubscription`, `commitUrl` and `commitResourcePath` of `Blob`, `Tree` and `Tag`, `Comparison.id`, `BlameRange.age` and `TreeEntry.isGenerated`, each with its reason and owner in [the git domain](../../docs/domain-git.md#graphqls-blame-files-submodules-and-the-rest); most wait for the `git-graphql` recording (card 051 part 2).
  - Fixable values: GitHub signing its own commits and naming web-flow as their committer (the twin has neither its key nor the account: backlog web-flow-account), branch protection (its own milestone), the repository's storage size, GitHub's asynchronous bumps and the [a] bump above. Whether signing and web-flow belong in `nothingToFix` is a scope call for Jack, not this card.
  - Pushes (card 114) have no recording: GitHub's refusal wording, a protected branch's refusal and `pushed_at` after a push are believed (card 051 part 2's `git-push`).
