# 111: Contents: files, directories, the readme and archives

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

## Outcome

- **Domain** (`prdomain/events_contents.go`): `file_committed` (create, or update with the file's blob SHA: 409 on a stale one, 422 on none), `file_deleted` (believed: every delete captured was refused) and `branch_committed` (`createCommitOnBranch`: additions and deletions on the tip `expected_head_oid` names, authored by the caller and committed by GitHub). Each is one commit through the push model and bumps the open pull requests whose head is the branch (a write captured in `pr-bumps`; the other two believed). A directory, a protected branch and an empty repository's other branch are not implemented.
- **REST** (`service_contents.go`): the seven operations, both versions. A file with its base64 content and links, a directory as entries or (object media type) an object, the raw media type as the bytes, the root at `contents/` and `contents` (captured 281, 282), an empty repository's 404 (`new-repos` 007), the readme, and archives as a 302 to codeload with GitHub's caching headers. The html media type is not implemented.
- **GraphQL** (`mutation_commit_on_branch.go`): `createCommitOnBranch`, by a branch's ref ID or a repository and branch name. Not recorded, so its refusals but FORBIDDEN are not implemented.
- **Projection**: a fork's pull request lists its commits with the fork's repository in their node IDs (captured `forks` 016, 032).
- **Replay**: `git-rest` 264 to 296 and 591 to 623 replay with no unexplained divergence, apart from 605, 608, 609 and 613 (a directory's Last-Modified is the repository's `updated_at`, which GitHub moved before step 344; still under milestone 3's umbrella). `fidelity diff all` has 0 unexplained. Declared (`declarations_111_contents.go`): the signed token in a codeload redirect and a private `download_url`; a contents write dated a second before GitHub answered (`push-lag` 035, `merge-gate` 048), with its `pushed_at` order; a noreply address whose ID no answer gave. Web-flow's signature stays under card 109's causes.
- **Agreement**: a `file contents` entity (against `Repository.object(expression: "branch:path")`), contents bump cases, and `TestContentsWritesReadBackAcrossAPIs` sends PUT, DELETE and `createCommitOnBranch`. The readme and archives have no GraphQL counterpart (`TestContentsReads`).
- **Story builder** (`story/contents.go`): `CommitFile`, `DeleteFile` and `CommitChanges` (`createCommitOnBranch`).
