# Proposed 113: The rest of milestone 3's GraphQL: blame, submodules, signatures

Depends on: 108, 109

Needs test org: yes, for `git-graphql` (card 051 part 2). Until it is recorded, these fields are built from the schema and the REST answers, and marked believed.

Shared files: `internal/github/graphql/resolver_blame.go` and `resolver_submodule.go`, the GraphQL `fields.txt`, `internal/fidelity/declarations_113_git_graphql.go`.

## Goal

Every GraphQL field in milestone 3's scope resolves: `Blame` and `BlameRange`, `Submodule` and its connection, the four signature types, `GitActor`'s connection, `TreeEntry`'s `submodule`, `lineCount`, `size`, `extension`, `language` and `isGenerated`, and `ReferencedEvent`'s field in this milestone.

## Context

- Blame is git's: for each line range, the commit that last changed it. Use git's own `blame` as the oracle in a test, as the diff code uses git.
- `.gitmodules` drives `Submodule` (name, path, `gitUrl`, `branch`, `subprojectCommitOid`).
- Signatures: an unsigned commit's `signature` is null. A web-flow-signed commit (card 111) has `GpgSignature` with `isValid` true and `signer` GitHub. That part is believed until `git-graphql` records it.
- `language` and `isGenerated` come from linguist, which the twin doesn't run. They answer "not implemented" for extensions the twin doesn't know, never a guess.

## Done when

- [ ] `docs/scope/graphql.txt`'s milestone 3 fields are all implemented or declared "not implemented" with an owner.
- [ ] `mise run verify` passes.
