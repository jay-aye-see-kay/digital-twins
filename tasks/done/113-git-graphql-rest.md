# 113: The rest of milestone 3's GraphQL: blame, submodules, signatures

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

- [x] `docs/scope/graphql.txt`'s milestone 3 fields are all implemented or declared "not implemented" with an owner.
- [x] `mise run verify` passes.

## Outcome

Done 2026-12-14. 36 more fields resolve, in `resolver_git_extras.go` rather than the two files the card named (they share the commit and git database reads):

- **Blame**: `gitmodel.Blame` is git blame without `-M` or `-C`: lines passed to parents by git's default diff, whole files to a parent with the same blob, merges offered to each parent in turn, renames followed, commits taken newest committer date first. `TestBlameMatchesGit` compares it with `git blame --porcelain` on 40 random histories (merges, renames, dates out of order), and fails if rename following, the whole-file pass, the queue's order or the diff's indent heuristic is broken (206, 7 and 1 failures).
- **Submodules**: `gitmodel.ParseGitmodules`, checked against `git config --list`, drives `Repository.submodules` and `Commit.submodules`.
- **The rest**: `Commit.file`, `repository`, the commit and tree URLs, `authoredByCommitter`, `committedViaWeb`, `onBehalfOf`; `TreeEntry.size`, `lineCount`, `extension`, `submodule` (null for an entry that isn't one); `ComparisonCommitConnection.authorCount`; `GitActor.avatarUrl` for an account's email.

All are believed: no capture reads them. What stays "not implemented" is listed with its owner in [domain-git.md](../../docs/domain-git.md#graphqls-blame-files-submodules-and-the-rest): the four signature types (nothing the twin makes is signed; pushed signed commits come with the git push groundwork), `BlameRange.age`, `isGenerated`, a submodule entry's `submodule`, an unknown email's avatar, the HTML message fields, a commit's subscription, archive URLs, the commit URLs of blobs, trees and tags, and `Comparison.id`. Most of these wait for `git-graphql` to be recorded (card 051 part 2).

Signatures: the card expected web-flow commits to be `GpgSignature`s. In the twin they are unsigned, since it can't sign with GitHub's key, and REST's `verification` says the same. That stays a believed gap until the test org records one.

`Repository.submodules` is GraphQL-only, so it is declared in the agreement suite's `gqlUnmatched`. Fidelity after this card: milestone 3's GraphQL is 143 of 192 fields (108 before); values are unchanged at 23,847 of 25,355 matched, with 0 unexplained, since no recording reads the new fields.
