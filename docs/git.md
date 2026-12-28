# Git

> How the twin serves `git clone`, `git fetch` and `git push` over smart HTTP at GitHub's paths: real bare repositories written from the projection, served by `git http-backend`, with GitHub's answers for who may clone what, and pushes taken as events through a `pre-receive` hook.

A consumer clones from the twin as it would from `github.com`, and the clone agrees with REST and GraphQL on every SHA, parent and date, because all three come from the same commits: the ones [`gitmodel`](pull-request-events.md#git) hashes the way git does. The twin doesn't emulate git's protocol. Real git serves real repositories.

```mermaid
flowchart LR
    client[git client] -->|"GET /o/r.git/info/refs<br/>POST /o/r.git/git-upload-pack"| match{gitserve.Match}
    match -->|not git's| rest[REST]
    match --> body[read the body]
    body --> lock["Twin.Exclusive"]
    subgraph lock [one lock]
        auth["viewer from Basic<br/>(token as password)"] --> snap["prproj GitSnapshot<br/>(visible at the clock's now)"]
        snap --> write["gitrepo.Write<br/>&lt;git-dir&gt;/&lt;repo id&gt;.git"]
        write --> backend["git http-backend<br/>(net/http/cgi)"]
    end
    backend --> buf[buffered response] --> client
```

## Pointing a consumer at it

Git's endpoints are on the twin's one host, at the paths `github.com` uses: `http://127.0.0.1:8080/acme/api.git`, with `.git` optional and the owner and name in any case. A token goes where git puts it, as Basic's password with any user name:

    git clone http://x-access-token:fake-token-alice@127.0.0.1:8080/acme/ops.git

Response bodies keep GitHub's `clone_url` (`https://github.com/acme/api.git`), like every other web URL ([`urls`](../internal/github/urls/urls.go)). A consumer that clones the `clone_url` it was given, or builds `https://github.com/...` itself, is pointed at the twin by git's own configuration, unmodified:

    git config --global url."http://127.0.0.1:8080/".insteadOf https://github.com/

The binary writes the repositories to `-git-dir` (default a temporary directory removed on exit; [server](server.md#running-it)). A twin built without one (`server.New` without `WithGitDir`) answers git's endpoints 501.

## Repositories

`internal/gitrepo` writes a snapshot of one repository into a bare repository, and each request writes the snapshot again before git reads it:

- **Objects** are loose, zlib-compressed, exactly the bytes `gitmodel` hashed (`Commit.Objects`). Only missing ones are written, and a commit after its tree, so a commit on disk means a complete one. Nothing is ever removed: a force push's old commits stay, as on GitHub until its gc.
- **Refs** are rewritten whole into `packed-refs` each time, so moved and deleted branches follow the twin. `HEAD` names the default branch, which needn't exist: an empty repository clones as empty, as on GitHub.
- **Which refs**: `refs/heads/<branch>` for every branch, and `refs/pull/<n>/head` for every pull request: the head branch's tip while it is open, else the head it was frozen at (closed, merged, or its branch deleted). GitHub advertises `refs/pull/<n>/head` for every pull request (observed 2026-11-30 on `octocat/Hello-World`, 2,281 of them). It also advertises `refs/pull/<n>/merge` for some, its test merges; the twin serves one for each open pull request whose test merge is readable now (**believed**): the commit `merge_commit_sha` and `potentialMergeCommit` name at that moment, so it is gone while `mergeable` reads null, on a conflict, a close or a merge, and moves when either side does. The test merge's objects are made again from its parents and stored identities when read (its SHA checked against the stored one), so nothing more is kept; an old test merge stays readable by SHA, as on GitHub until its gc ([capture](../tasks/backlog/capture-pull-extras.md)). Every other ref, tags too, as the refs API made it ([refs](domain-git.md#refs)).
- **Config** makes git advertise what GitHub does where git can: `allow-tip-sha1-in-want`, `allow-reachable-sha1-in-want` and `filter` (v0), `ls-refs=unborn` and `fetch=shallow wait-for-done filter` (v2), all observed. Git's own agent string differs (`git/2.x` where GitHub sends `git/github-…`). `pack.threads = 1` makes a pack's bytes depend only on its objects.
- **One directory per repository ID** (`<git-dir>/<id>.git`), so a name doesn't matter, and nothing in it depends on the clock or map order: two twins from one seed write the same bytes (`TestSameSeedSameRepositories`).

What a clone holds is what the viewer may see at the clock's now, because the snapshot is a read of the projection (`prproj.Reader.GitSnapshot`). A push scheduled for later appears when the clock reaches it (`TestCloneFollowsTheClock`).

## Who may clone what

| Request | GitHub's answer | Evidence |
| --- | --- | --- |
| A repository the caller can read (public to anyone, private to a reader) | 200, `Cache-Control: no-store`, `Pragma: no-cache`, `X-Content-Type-Options: nosniff` and the advertisement | observed (public, anonymous) |
| A repository that doesn't exist, or that the caller can't see, with no credentials | 401, `WWW-Authenticate: Basic realm="git", charset="UTF-8"`, the service's content type, body `Repository not found.` (no newline). Git then asks for credentials | observed for one that doesn't exist; believed to be the same for a private one, as REST answers both 404 |
| The same with a token | 404, body `Repository not found.` (git says "repository … not found") | believed |
| A token nobody issued, as Basic's password | 401, `WWW-Authenticate: Basic realm="GitHub"`, `text/plain; charset=UTF-8`, `Invalid username or token. Password authentication is not supported for Git operations.` | observed |
| Another scheme (Bearer) | the same 401 | believed |
| `info/refs` with no `service` (dumb HTTP) | 403 `text/plain`, `Please upgrade your git client.` and a line about dumb HTTP, CRLF-terminated | observed |
| A push (`git-receive-pack`, its advertisement or its POST) anonymously | 401 with `WWW-Authenticate: Basic realm="GitHub"`, so git asks for credentials | believed |
| A push by a viewer without write (an installation token without `contents: write`) to a repository they can see | 403 `text/plain` `Permission to owner/name.git denied to login.` | believed |
| A push to an archived repository | 403 `This repository was archived so it is read-only.` | believed |
| A push the domain refuses (a non-fast-forward without `--force`, deleting the default branch, a ref that isn't a commit) | git's own `! [remote rejected] ... (pre-receive hook declined)`, with `remote: error: <the twin's reason>` | the twin's wording; GitHub's own (`git-push`, card 051 part 2) isn't recorded |
| A push to a [protected branch](domain-branch-protection.md#what-a-rule-does-to-a-branch) its rule refuses | `remote: error: GH006: Protected branch update failed for refs/heads/main.`, a `remote: error:` line per violation, and `! [remote rejected] main -> main (protected branch hook declined)` | the first line and a check's are documented, the other words captured over REST, the reason believed |
| A push that a [ruleset](rulesets.md#the-words) refuses, alone or with a protection rule | `remote: error: GH013: Repository rule violations found for refs/heads/main.` (or `refs/tags/v1`), where the rules are read, a `remote: - ` line per violation with an empty one before it, and `! [remote rejected] main -> main (push declined due to repository rule violations)` | believed, from other people's reports |

Git sends no credentials until a 401 asks, so a public repository is always served anonymously, and a bad token in the URL only shows on a private one. Observations are from 2026-11-30, `curl` against `github.com`, anonymous and read-only; the authenticated rows wait for a recording on the [test org](test-org.md).

## Pushes

A push is a command handler like any API write (`push.go`): git does what git does (reads the pack, checks it, answers in its own protocol) and the twin decides, through the one append function. Under the twin's lock, receive-pack runs twice on the request's body, with `http.receivepack` and the twin's `pre-receive` hook set through `GIT_CONFIG_COUNT`:

```mermaid
sequenceDiagram
    participant C as git push
    participant H as gitserve
    participant R as receive-pack (record)
    participant L as the log
    participant A as receive-pack (answer)
    C->>H: POST git-receive-pack
    H->>R: the body
    R-->>H: hook saves "old new ref" lines and the quarantined objects, declines
    H->>H: cat-file --batch-all-objects, merge-base --is-ancestor
    H->>L: AppendAll: one event per ref, objects verbatim
    L-->>H: taken, or refused with a reason
    H->>A: the same body, hook accepts, saying what was bypassed, or prints the reason and declines
    A-->>C: git's answer
```

- **Events.** One per ref, in the client's order: `commits_pushed{repo, branch, sha, force, objects}` for a branch, `ref_created` or `ref_updated{force}` for any other ref (a tag), `ref_deleted` for a deletion. The objects the repository didn't have ride on the first that isn't a deletion, as `{type, data}` with the exact bytes, so a pushed commit keeps its file modes, signature, binary content, message spacing and dates in any zone, and its SHA. `force` is from git (`merge-base --is-ancestor`), and is always there where an annotated tag moves; the domain refuses a non-fast-forward without it. Each event of a push of several refs also has `together{branches, tags}`, how many there were, and each owes a [`push` webhook](webhooks.md#events), whose caps go by it.
- **What the log lacks, not what the disk lacks.** The disk also holds the open pull requests' test merges, and old ones, which no event brought. A client that merges a base into a head makes the test merge's own tree, and one that has fetched `refs/pull/<n>/merge` needn't send any of it; git keeps neither with the pushed objects, as it has them. So the twin walks from the refs' new tips and takes whatever the log hasn't got, from wherever git has it (`pushedObjects`). `TestPushMerges` pushes merges of two parents, an octopus, a criss-cross, ones of a submodule and of a mode, one that changes nothing and the test merge itself, each into an open pull request's head.
- **All or nothing.** The events are appended together; if the log refuses one, none is taken and the hook prints the reason of every ref that is refused, in the client's order: the push is tried again without each, beside an event that can't be taken. Refs move in the bare repository only when the log took the events, and the next request writes the repository from the projection anyway, so the projection stays its one owner.
- **A protected branch.** Only a `proc-receive` hook can give git a ref's reason, so when a rule refuses a ref the answer comes from a third arrangement: `pre-receive` prints the lines and passes, and `receive.procReceiveRefs=refs` hands every ref to the twin's `proc-receive`, which declines each, a protected one with GitHub's reason and the rest as `pre-receive hook declined`. Git moves no ref then, but once `pre-receive` passes it keeps the pushed objects, and a later push of them would reach the log without them. So that run is on a copy of the repository in the push's scratch directory (`gitrepo.Borrow`: its own refs, the objects borrowed as alternates).
- **Before the hook.** A push receive-pack refuses itself (a bad pack, a stale old value) or that changes nothing is answered from the first run, and nothing is appended.
- **A push of more than 1 MiB** (git's `http.postBuffer`) comes chunked, with no length. The twin reads it whole first, up to 32 MiB, and hands `git http-backend` a body with one (`TestPushInChunks`).
- **Git 2.31 or later** (`GIT_CONFIG_COUNT`), checked once per process and named in the startup log (`gitserve.Found`); an older git fails pushes with 500 and serves clones.
- `TestPushAgreesWithAPIs` pushes an executable, a symlink, binary bytes, a verbatim message, an old author date in another zone, a fast-forward, a refused and then forced rewrite and an annotated tag, and reads them back through REST, GraphQL and a clone. `TestPushRefusals` covers a viewer without write and a refused deletion, and `TestPushProtected` and its neighbours a protected branch.

## Decisions

- **No go-git.** AGENTS.md planned go-git to write the repositories. `gitmodel` already is git's object format, checked against the git binary, so writing its bytes is the whole job, and a second implementation would be a second model to keep in step (and a large dependency). The check that matters is unchanged: real git reads the repositories (`git fsck --strict`) and the clone agrees with both APIs (`TestCloneAgreesWithAPIs`). This holds for clones, where every commit is one the twin made. Pushes needed more than go-git would have given: the event had to carry what a client pushes verbatim (file modes, signed commits, exact message bytes, binary content), a change to the event model, not to the library that writes the objects.
- **The git binary is a runtime dependency, not compiled in.** `gitserve` finds `git` on `PATH` and runs `git http-backend` through `net/http/cgi`; without it, git's endpoints answer 500 and the rest of the twin works (startup logs what was found), and the oracle tests skip. Linking git instead isn't an option: git is a set of programs, not a library (`die()` exits the process, global state, no stable API), and libgit2, the embeddable one, has no server side (`upload-pack`, `receive-pack`), is a second implementation whose bytes aren't git's, and would need cgo, which the project avoids (`modernc.org/sqlite` for the same reason). The twin doesn't pin or bundle a git: it uses the one it finds and degrades without it, and whoever ships it (Docker, Nix) may bundle one ([tools and shipping](tools-and-shipping.md)).
- **Written when asked, inside the lock.** Each git request writes the snapshot and runs the backend holding the twin, so refs can't move while git reads them and the repository is never behind the clock. Writing after every tick instead would cost every event a file write, for the few repositories anyone clones. The body is read before the lock and the response buffered, as for the APIs, so a slow client can't hold the twin. At test scale a clone takes milliseconds.
- **GitHub's URLs stay in bodies.** Rooting `clone_url` at the twin, as API URLs are, would diverge from every recording and from `html_url + ".git"`, and wouldn't help a consumer that builds its own URL. git's `insteadOf` points both kinds at the twin.
- **A merge diffs lines with histogram, everything else with Myers.** ort finds each side's changed lines with git's histogram diff by default, and it can merge where Myers conflicts, or merge to another tree. So does the twin (`gitmodel/histogram.go`): a region is split at a common run of lines, a longer run or a rarer one winning, and each side of it is diffed the same way; a region whose shared lines all occur more than 64 times in the old file goes to Myers. There is no indent heuristic, and two groups of changes that slide into line are diffed again with Myers, which newer gits do (seen in 2.56.1; an older one leaves a line changed that both sides have). That GitHub's git is new enough to do it is **believed**; it matters only where lines repeat. `TestHistogramDiffMatchesGit` compares the diff itself with `git diff --histogram` on 1500 pairs of files (`TWIN_HISTOGRAM_PAIRS=<n>` runs n), and it and the line merge's test skip by name on a git that answers the older way. Patches, line counts and blame keep git's default ([diffs](diffs.md)), and a merge's rename detection compares no lines in order, so no diff algorithm bears on it.
- **Merges are made by `gitmodel`, not by git.** A merge, a squash, a rebase, a revert and the test merge are three-way merges in the model (`gitmodel`'s `mergeSides`: rules for a whole path, its mode and content together, then xdiff's line merge, with renames followed first), so the commits stay ones the twin hashes itself. Two oracles check them against git. The line merge runs against `git merge-file --diff-algorithm=histogram` on 600 random cases, half of them full of repeated lines (`TestLineMergeMatchesGit`). The whole merge (the merge base, a virtual one included, the tree rules and the modes) runs against `git merge-tree --write-tree` on seeded random histories written as the twin writes a repository (`TestMergesMatchGit`): branches, merges, criss-crosses, histories that share nothing, and trees with deletions against changes, files added on both sides, binary files, a file against a directory, the executable bit, symbolic links and submodules, and on trees whose files and directories each side moves about, and on lines of work merged into each other over and over. Every merge of one path that is a submodule somewhere is compared too, plain and as a criss-cross's base (`TestSubmoduleMergesMatchGit`). The twin and git must name the same conflicting paths and, for a clean merge, the same tree. The normal checks run a few of each; `TWIN_MERGE_ORACLE=<n>` runs n. It needs git 2.38 and skips by name on an older one. A difference is shrunk to its smallest history and fails unless its class is declared; each one found is kept as a fixed case (`fixedMergeCases`). Three classes are declared, counted on every run:
  - **Markers in a clean file.** One side renames and changes a file, the other changes it so that the two conflict, and there is a file at the new name that gives way to the renamed one: both sides added the same one and the renaming side is ours, or the other side's is empty. git's ort writes the rename's conflict markers into the file and calls it clean, so a merge with no other conflict merges. The twin calls it a conflict: the markers name git's branch arguments, which GitHub's aren't known, and no one wants the file. It is rare: a few in tens of thousands of random merges.

  - **git aborts.** One side renames a submodule (or a symbolic link), the other makes one of the other kind at its old name, and there is something at the new name. git's ort fails an assertion and answers nothing (seen in 2.56.1), so there is no rule to follow; the twin calls it a conflict. In a criss-cross's base, which can't conflict, the twin carries on, with the version of the side that didn't rename.
  - **A file in the way that git doesn't list.** One side renames a directory, and the other adds a file to it that belongs in a directory of the name of a file the first side has. git moves the added file, lists only it, and writes a tree without one of the two; the twin lists the file in its way too. Both conflict: [what following git needs](../tasks/backlog/directory-rename-file-in-way.md).

  What a merge makes of a submodule is in [the git domain](domain-git.md#merges-and-modes).

- **A criss-cross merges against its merge bases, merged.** Where two commits have several best common ancestors, ort merges those into a virtual base and merges against that, and so does the twin (`gitmodel/merge_inner.go`). No commit has the virtual base, and `Store.MergeBase`, which a pull request's diff starts from, still names one commit: the newest by committer date, then the smallest SHA.
  - **Order**: the oldest first by committer date, each merged into what the ones before it made, against the two's own merge base, which can be virtual in turn. Of two as old, the one git's walk back from the two tips meets last goes first.
  - **A conflict between them** never fails the merge; the base keeps something for it. Lines both changed stay as conflict markers, labelled `Temporary merge branch 1` and `2` (with the file's name where a rename gave it several), two longer for each merge deeper and one longer for a rename's own merge. A file changed on one side and deleted on the other, one made two kinds of file, and a binary file, a symbolic link or a submodule both changed are as in their own base, which for one both added is an empty file (binary) or none. A file where the other has a directory moves to `<path>~Temporary merge branch <n>`.
  - **Renames** are followed, a file renamed to two names landing merged at both, but not directory renames.

  The oracle checks the base itself, byte for byte, by a merge whose one side is the twin's base: it is clean only if git's is the same (`mergeCase.baseOnly`). The text of a conflict is also checked alone, against the file git leaves in a conflicting merge's tree (`TestConflictMarkersMatchGit`). That GitHub's merge has git's virtual base is **believed** (GitHub merges with git; no capture has a criss-cross).

- **A merge follows renames**, as ort follows them by default (`gitmodel`'s `mergeRenames`), each side's against the merge base:
  - **Detection** is a [diff's](diffs.md#renames), but an empty file is never renamed, the limit is 7000² pairs, past the exact renames only files whose move could change the merge are looked for, and a file whose name isn't unique is tried in the directory most of its directory's files went to. Some of git's ties fall to the order of its hash maps, which the twin follows (`hashOrder`).
  - **A renamed file** is merged under its new name with what the other side made of the old one. It conflicts at the new name if the other side deleted it, at all three names if the sides gave it two, and as two files added if both sides have a file at the new name.
  - **A directory rename**: a file one side put in a directory the other side moved (most of its files went to one place) goes along, and that is a conflict at the new path, to be confirmed (`merge.directoryRenames=conflict`). Where the new path is taken, or several files would land on it, it conflicts there too, and a directory whose files went to two places in equal numbers conflicts in itself. git may then list no conflicting file, only a message; the twin names the path or the directory.

  That GitHub's merge follows renames, and leaves a directory rename as a conflict, is **believed** (GitHub merges with git; no capture has a renamed file changed on the other side): [what to capture](../tasks/backlog/capture-merge-renames.md).

- **Faults only for a rule that asks for git.** A [fault rule with `git`](faults.md#git) fails a clone, fetch or push with a 5xx, or cuts its answer off. The 5xx shape is believed: the status with no body. An API rule never counts a git request, and git's answers carry none of the API's headers.

## Not yet

- As recorded: GitHub's wording for a refused push, a protected branch's among them, and what the API shows after a push (`pushed_at`, the commits): `git-push` (card 051 part 2).
- SSH.
- Recordings of the authenticated answers and of a private repository.
