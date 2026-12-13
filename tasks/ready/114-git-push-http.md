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

- [ ] A test pushes with the git binary, then reads the commit back through REST, GraphQL and a clone, and all three agree.
- [ ] `mise run verify` passes.
