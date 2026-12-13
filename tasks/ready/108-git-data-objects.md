# 108: Blobs, trees, commits and tags over the Git Data API

Depends on: 106, 107

Needs test org: no for REST: `git-rest`'s blobs, trees, commits and tags sections (060 to 161 and 209 to 238, and the b-version's). GraphQL's `GitObject` reads need card 051's `git-graphql` recording; until then they are believed.

Shared files: `internal/eventlog/prdomain` (`events_gitobject.go`), `internal/github/rest/service_git_object.go`, `internal/github/graphql/resolver_gitobject.go`, `operations.txt`, both `fields.txt`, `internal/fidelity/declarations_108_git_objects.go`.

## Goal

The Git Data API's object operations answer as GitHub's do. A client can make blobs, trees, commits and annotated tags, read them back, and point a ref at them (card 107). The SHAs are the ones git would compute.

## Context

- `git-rest` records, among other things:
  - Blobs: `utf-8`, `base64`, the default encoding and empty content. An unknown encoding is refused. The read is base64 with `\n` every 60 characters, plus `size` and `node_id` (`B_…`).
  - Trees: `base_tree`, every mode, nesting through paths with `/`, and deletion through `sha: null`. Refusals for a bad mode, a missing SHA and a missing base tree. The read with and without `recursive`, `truncated`, and a commit SHA in place of a tree's.
  - Commits: the default identity (the caller, at now), custom dates, a root commit and a merge. Refusals for a missing tree or parent. The read's `verification` (`unsigned`), `tree`, `parents`, `html_url` and `node_id` (`C_…`).
  - Tags: annotated tags on a commit and on another object, the tagger, refusals, the read with `verification`, and the refs that name a tag.
- Each write is a command handler that records what the client asked for, as [card 106](../done/106-git-objects-model.md)'s doc decides. An object no ref reaches is still readable by SHA, as on GitHub.

## In scope

- Events for blob, tree, commit and tag creation, with their refusals in GitHub's order, by viewer.
- REST: `git/create-blob`, `git/get-blob`, `git/create-tree`, `git/get-tree`, `git/create-commit`, `git/get-commit`, `git/create-tag` and `git/get-tag`, in both versions, including `media-types`' raw blob if it records one.
- GraphQL: `Repository.object(oid:, expression:)` and the `GitObject` fields of `Blob`, `Tree`, `TreeEntry`, `Tag` and `Commit` that the scope lists and these objects can answer. `GitActor`. The signature types, which resolve to null for an unsigned object.
- The `diffs` and `diff-lines` scenarios make their commits through these operations, so check what now replays there and narrow `causeNoGitData` ("the Git Data API is not implemented").

## Out of scope

- Signed commits' verification beyond `unsigned` and GitHub's own web-flow signature, which card 111 meets in the contents API.

## Done when

- [ ] The objects steps of `git-rest` replay with their divergences fixed or declared, and `causeM3` is narrowed.
- [ ] `diffs` and `diff-lines` replay their Git Data API steps.
- [ ] `mise run verify` passes.
