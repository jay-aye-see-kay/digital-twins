# Git domain

> The git domain's model: a repository's data is git's objects (blobs, trees with modes, commits with exact bytes, annotated tags), reached two ways (a story's commit specs, and objects a client sends), hashed as git hashes them; what is built so far, and what milestone 3's later cards add.

Milestone 3 serves a repository's git data through the REST git database, commits, branches, refs and contents operations, and pushes ([milestone scopes](milestones-scope.md)). All of them read and write the same thing git stores, so the model is git's objects, not a listing of text files. This file grows with the milestone. What exists today is `internal/gitmodel`'s side (card [106](../tasks/done/106-git-objects-model.md)).

## Objects

`gitmodel` encodes and parses git's four kinds of object byte for byte, and an object's ID is git's: the SHA-1 of `<kind> <size>\0<body>` (`HashObject`, `NewObject`). `raw_test.go` checks each against `git hash-object`.

| Kind | Body | Type |
| --- | --- | --- |
| blob | any bytes | `Object` |
| tree | entries `<mode> <name>\0<20-byte SHA>`, sorted as git sorts them (a directory as if its name ended in `/`) | `EncodeTree`, `ParseTree`, `TreeEntry` |
| commit | `tree`, `parent`s, `author`, `committer`, extra headers in order (`encoding`, `gpgsig`, `mergetag`, continued lines indented one space), a blank line and the message byte for byte | `CommitObject` |
| tag | `object`, `type`, `tag`, optional `tagger`, extra headers, the message | `TagObject` |

A tree entry's mode is one of git's five: `100644` (file), `100755` (executable), `120000` (symlink, whose blob is the target), `160000` (submodule, whose SHA is a commit in another repository, with no object here) and `40000` (tree; `040000` parses, as some tools write it). Encoding refuses what git's `fsck` would: an unknown mode, a name that is empty, `.`, `..` or has a `/` or NUL, a name twice, or a SHA that isn't 40 lowercase hex digits. A signature line must round-trip exactly (`ParseSignature`), so a zone such as `-0000`, which Go's time can't keep apart from `+0000`, is refused, not silently changed.

## Two ways in, one store

```mermaid
flowchart LR
    spec["CommitSpec<br/>(a story's push, a merge)"] -->|"PlanPush, PlanMerge"| commit[Commit]
    client["objects a client sends<br/>(Git Data API, a push)"] -->|PutObject| loose[loose objects]
    loose -->|CommitFromObject| commit
    commit -->|Add| store[(Store)]
    loose --> store
    store -->|"Object(sha)"| read[any object by SHA]
```

- **Specs.** A story writes commits as changes to files (`Change{Path, Content, Delete, Mode}`; in `commits_pushed` a file's `mode`, and in the builder `Executable`, `Symlink` and `Submodule`), and the store builds the objects: blobs, nested trees with each path's mode, and the commit with its author and committer lines. A path's mode is kept from the parent unless a change gives one; a new path is a regular file. The base world's commits are all regular files, so their bytes, and so their SHAs, are what they were before modes existed.
- **Objects.** A blob, tree or tag a client makes is stored as sent (`PutObject`, which checks its ID is its hash). A commit object becomes a `Commit` through `CommitFromObject`, which needs its tree's objects and its parents already in the store. It keeps the exact bytes, so its SHA is the client's, and reads its files and modes from its tree, so history, diffs and merges treat it as any other commit. A tree may hold an empty subtree, which a listing of files can't show; the commit yields the trees it was made from, so the clone has them.
- **One store.** `Store.Object` finds any object by SHA: a loose one, a commit, or a tree or blob of one of its commits. `Commit.Objects` yields a commit's objects children first, which is what `gitrepo` writes as loose objects.

`Commit` keeps its parsed view (tree, parents, author, committer, message without trailing newlines) and its files (`Files`, path to content, and `Modes` for the paths that aren't regular files). A submodule's content in `Files` is the SHA it pins.

## Diffs of modes

A diff compares each path's content and mode (`FileDiff.OldMode`, `NewMode`), as `git diff` does, observed with git 2.x and checked by `TestModeDiffsMatchGit` against `git diff` and `git format-patch` on random histories of executables, symlinks and submodules:

- **A mode change** (`100644` to `100755`) is `old mode`/`new mode` with no `index` line if the content is the same, else an `index` line without a mode; the stat shows `| 0` and the summary ` mode change 100644 => 100755 <path>`.
- **A type change** (a file to a symlink or a submodule, or back) is one changed file with its contents' counts, which the patch writes as git does: the old file deleted and the new one added at the same path, and one `mode change` summary line.
- **Contents**: a symlink diffs as its target, which has no newline; a submodule as `Subproject commit <sha>` and a newline, its `index` line the commits' abbreviations.
- **Renames**: only regular files (`100644` or `100755`) are renamed by similarity, and an exact rename needs the same object and the same type, so a file and a symlink with the same bytes aren't one. A rename that changes the mode prints `old mode`/`new mode` before `similarity index`, and a summary ` mode change A => B` after the rename's, with no path.

GitHub's answer for these hasn't been observed: REST's file `status` for a mode or type change (the spec lists `changed`; the twin says `modified`), and the `patch` field of one.

## Merges and modes

A merge (a pull request's merge, squash or rebase, and its test merge) takes each path's content from git's three-way merge (`MergeTrees`), and its mode from the side that changed it against the merge base, else the base's. Both sides changing a mode differently is a conflict in git; the twin doesn't model it yet.

## Not built yet

- **Events and tables.** No event makes an object directly yet, so the projection still stores commits as files (`git_commits`, `git_parents`, `git_files` with each path's `mode`, `git_blobs`), and refuses to store a commit made from an object rather than store a different one. Card 108's Git Data API events add a `git_objects` table (repository, SHA, kind, body) for objects that aren't a spec's, and the bytes travel base64 in events, as a pushed file's binary content does now (`content_base64`).
- **Tags and refs.** Annotated tags and `refs/tags/*` come with card 107's refs.
