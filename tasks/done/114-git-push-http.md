# 114: Pushes over smart HTTP

Depends on: 106, 107

Needs test org: yes, for `git-push` (card 051 part 2): what the API shows after a push (refs, `pushed_at`, commits) and GitHub's refusals (non-fast-forward, protected branch, a viewer without write). Until then the push path is built against git itself and GitHub's answers are believed.

Shared files: `internal/server/gitserve`, `internal/gitrepo`, `internal/eventlog/prdomain` (`commits_pushed` gains a verbatim form), `docs/git.md`, AGENTS.md's git section.

## Goal

`git push` to the twin works. A `pre-receive` step makes the push a command handler: check the caller's permission, validate against the projection, append one event holding the pushed objects verbatim, apply it, and refuse with GitHub's message otherwise, before any ref moves. A clone and both APIs then agree on what was pushed.

## Context

- This is the second half of [git push groundwork](../backlog/git-push-groundwork.md): "taking a push" and "the git binary". Card 106 already did the first half.
- Today the twin answers `git-receive-pack` with 501 `not implemented: pushes` ([git](../../docs/git.md#who-may-clone-what)).
- The bare repository has one owner, the projection. Pushed objects count only once their event is appended, and the next snapshot keeps them.

## In scope

- `git-receive-pack` through `git http-backend`, with a hook (or reading the pack with `git index-pack`/`cat-file --batch` before the refs update) that turns the ref updates into one `commits_pushed` per ref, carrying the objects as git sent them.
- GitHub's refusals as git shows them (`remote: error: ...`), and a non-fast-forward rejected unless forced.
- A minimum git version checked at startup, and the git oracle tests failing rather than skipping under `mise run verify` (from the groundwork card). Update AGENTS.md's git section (`pre-receive`, not `post-receive`).
- Delete the backlog card once both halves are done.

## Out of scope

- SSH (later, [milestone scope](../../docs/milestones-scope.md#git-transports)).

## Done when

- [x] A test pushes with the git binary, then reads the commit back through REST, GraphQL and a clone, and all three agree.
- [x] `mise run verify` passes.

## Outcome

Done 2026-12-14. `git push` to the twin works over smart HTTP, as a command handler through the one append function ([pushes](../../docs/git.md#pushes)).

- **The receive path** (`gitserve/push.go`). Receive-pack runs twice through `git http-backend` under the twin's lock, configured through `GIT_CONFIG_COUNT` (`http.receivepack`, `core.hooksPath`). The first time, the `pre-receive` hook records the ref updates and copies the quarantined objects, then declines. The twin reads them (`cat-file --batch-all-objects`, leaving out what the repository has), works out `force` with `merge-base --is-ancestor`, and appends one event per ref with `AppendAll`, all or nothing. The second run's hook accepts, or prints `error: <reason>` and declines, so the client sees git's own `! [remote rejected]`. No goroutines, FIFOs or second writer: git answers in its own protocol and the projection stays the bare repository's one owner. A push that receive-pack refuses before its hook is answered from the first run.
- **Events.** `commits_pushed` gained a verbatim form (`sha`, `objects`), and `ref_created` and `ref_updated` an `objects` field: the pushed objects' exact bytes, base64. The domain checks them on a clone of the store (`gitmodel.Store.Clone`, `PutObjects`: hashes, forms, parents first) with the usual ref rules (fast-forward unless forced, the default branch kept); the projection stores them as `git_objects` and `git_commits`. So an executable, a symlink, binary content, a verbatim message and an author date in another zone survive a push, a clone and both APIs.
- **Who may push** (believed, not captured): anonymous 401 with `WWW-Authenticate`, no write 403 `Permission to o/r.git denied to login.`, archived 403, an installation token needs `contents: write`; on the advertisement and the POST.
- **Git version.** Pushes need git 2.31 (`GIT_CONFIG_COUNT`): checked once per process, and the startup log (`gitserve.Found`) says when git is older. Clones are unaffected.
- **Git tests fail rather than skip** under `mise run check` and `verify`: the ten skip sites now call `gittest.Require`, which fails when `TWIN_GH_REQUIRED` is set.
- **Tests.** `TestPushAgreesWithAPIs` (a new branch with an executable, symlink and binary file, a fast-forward, a non-fast-forward refused and then forced, an annotated tag; REST, GraphQL and a mirror clone agree), `TestPushRefusals` (a viewer without write; deleting the default branch refused with nothing moved), `TestGitHubsAnswers`' three push rows, and `TestNewEnough`.
- **Docs.** `docs/git.md` (pushes, the table's rows), `docs/domain-git.md` (pushes), AGENTS.md's git section, `docs/tools-and-shipping.md`, `docs/milestones-scope.md`; `tasks/backlog/git-push-groundwork.md` is deleted, both halves done.
- **Verify and fidelity.** `mise run verify` passes. `mise run fidelity` passes, unchanged: no recording pushes yet (`git-push`, card 051 part 2), so GitHub's refusal wording, a protected branch's refusal and `pushed_at` after a push stay believed.
