# 106: Git objects as git stores them

Depends on: none

Needs test org: no. The shape comes from `git-rest` (blobs, trees, commits and tags, both versions), git's object format, and the git binary as the oracle.

Shared files: `internal/gitmodel` (every file), `internal/eventlog/prdomain` (the push and merge events, the per-repository store), `internal/projection/prproj` (`schema.go`'s git tables, `git.go`, `read_git.go`), `internal/gitrepo`, `internal/story`, the base world's seeds, `docs/pull-request-events.md#git`, `docs/git.md`. Every later milestone 3 card builds on this one, so it runs alone.

## Goal

A repository's git data is git's objects: blobs of any bytes, trees whose entries have modes (`100644`, `100755`, `120000`, `160000`, `040000`), commits with exact message bytes and extra headers (`gpgsig`, `encoding`, `mergetag`), and annotated tags. Story commits stay specs, as fixture authors want to write them, and turn into the same objects. Every later card reads and writes these objects instead of `path → text` trees. A new `docs/domain-git.md` describes the model.

## Context

- Today `gitmodel.Commit` has `Files map[string]string`. `buildTree` writes every entry as `100644`, `finish` normalises the message's trailing newlines, and event content is a JSON string, so invalid UTF-8 becomes U+FFFD. [Git push groundwork](../backlog/git-push-groundwork.md) lists what that loses and proposes the shape this card builds. Its "taking a push" half is card 114's.
- `git-rest` shows what the API makes: a base64 blob `AAECYmluYXJ5/w==` (step 062), trees with modes, nesting, deletion through `sha: null` and `base_tree` (092 to 111), commits with given dates and identities, a root commit and a merge (130 to 148), and annotated tags (209 to 222). Every SHA in those answers is git's hash of the bytes, so the twin can match them exactly, and `fid diff git-rest` shows where it doesn't.
- The diff, merge and rename code (`diff.go`, `merge3.go`, `rename.go`, `text.go`) works on file contents. Binary content and modes are already part of GitHub's diff rules ([diffs](../../docs/diffs.md)), and the oracle tests (`gitoracle_test.go`) compare with git.

## In scope

- **Decide the shape and write it down** in `docs/domain-git.md`, linked from AGENTS.md and [pull-request-events](../../docs/pull-request-events.md#git). The recommended shape, which this card may change with its reasons:
  - **Objects.** `gitmodel` keeps an object store per repository: SHA to kind and body. Parsing and hashing are git's (`blob`, `tree` with sorted mode/name/SHA entries, `commit` and `tag` with headers in order and the message byte for byte). A tree entry is (name, mode, SHA). `Commit` keeps a parsed view (tree, parents, author, committer, extra headers, message) next to its exact bytes, and a file listing is computed from its tree, not stored with it.
  - **Two ways in, one store.** A `CommitSpec` (a story's or a merge's) is built into objects as now, with modes (a story can make an executable or a symlink). Objects a client sends (card 108's API writes, card 114's pushes) are stored as given, and their SHA is the hash of their bytes, so it is exact by construction.
  - **Events stay causes.** An API write records what the client asked for (a blob's bytes, a tree's entries and `base_tree`, a commit's fields), and the domain computes the objects, as a push computes its commits today. Bytes travel base64 in events, or the msgpack path is shown to be byte-safe. Card 108 adds those events; this card adds what they need.
  - **Projection.** A `git_objects` table (repository, SHA, kind, body) replaces `git_files` and `git_blobs`. `git_commits` and `git_parents` stay as indexes over it for history walks, and the `pull_git` system reads trees through the store.
- **Diffs, merges and renames on the new trees**: binary blobs, mode changes (`old mode`/`new mode` in a patch), symlinks, and submodule entries in a diff, against git as the oracle where the existing tests compare.
- **`gitrepo` writes the store's objects** as loose objects, as it writes commits' objects now. A clone still agrees with both APIs (`TestCloneAgreesWithAPIs`).
- Every pull request scenario replays with no new divergence, and the seeds' SHAs don't change (the story commits' bytes are the same).

## Out of scope

- Any REST operation or GraphQL field (cards 107 onward). Pushes (card 114).

## Done when

- [x] `docs/domain-git.md` describes objects, the two ways in, the events' byte encoding and the tables.
- [x] `gitmodel` hashes and parses all four kinds as git does, checked against the git binary (modes, binary content, extra headers, exact messages, annotated tags).
- [x] The base world's SHAs are unchanged, and no scenario gains a divergence.
- [x] `mise run verify` passes.

## Outcome

Built on 2026-12-14 before the card was promoted, in three commits: `gitmodel`'s objects, modes and commits from raw bytes (part 1); modes through `commits_pushed`, the builder and `git_files` (part 2); diffs of modes, symlinks and submodules against git (part 3). `mise run verify` passes, and `mise run fidelity`'s report was identical before and after (milestone 3: 10,772 of 26,302 values matched, as 106 adds no operation).

One choice differs from the recommended shape, with its reason in [domain-git](../../docs/domain-git.md): the projection keeps `git_files` and `git_blobs` (now with a mode), because no event makes an object yet. Card 108's events add the `git_objects` table for objects that aren't a spec's, which makes 108's card slightly out of date: it should add the table, not replace `git_files`. Not modelled: conflicting mode changes in a three-way merge (git's conflict), and REST's file `status` for a mode change (`changed` in the spec, `modified` in the twin; unobserved, for the next capture).
