# Git domain

> The git domain's model: a repository's data is git's objects (blobs, trees with modes, commits with exact bytes, annotated tags), reached two ways (a story's commit specs, and objects a client sends), hashed as git hashes them; what is built so far, and what milestone 3's later cards add.

Milestone 3 serves a repository's git data through the REST git database, commits, branches, refs and contents operations, and pushes ([milestone scopes](milestones-scope.md)). All of them read and write the same thing git stores, so the model is git's objects, not a listing of text files. This file grows with the milestone. What exists today is `internal/gitmodel`'s side, refs, the Git Data API's objects and pushes.

## Objects

`internal/gitmodel` is one repository's git, pure and unaware of GitHub. A check and a change load it from the repository's rows, plan with it and write what the plan made, so a push, a merge base and a merge are one implementation. It encodes and parses git's four kinds of object byte for byte, and an object's ID is git's: the SHA-1 of `<kind> <size>\0<body>` (`HashObject`, `NewObject`). `raw_test.go` checks each against `git hash-object`.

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

## Commits the twin makes

- **Whose it is.** A commit with no author is the pushing user's, with the address `<id>+<login>@users.noreply.github.com`, at the write's time, and one with no committer its author's. A story gives both, and dates, to model old commits or an address that maps to no account.
- **The first commit** of an auto-initialised repository is a README with its name and description, by whoever made it, [when GitHub has set it up](consistency.md#repository-set-up). A fork has its source's branches at the source's commits, or only the default one (captured: a fork shares its source's objects).
- **A pull request from a fork** has the fork branch's commits fetched into the base's store, as GitHub's `refs/pull/N/head`, when it opens, reopens and on each push to that branch. So its commits, merge base and merge are worked out in the base.
- **A merge commit** has the base and the head as parents, is by the merger and committed by `GitHub <noreply@github.com>`, and is titled `Merge pull request #n from owner/branch` (believed) with the pull request's title as its body.
- **A squash** is one commit on the base, by the pull request's author and committed by GitHub: the only commit's title with ` (#n)` and its body, or for several the pull request's title with ` (#n)` and each commit as a `* ` item (believed). Then a `Co-authored-by` trailer for each other author, after a `---------` line if there is a body (believed).
- **A rebase** makes each commit again on the base, with its author and message, committed by the merger.
- **A title or message given** with the merge takes the place of either. GitHub signs its commits, which the twin can't, so their SHAs are the twin's own.
- **A merge counts as a push**, and has the open pull requests on that branch test their merges again.

## Diffs of modes

A diff compares each path's content and mode (`FileDiff.OldMode`, `NewMode`), as `git diff` does, observed with git 2.x and checked by `TestModeDiffsMatchGit` against `git diff` and `git format-patch` on random histories of executables, symlinks and submodules:

- **A mode change** (`100644` to `100755`) is `old mode`/`new mode` with no `index` line if the content is the same, else an `index` line without a mode; the stat shows `| 0` and the summary ` mode change 100644 => 100755 <path>`.
- **A type change** (a file to a symlink or a submodule, or back) is one changed file with its contents' counts, which the patch writes as git does: the old file deleted and the new one added at the same path, and one `mode change` summary line.
- **Contents**: a symlink diffs as its target, which has no newline; a submodule as `Subproject commit <sha>` and a newline, its `index` line the commits' abbreviations.
- **Renames**: only regular files (`100644` or `100755`) are renamed by similarity, and an exact rename needs the same object and the same type, so a file and a symlink with the same bytes aren't one. A rename that changes the mode prints `old mode`/`new mode` before `similarity index`, and a summary ` mode change A => B` after the rename's, with no path.

GitHub's answer for these hasn't been observed: REST's file `status` for a mode or type change (the spec lists `changed`; the twin says `modified`), and the `patch` field of one.

## Merges and modes

A merge (a pull request's merge, squash or rebase, a revert, and the test merge) is git's three-way merge of each path, its mode and content together (`gitmodel`'s `mergeSides`). The executable bit comes from the side that changed it against the merge base. The bit changed on one side against a deletion on the other conflicts, as do two files added alike but for the bit, and two sides that differ where either is a symbolic link or a submodule (except two links where the base had a file: one with that file's content takes the other). A file left where the merged tree has a directory conflicts. A file one side renamed is merged under its new name ([renames](git.md#decisions), believed of GitHub). Lines are merged with git's histogram diff, as ort does by default, not the Myers diff patches show ([git](git.md#decisions); believed of GitHub). Checked against `git merge-tree` on random histories, with what is declared ([git](git.md#decisions)).

A submodule merges as the commit it pins, with nothing of its own history: git takes the one of two commits that contains the other only where it has the submodule's repository beside it, as a checkout does and a bare repository doesn't. So:

- moved, added, removed or replaced by one side alone, or by both alike, merges; a submodule one side renamed and the other moved is moved under its new name;
- moved or added by both to different commits conflicts, even where one commit contains the other;
- moved by one side conflicts where the other removed it, or made it a file or a directory. So does a file or a directory that one side changed and the other made a submodule.

The evidence is git's own answers without the submodule's objects (`TestSubmoduleMerges` has each case, `TestSubmoduleMergesMatchGit` every combination). That GitHub's merges do the same is **believed** ([what to capture](../tasks/backlog/capture-submodule-merges.md)).

## Refs

A repository holds refs, not only branches: `refs/heads/*`, `refs/tags/*` and any other `refs/...` a client makes (`refs/notes/n`, `refs/custom/c`). A branch is a `git_branches` row, as a push makes it, so everything that follows a push follows a ref write; any other ref is a `git_refs` row. `refs/pull/<n>/head` and `refs/pull/<n>/merge` are the pull request's, derived rather than stored: the head (frozen once closed) and, while it is open and its test merge readable, the test merge (believed). The refs APIs and a clone list them; writes to `refs/pull/` are not implemented, and the write side doesn't hold test merges, so a write naming one answers 422 "Object does not exist" (believed GitHub accepts it; [capture](../tasks/backlog/capture-pull-extras.md)).

| Write | Cause | Refused (in GitHub's order) |
| --- | --- | --- |
| `ref_created` | a ref made at an object | a ref that exists; a name git refuses; a ref beside one it can't sit beside (`refs/heads/a` and `refs/heads/a/b`); an object the repository hasn't got; a branch at a blob or a tree ("Reference update failed") |
| `ref_updated` (`force`) | a ref moved | a ref that doesn't exist; without `force`, a commit that doesn't have the old one in its history ("Update is not a fast forward"); a branch at an object that isn't a commit |
| `ref_deleted` | a ref deleted; what it pointed at stays | a ref that doesn't exist; the default branch, an open pull request's head or any pull request's base (not modelled) |

Deleting a branch that only closed or merged pull requests name is `head_ref_deleted` for the last of them (`prdb.Reader.RefDeletion`), so the timeline and `head.repo` follow as when GitHub's button deletes it. When that one is merged, the open pull requests based on the branch are retargeted onto its base ([retargets](domain-pull-requests.md#retargets)). Making or moving a branch is a push to it without new commits: the open pull requests from it move, a fork's heads are fetched, and the repository's `pushed_at` moves (believed; `git-rest` read none of these after a ref write). Deleting one doesn't move `pushed_at` (believed). A tag's ref may name an annotated tag object.

A branch with a protection rule moves and goes only as [the rule allows](domain-branch-protection.md#what-a-rule-does-to-a-branch).

Served over:

- **REST** (`service_git_ref.go`): `git/get-ref`, `git/list-matching-refs` (and `GET /git/refs`, its alias, and an empty prefix, both every ref), `git/create-ref`, `git/update-ref`, `git/delete-ref`, with GitHub's bodies, 404s and 422s (captured, `git-rest` 042 to 060 and 162 to 249). A read sends `X-Poll-Interval: 300` and `Last-Modified` the repository's `updated_at` (captured); a list is one page whatever `per_page` says (captured). `matching-refs/refs/heads/main` is `[]`, and `ref/heads` a 404 (captured).
- **GraphQL** (`resolver_ref.go`, `mutation_ref.go`): `Ref` (`id`, `name`, `prefix`, `target`, `repository`), `Repository.ref(qualifiedName:)` (a full name, or a short one tried under `refs/heads/` then `refs/tags/`; null if none) and `refs(refPrefix:)` (alphabetical; `query`, `direction` and ordering by tag commit date are not implemented), and `createRef`, `updateRef`, `updateRefs` (all or none) and `deleteRef`. Believed from the schema and the REST answers until card 051's `git-graphql` recording.
- **Clones**: `gitrepo` writes every ref, so a clone advertises tags and other refs (`TestCloneAdvertisesEveryRef`).

A ref's node ID is `REF_` and the msgpack of the repository's ID and the full name (`ids.NodeRef`). The agreement suite compares refs over both APIs (`ref_entities.go`, `writes_ref_test.go`).

## Git Data objects

A client makes objects through the Git Data API. Each write is a command handler: one write records what the client asked for, and the state builds the objects from it, so the write never carries a SHA the twin would have to trust.

| Write | Cause | Refused (in GitHub's order) |
| --- | --- | --- |
| `blob_created` | a file's bytes stored (`content`, base64 in the write) | no content, content that isn't a string |
| `tree_created` | a tree made from entries applied in order over an optional `base_tree` (a tree or a commit's tree); an entry gives a SHA, `content` (a new blob) or `sha: null` (delete the path); paths with `/` nest | no entries; an entry's shape (a blank or malformed path, an unknown mode, both a SHA and content); a SHA that isn't a blob or tree; a missing base tree |
| `commit_created` | a commit object: tree, parents, message byte for byte, author and committer (the caller's login and noreply address, at now in the account's zone, when none is given) | a missing tree; a parent that isn't a commit |
| `tag_created` | an annotated tag object on any object, with its tagger | an object the repository hasn't got |

The objects go in `git_objects` (repository, SHA, kind, body, in the order they came), with every commit made from an object and the trees and blobs it names, and `git_object_events` keeps the object each event answered with. `loadStore` reads them back into one `gitmodel.Store`, so an object no ref reaches is still readable by SHA, as on GitHub, and a ref can point at any of them. A commit made from an object is a `git_commits` row too, so history, diffs and merges see it.

Served over:

- **REST** (`service_git_object.go`, `git_body_rule.go`): `git/create-blob`, `get-blob` (and its raw media type), `create-tree`, `get-tree` (`recursive`; a commit's SHA, a branch or `heads/main`, which answer with the commit's SHA as the tree's), `create-commit`, `get-commit` (`verification` `unsigned`), `create-tag` and `get-tag`, in both API versions (captured, `git-rest` 060 to 238 and the second pass). A blob's or tree's read by SHA is cached for a day (`max-age=86400`), by a branch for 60 s, as is a commit's or tag's. A write's 404 names the `repo` scope for a repository that doesn't exist and none for one hidden from the caller (captured for a blob).
- **GraphQL** (`resolver_gitobject.go`): `Repository.object(oid:, expression:)` (a SHA, a name, `HEAD`, or `rev:path`; null if missing; `^`, `~` and `@` are not implemented), `Blob` (`text` null for binary, a NUL in the first 8000 bytes; over 512 KiB not implemented), `Tree` and `TreeEntry` (`object` null for a submodule), `Tag`, and `Commit.tree`; `Commit.signature` is null for an unsigned commit and not implemented for a signed one. Believed until card 051's `git-graphql` recording.

Node IDs are `B_`, `TR_`, `TA_` and `C_` with the repository's ID and the SHA (`ids.NodeGitObject`); a commit made before 2022 has the legacy form, as GitHub's does (`ids.LegacyCommitsBefore`). The agreement suite compares blobs, trees, commits and tags over both APIs (`gitobject_entities.go`, `writes_gitobject_test.go`).

## Who may read it

Whoever can read a repository reads its git data. An App's installation token, and a workflow job's, also needs `contents: read`, unless the repository is public. REST, GraphQL and git give one answer to that (`TestContentsAccess`):

| A token without `contents: read` | REST | GraphQL | git |
| --- | --- | --- | --- |
| Private | 403 "Resource not accessible by integration", found or not | null, and `FORBIDDEN` in the same words, found or not | "Repository not found." |
| Public | As anyone | As anyone | As anyone |

- **Public**: GitHub's page of each REST read here says that it "can be used without authentication or the aforementioned permissions if only public resources are requested" (documented, read 2026-12-27). Its page of `repos/get` says the same, and there a token read a public repository that it wasn't given (captured: `org-apps` 010 and 048). [Most other reads](server.md#apps) are the same.
- **GraphQL** asks for it by field (`Repository.object`, `ref`, `refs` and `submodules`, `Ref.target` and `compare`, what is reached from a commit, and its counts of changes) and by type, whichever field gets there: a `Commit`, `Tree`, `Blob`, `Tag`, `Comparison`, `Blame` or `Submodule` ([`contents.go`](../internal/github/graphql/contents.go)). So a pull request's `mergeCommit`, a review's `commit` and a write's are refused whole, where REST has the SHA alone. That GitHub decides by the object is **believed**: no page gives permissions for a field, and its page on choosing an App's says that a query without them "will return a 401 response", which public reports contradict.
- **What REST shows without `contents`, GraphQL does**: a pull request's own commits (`pulls/list-commits`), the head of a check suite (its `head_commit`), and the name of a default branch and of a pull request's, as a `Ref` that can't be followed.
- **A search of commits** takes no permission (documented), and leaves out private repositories whose contents the token can't read (believed).

`TestFieldsAskWhatRESTAsks` holds every permission GraphQL asks for against the operations table's, for the REST operation that shows the same. [`rest-permissions.txt`](../internal/github/graphql/testdata/rest-permissions.txt) names it for each field and type, with a reason where GraphQL asks less. A new field needs a line there only if none matches.

## History

A repository's commits are read as git reads them: `gitmodel.Store.Log` walks from a commit newest first, by committer date and then topology as `git log` does, and `prdb.Reader.History` filters the walk. A path keeps the commits whose diff against the first parent touches it; an author or committer is a login (any email of that account) or an email, ignoring case; since and until bound the committer date, inclusive. Two commits compare as git's three-dot range: the merge base, the commits from it to head (oldest first) and the commits behind (`prdb.GitObjects.Compare`), with GitHub's `identical`, `ahead`, `behind` and `diverged`.

Served over:

- **REST** (`service_commit.go`): `repos/list-commits` (`sha`, `path`, `author`, `committer`, `since`, `until`; an empty repository is a 409; its own `Link`, with `next` and `last` on every full page, even the last, captured), `repos/get-commit` (by a branch, tag or SHA, with `files` and `stats`; a name that names nothing is a 422 "No commit found for SHA"; the diff, patch and `sha` media types), `repos/compare-commits` (`base...head`; two dots, a single name or a missing end is a 404, captured; the diff and patch media types) and `repos/list-branches-for-head-commit`. Captured in `git-rest` 303 to 323 and 630 to 650, `new-repos`, `forks`, `merge-ok` and `media-types`. Not implemented, as no capture shows them: a page of a commit's or comparison's files (GitHub's past 300), a comparison of more than 250 commits, one across forks (`owner:ref`), one of a revision expression (an end with `~` or `^`, which no ref name or SHA holds; GitHub is believed to resolve it), two commits with no merge base, a merge commit's patch, a since or until that isn't an RFC 3339 time, and a list from a revision that names nothing.
- **GraphQL** (`resolver_commit_history.go`): `Commit.history` (`path`, `author` by `id` or `emails`, `since` and `until`; positional cursors), `Commit.additions`, `deletions` and `changedFilesIfAvailable` (against the first parent), and `Ref.compare(headRef:)` (`Comparison` with `status`, `aheadBy`, `behindBy`, `baseTarget`, `headTarget` and `commits`; null when either end isn't a commit). `Comparison.id` and `authorCount` are not implemented. Believed until card 051's `git-graphql` recording.

The agreement suite compares a repository's history, one commit and comparisons over both APIs (`commit_entities.go`); the branches a commit heads have no GraphQL field (`TestCommitReads`). GitHub links a commit to an account by its email, and the commits it makes itself, from `noreply@github.com`, to its `web-flow` account.

**The `web-flow` account** (`orgdb.WebFlow`) is GitHub's own, in no world's writes: nobody can take its login, and it acts in no write. REST shows it as a commit's `committer` (captured: `new-repos` 019, `merge-ok` 030, `git-rest` 303), with its ID 19864447 and legacy node ID, `list-commits` and commit search find commits by it, and GraphQL's `GitActor.user` is it too (believed, from the schema: "The GitHub user corresponding to the email field"). GraphQL serves its `id`, `databaseId`, `login`, `url`, `resourcePath` and `avatarUrl`, by `user(login:)` and `node(id:)` as well. Every other field of it, and REST's `/users/web-flow`, what is under it and `/user/19864447`, are refused by name: no capture has its profile ([web-flow account](../tasks/backlog/web-flow-account.md)).

## Branches

A branch is a ref under `refs/heads/`, read with what the state knows about it: `protected` is whether a [protection rule](domain-branch-protection.md#the-rule) applies to it, and `renamed_branches` remembers each old name a rename left, so the old name redirects. Two writes change branches beyond the ref writes:

- `branch_renamed{repo, branch, new_name}` moves the ref to the new name at the same tip and records the redirect (a later branch made with the old name takes it back). It needs write, and admin for the default or a protected branch (a writer's rename of either is refused by name). The default branch, the branch's exact-name protection rule and the open pull requests based on it or from it move to the new name; closed ones keep the old ([retargets](domain-pull-requests.md#retargets), believed).
- `branches_merged{repo, base, head, commit_message}` merges a head (a branch or a full SHA) into the base branch with the merge model pull requests use: a merge commit authored by the merger and committed by GitHub, with GitHub's message `Merge <head> into <base>` by default. It is a push to the base, so the pull requests that use the base as their head or base react as to any push. A head the base already holds is nothing to merge, a conflict is refused, and a [protected](domain-branch-protection.md#what-a-rule-does-to-a-branch) base takes it only from someone its rule lets commit there.

- `commit_reverted{repo, commit, onto, branch}` makes git's revert of a commit (against its first parent for a merge commit) on top of the `onto` branch's tip, and a new branch at it: `Revert "<subject>"` and `This reverts commit <sha>.`, authored by the reverter and committed by GitHub. A three-way merge of the commit's parent, the commit and `onto` ([`gitmodel/revert.go`](../internal/gitmodel/revert.go), checked byte for byte against `git revert`); a conflict, a revert that changes nothing, a root commit and a branch already there are refused. GraphQL's `revertPullRequest` writes it, then the pull request ([GraphQL merging](graphql-pull-requests.md#merging)); no REST operation does.

Served over:

- **REST** (`service_branch.go`): `repos/list-branches` (`protected=true` or `false`; `protection` and `protection_url` only for an admin of a public repository, as captured; its `Link` names `/repositories/{id}/branches`), `repos/get-branch` (the full commit, `_links`, `protection`; an old name is a 301 to the new one with GitHub's body, Location and OAuth headers, captured in `git-rest` 657; else 404 "Branch not found"), `repos/rename-branch` (201 with the branch; 403 "Must have push access to rename git branch.") and `repos/merge` (201 with the commit and its Location, 204 for nothing to merge, 404 "Base does not exist" or "Head does not exist", 409 "Merge conflict", 403 "Must have admin rights to Repository."). Captured in `git-rest` 298 to 337 and 625 to 664, `merge-ok` and `new-repos`. `protection` is the rule's [summary](checks.md#required-checks). `repos/merge-upstream` is [syncing a fork](#syncing-a-fork).
- **GraphQL** (`mutation_branch.go`): `mergeBranch`, the same write, answering the merge commit. Not recorded: a missing base or head, nothing to merge, a conflict and `authorEmail` are not implemented.

In `git-rest`'s first pass GitHub read the old name straight after the rename and answered the branch (330); in the second it answered the 301. The twin makes the redirect in the rename's tick (declared as asynchronous in `declarations_110_branches.go`). The agreement suite compares the branch list and a branch against `Repository.refs` and `Repository.ref` (`ref_entities.go`), and reads back renames, merges and syncs through both APIs (`writes_ref_test.go`).

### Syncing a fork

`fork_synced{repo, branch}` brings a fork's branch up to the branch of the same name in the repository it was forked from (`prdomain.PlanSync`). It needs write on the fork and read on the upstream, and is a push to the fork: its webhooks, its check suites and the pull requests from or to the branch follow as for any push. REST's `repos/merge-upstream` writes it; GraphQL has no such mutation. All of it is believed, from the pinned description; nothing is recorded.

| The fork's branch | Answer |
| --- | --- |
| is behind | 200, `merge_type` `fast-forward`, in the words of the description's example, `base_branch` as `owner:branch` |
| conflicts with its upstream's | 409; the words are the description's of that status, not known to be GitHub's |
| isn't in the upstream, or the repository is no fork | 422, likewise |
| is one the caller can't push to | 403, in `repos/merge`'s words |
| is not behind (`none` in the description) | refused by name: the message isn't known |
| has moved too, without a conflict (`merge`) | refused by name: neither the merge commit's message nor the answer is known |
| isn't in the fork, or the caller can't read the upstream | refused by name: no document says |

A rule on the branch holds a sync as any update, except a lock with `allow_fork_syncing` ("Whether users can pull changes from upstream when the branch is locked") and a ruleset's update rule with `update_allows_fetch_and_merge` ("Branch can pull changes from its upstream repository"), which let it through. What the rule refuses is refused by name, as for `repos/merge`. What is left to capture is in [merge upstream](../tasks/backlog/merge-upstream.md).

## Contents

A repository's contents are its files at a ref, read from the commit the ref names. Three writes change them, each one commit through the push model, so the open pull requests whose head is the branch are bumped as by any push:

- `file_committed{repo, branch, path, content_base64, sha, message, author, committer}` writes one file: a create without `sha`, an update with the file's blob SHA (another is a 409 "{path} does not match {sha}", none a 422). The author and committer are the caller unless given; dated now whatever date is sent (captured 269).
- `file_deleted{repo, branch, path, sha, message, author, committer}` removes one. Every delete captured was refused, so its 200 with a null `content` is believed.
- `branch_committed{repo, branch, expected_head_oid, headline, body, additions, deletions}` is GraphQL's `createCommitOnBranch`: the files added and deleted in one commit on the tip `expectedHeadOid` names, authored by the caller and committed by GitHub. It isn't recorded (`git-graphql`, card 051 part 2): a head that moved, a missing branch, a path changed twice and a deletion of a missing file are not implemented rather than guessed.

A branch with a protection rule takes them only from someone the rule lets commit there, and answers the rest in GitHub's words: [what a rule does to a branch](domain-branch-protection.md#what-a-rule-does-to-a-branch).

A write to a directory or an empty repository's other branch is not implemented. GitHub signs the commits it makes for these writes with its web-flow key; the twin can't, so they read unsigned and their SHAs differ (declared with the web-flow cause).

Served over REST (`service_contents.go`):

- `repos/get-content`: a file (base64 `content` wrapped at 60 characters, `_links`, a local `download_url`), a directory as its entries, and the raw media type as the bytes. The root is `contents/` or `contents` (captured `git-rest` 281 and 282); an empty repository is 404 "This repository is empty." (`new-repos` 007). The html media type is not implemented.
- `repos/get-readme` and `repos/get-readme-in-directory`: the README GitHub picks.
- `repos/codeowners-errors`: what is wrong with the [CODEOWNERS file](domain-branch-protection.md#codeowners) (`service_codeowners.go`).
- `repos/download-tarball-archive` and `repos/download-zipball-archive`: a 302 with GitHub's `Cache-Control` and `Expires`, pointing to a local download of the resolved commit. Both formats are built deterministically from the model, with file modes and symlinks; archives containing submodules return 501. Empty directories are not preserved. Archive layout and metadata are not asserted to match GitHub byte for byte.

Local download URLs use the request origin or `--api-url`, and apply the same repository visibility and installation permissions as the corresponding API read on every request. Private downloads therefore require credentials on the follow-up request; there are no signed tokens. Contents links retain the ref; changed-file `raw_url` links use the head commit (base for removals). Archive redirects pin the resolved commit. Local byte transfers do not spend a second core request (believed). Explicitly configuring `--api-url https://api.github.com` retains canonical codeload and raw hosts for fidelity replay, which compares recorded URLs without following them; do not use that setting for offline downloads.

Timing: GitHub dates a contents write's commit when the request arrives and answers a second later (`push-lag` 035, `merge-gate` 048); the replay sends the write at the answer's second, so the pull request it moves reads a second later than GitHub's (declared in `declarations_111_contents.go`, with the `pushed_at` order). A fork's pull request lists its commits with node IDs of the fork's repository (`forks` 016 and 032).

The agreement suite compares a file against `Repository.object(expression: "branch:path")` (`contents_entities.go`) and reads back REST writes and `createCommitOnBranch` through both APIs (`writes_contents_test.go`). The readme and archives have no GraphQL counterpart and are tested in `contents_test.go`.

## Tags, contributors, forks, templates and commit search

The rest of milestone 3's REST operations, in `service_repo_git.go` and `service_search_commits.go`:

- `repos/list-tags`: every tag, newest version first as git's `-v:refname` sorts them (captured on cli/cli, `page-cap` 002 to 005), an annotated tag peeled to its commit. The node ID is the ref's and Last-Modified the repository's `updated_at` (captured: `git-rest` 236 and 563; cli/cli, older than 2021, gave the legacy `03:Ref` node ID, which no twin repository has). A tag of a tree or a blob is not implemented.
- `repos/list-contributors`: commits on the default branch counted per author whose email maps to an account, most first; `anon=1` adds the rest by email. Believed from the description.
- `repos/get-hash-algorithm`: `sha1`, for every repository the twin makes. Believed.
- `repos/create-fork`: the command handler over `repo_forked`, answering 202 with the repository before its git exists (captured: `forks`).
- `repos/create-using-template`: `repo_generated{template, owner, name, description, visibility, include_all_branches}` makes a repository from one marked `is_template`. It is no fork: a network of its own, default labels, and one new root commit per branch it takes (the template's default branch, or every branch with `include_all_branches`), with the tip's files and modes, the message "Initial commit", authored by the caller and committed by GitHub, at the write's time. It is built with (`prdomain.GeneratedHistory`). All of it is believed from GitHub's docs: nothing records it (card 051 part 2). A repository that isn't a template, a name the account has, an owner that isn't there and custom properties are not implemented; the scope is the creates' (`repo`, or `public_repo` for a public result), and the 201 is the create's.
- `search/commits`: the default branches' commits of the repositories the viewer can search, by keywords in the message and the qualifiers `user:`, `org:`, `repo:`, `author:`, `committer:`, `author-name:`, `author-email:`, `author-date:` (and the committer's), `merge:`, `hash:`, `parent:`, `tree:` and `is:`; best match or `author-date` and `committer-date` sorts, best match newest committed first. An item's `committer` is a git user, as the description's example has it, and `score` is 1. Any other qualifier or sort, and a search delay above 0 (the twin keeps no time a commit was indexed), is not implemented. Believed: the only recordings are the flagged admin's 422, which `flaggedSearch` gives.

## GraphQL's blame, files, submodules and the rest

Milestone 3's remaining GraphQL fields, in `resolver_git_extras.go`. No capture reads any of them (card 051 part 2 records `git-graphql`), so each is believed, from the schema's descriptions and git's behaviour:

- `Commit.blame(path)`: `gitmodel`'s `Blame`, git blame without `-M` or `-C`. Each line goes to the newest commit that changed it: a commit passes to a parent the lines git's default diff leaves alone, a parent with the very same file takes all of them, a merge offers its lines to each parent in turn, and a file missing from a parent is followed through a rename. Commits are taken newest committer date first, as git's queue takes them. Ranges are `git blame --porcelain`'s groups. `TestBlameMatchesGit` checks it against git on 40 random histories with merges, renames and dates out of order. A path that isn't a file, a submodule and a binary file are not implemented.
- `Commit.file(path)`: the tree entry at the path, null if there is none. `Commit.repository`, `commitUrl` and `commitResourcePath` (the commit's `url` and `resourcePath`), and `treeUrl` and `treeResourcePath` (`/owner/name/tree/<oid>`).
- `Commit.authoredByCommitter`: the author and the committer have the same name and email. `committedViaWeb`: GitHub committed it (`GitHub <noreply@github.com>`, as its web edits, merges and generated commits are). `onBehalfOf`: the organisation an `on-behalf-of: @org <email>` trailer in the last paragraph names, null without one.
- Submodules (`Repository.submodules`, at the default branch, and `Commit.submodules`): `.gitmodules` read as git reads a config file (`ParseGitmodules`, checked against `git config --list`), in the file's order, leaving out a section without a path or a url. `gitUrl` is the url as written, and `subprojectCommitOid` the commit the gitlink at the path pins, null if there is none.
- `TreeEntry.size` (a blob's bytes, 0 for a tree or a submodule), `lineCount` (a text blob's lines, a last line without a newline counted; null otherwise) and `extension` (Ruby's `File.extname`: `.txt`, none for `.gitignore`). `submodule` is null for an entry that isn't one.
- `ComparisonCommitConnection.authorCount`: the different authors and `Co-authored-by` co-authors of the commits, told apart by email regardless of case.
- `GitActor.avatarUrl(size)`: the avatar of the account the email belongs to.

These answer "not implemented", each with what would bring it:

| Field | Why | Owner |
| --- | --- | --- |
| `GpgSignature`, `SshSignature`, `SmimeSignature`, `UnknownSignature` (every field) | Nothing the twin makes is signed, and it holds no keys to check a signature with: `Commit.signature` is null for an unsigned commit and not implemented for a signed one | Signed commits, below: a pushed commit keeps its signature's bytes, but checking it needs the signer's keys |
| `BlameRange.age` | GitHub's quantile formula isn't known | A `git-graphql` recording (card 051 part 2) |
| `TreeEntry.isGenerated` (and `language`) | Linguist's rules, which the twin doesn't run | Linguist, below |
| `TreeEntry.submodule` of a submodule | An entry doesn't know the commit whose `.gitmodules` names it (a tree is reached by oid too) | A `git-graphql` recording, to see what GitHub reads it from |
| `GitActor.avatarUrl` of an email that is no account's | GitHub's avatar-by-email URL isn't known | A `git-graphql` recording |
| `Commit.messageHeadlineHTML`, `messageBodyHTML` | GitHub's rendering of a commit message (linking, truncation) isn't known | A `git-graphql` recording |
| `Commit.viewerCanSubscribe`, `viewerSubscription` | Commit subscriptions aren't modelled | Notifications, a later domain |
| `Commit.tarballUrl`, `zipballUrl`, and `commitUrl` and `commitResourcePath` of a `Blob`, `Tree` or `Tag` | The URLs' forms aren't known | A `git-graphql` recording |
| `Comparison.id` | The node ID's form isn't known | A `git-graphql` recording |

## Commit comments

A comment on a commit of a repository, as a whole: made, edited and deleted over REST, read over REST and GraphQL, announced by the `commit_comment` webhook and in the events feed. **All of it is believed**: no capture has a commit comment. The sources are GitHub's pinned description (**D**, `specs/github`), its docs pages read on 2026-12-28 (**P**: [commit comments](https://docs.github.com/en/rest/commits/comments), [permissions required for GitHub Apps](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps)), and a neighbouring rule of the twin's (**N**).

**Causes** (`prdomain/writes_commit_comment.go`): `commit_comment_posted{repo, sha, body}`, whose sequence is the comment's database ID, `commit_comment_edited{repo, comment, body}` and `commit_comment_deleted{repo, comment}`. The state has `commit_comments` (`apply_commit_comment.go`), which go with their repository.

| Rule | How sure |
| --- | --- |
| The comment: `id`, `node_id`, `body`, `commit_id`, `user`, `author_association`, `created_at`, `updated_at`, `url`, `html_url` (`…/commit/{sha}#commitcomment-{id}`), and a reaction rollup | D: the `commit-comment` schema and its example. The node ID's `CC_` is remembered, its shape an issue comment's (N) |
| Lists come by ascending ID, a repository's and a commit's, in pages with `Link` | D: "Comments are ordered by ascending ID" |
| Anyone signed in who reads the repository comments | N: the docs name no role. An organisation's setting that turns commit comments off isn't modelled |
| Its author or an admin edits it, its author or someone with write deletes it | N: an [issue comment's](domain-issues.md#issue-comments) rules |
| An edit moves the comment's `updated_at`, and nothing else's; no pull request or repository is bumped | N |
| `author_association` is [computed on read](domain-pull-requests.md#authorassociation), as every comment's | N |
| An App reads with Metadata, and without it what is public; it makes one with Contents at read, and edits and deletes with Contents at write | P. The twin doesn't model a bot's commit comment: its writes are "not implemented" |
| `commit_comment` has one action, `created`, for an App with Contents at read, and its `comment` is REST's; an edit and a deletion send nothing | D: the description's webhooks |
| The feed has a `CommitCommentEvent` with `action: created` and the comment | D: the `commit-comment-event` schema |
| 201 with `Location`, the comment's API URL; 200 for an edit; 204 for a deletion; 404 for a comment that isn't there, or is another repository's | D for the statuses; N for the other repository's |

**Refused by name**, as nothing says what GitHub does:

| Case | Why |
| --- | --- |
| A comment on a file or a line (`path`, `position`, `line` in the body) | What GitHub derives of `line` from `position`, and which it refuses, isn't known. So every comment's `path`, `position` and `line` are null |
| A commit named by a ref or an abbreviated SHA, and one that isn't there | Whether GitHub resolves the one, and what it answers the other, in a list and in a create |
| A blank body | The 422's words |
| Editing somebody else's comment without admin, deleting it without write | The status and the words |
| A blocked user's comment | As [every blocked write](domain.md#blocks) |
| An App's installation token making, editing or deleting one | A bot's commit comment isn't modelled |
| The body as text or HTML (`application/vnd.github-commitcomment.html+json` and the others) | The twin's Markdown rendering covers [one plain line](domain-issues.md#issue-comments), and these media types aren't wired |

**GraphQL** has no mutation that makes, edits or deletes a commit comment: those are REST's. It serves `Repository.commitComments`, `Commit.comments`, `node(id:)` and of `CommitComment` its `id`, `databaseId`, `author`, `authorAssociation`, `body`, `commit`, `repository`, `createdAt`, `updatedAt`, `publishedAt`, `lastEditedAt`, `editor`, `includesCreatedEdit`, `createdViaEmail`, `path` and `position` (null), `url`, `resourcePath` and `viewerDidAuthor`, and its reactions (below). Not implemented: `bodyHTML`, `bodyText`, `isMinimized` and the rest of minimizing, `userContentEdits`, `viewerCanDelete`, `viewerCanUpdate`, `viewerCannotUpdateReasons`, `User.commitComments`, `CommitCommentThread` and a pull request's `PullRequestCommitCommentThread`.

**Reactions** to a commit comment are an [issue comment's](domain-issues.md#assignees-and-reactions), which are captured there and believed here: anyone signed in who reads the repository reacts, 201, and the same again is 200 with the first (documented: "a response with an HTTP 200 status means that you already added the reaction type to this commit comment"); a content outside the eight is the same 422; its user takes it back, 204, another's is 403 "Must have admin rights to Repository." and a gone one 404; nothing's `updated_at` moves, and no webhook or feed entry is made. The causes are `commit_comment_reaction_added{repo, comment, content}` and `commit_comment_reaction_removed`, of their own because a commit comment is on no issue; the state keeps them in `commit_comment_reactions`, which go with their comment, and the readers of every other reaction read them (`reactedTo`). REST has `reactions/list-for-commit-comment`, `create-for-commit-comment` and `delete-for-commit-comment`, and the comment's rollup; GraphQL takes a commit comment as `addReaction`'s and `removeReaction`'s subject, and serves `CommitComment.reactions`, `reactionGroups` and `viewerCanReact`, and a reaction's `reactable`. An App needs Metadata to list them and Contents at write to react (documented); its reaction is "not implemented", as its commit comment is. A reaction's node ID says what it is on by a number, and a commit comment's is 5 (twin): none was ever read.

The [agreement suite](api-agreement.md) compares the two lists with the two connections, for every viewer, in the base world (erin's edited comment and alice's on `acme/api`'s `main`, bob's on the private `acme/ops`, and one deleted) and after each REST write.

## Pushes

A `git push` is writes ([pushes](git.md#pushes)): `commits_pushed{repo, branch, sha, force, objects}` moves a branch to a commit the push brings, and `ref_created` and `ref_updated` take `objects` too. `objects` are the pushed objects verbatim (`{type, data}`, `data` base64), so nothing about a pushed commit is rebuilt from a spec and its SHA is the client's. The check checks every object as git would (a commit's hash, its tree and parents present, a tree's and a tag's form) on a copy of the store (`Store.Clone`, `Store.PutObjects`) before it takes the ref update, with the same rules as any ref write: the ref names a commit, a branch moves by fast-forward unless forced, and an empty repository's first push makes the default branch. The state stores the objects as `git_objects` and each commit as `git_commits`, so a clone writes them back byte for byte. A push from a spec (`changes`) and a push of objects (`sha`) are one write type with two forms, and the systems after either are the same. Refs written together, by a push or by GraphQL's `updateRefs` (`api: true`), say so in `together`.

## Not built yet

- **Signed commits.** Verification beyond `unsigned` and GitHub's own web-flow signature.
- **Linguist.** A file's language and whether it is generated (`TreeEntry.language` and `isGenerated`, a repository's languages), which GitHub decides with linguist's rules.
