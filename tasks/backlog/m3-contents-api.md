# Proposed 111: Contents: files, directories, the readme and archives

Depends on: 106, 107

Needs test org: no for REST: `git-rest`'s contents section (264 to 296, 591 to 623), plus `pr-bumps`, `review-decision`, `merge-gate`, `push-lag`, `new-repos` and `forks`, which write through the contents API and read it. The happy-path `delete-file` is missing (card 051 part 2), so its answer is believed from the failure answers. GraphQL's `createCommitOnBranch` needs `git-graphql`.

Shared files: `internal/eventlog/prdomain` (`events_contents.go`), `internal/github/rest/service_contents.go`, `internal/github/graphql/mutation_commit_on_branch.go`, `operations.txt`, both `fields.txt`, `internal/fidelity/declarations_111_contents.go`.

## Goal

`repos/get-content`, `repos/create-or-update-file-contents`, `repos/delete-file`, `repos/get-readme`, `repos/get-readme-in-directory`, `repos/download-tarball-archive` and `repos/download-zipball-archive` answer as GitHub's do. GraphQL's `createCommitOnBranch` makes the same commit as a contents write.

## Context

- **Most-used write.** `repos/create-or-update-file-contents` is the write the most scenarios send: `not implemented` from it costs 1,048 values across eleven scenarios today. Many of those scenarios' later reads diverge because the file isn't there.
- **Commit identity.** A contents write makes one commit on the branch (the default branch unless one is given). Its author and committer are the caller unless given. GitHub signs it as `web-flow`, so `verification.verified` is true and the commit has a `gpgsig` header the twin can't make. Its SHA therefore can't be GitHub's. Declare that once, with its root cause, and make sure the normaliser treats the SHA as an ID where it is one.
- **Refusals.** A stale or missing `sha` on an update is a 409 or 422, as recorded. So is a write to a protected branch.
- **Reads.** A file read gives `content` as base64 with newlines, `encoding`, `size`, `sha`, `_links`, and `download_url` (raw.githubusercontent.com). A directory read is the list of its entries. Symlinks and submodules have their own bodies. The raw and html media types return the file itself. A `ref` can be a branch, tag or SHA.
- **Archives** are recorded as GitHub's 302 to codeload only ([milestone scope](../../docs/milestones-scope.md#milestone-3-the-git-database)).

## In scope

- An event `file_committed` (path, content as bytes, message, branch, `sha` for an update, author, committer) and `file_deleted`, which make one commit through `gitmodel`.
- The seven REST operations, both versions, with their media types.
- GraphQL `createCommitOnBranch` (file additions and deletions, `expectedHeadOid`).
- The story builder: `w.Repo(...).CommitFile(...)`, if the stories want it.
- The replay: every scenario's contents write steps and the reads that follow them.

## Done when

- [ ] Every contents API step in the replay is matched, or declared with a root cause such as web-flow's signature.
- [ ] `mise run verify` passes.
