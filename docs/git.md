# Git

> How the twin serves `git clone` and `git fetch` over smart HTTP at GitHub's paths: real bare repositories written from the projection, served by `git http-backend`, with GitHub's answers for who may clone what (card 022).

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
- **Which refs**: `refs/heads/<branch>` for every branch, and `refs/pull/<n>/head` for every pull request: the head branch's tip while it is open, else the head it was frozen at (closed, merged, or its branch deleted). GitHub advertises `refs/pull/<n>/head` for every pull request (observed 2026-11-30 on `octocat/Hello-World`, 2,281 of them). It also advertises `refs/pull/<n>/merge` for some, its test merges; the twin makes them (card 031) but doesn't serve them in a clone yet ([backlog](../tasks/backlog/test-merge-refs.md)). Every other ref, tags too, as the refs API made it (card 107, [refs](domain-git.md#refs)).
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
| A push (`git-receive-pack`) to a repository the caller can see | 501 `not implemented: pushes`: pushes are milestone 3 ([writes](writes-now.md)) | the twin's own; GitHub would take or refuse it |

Git sends no credentials until a 401 asks, so a public repository is always served anonymously, and a bad token in the URL only shows on a private one. Observations are from 2026-11-30, `curl` against `github.com`, anonymous and read-only; the authenticated rows wait for a recording on the [test org](test-org.md).

## Decisions

- **No go-git.** AGENTS.md planned go-git to write the repositories. `gitmodel` already is git's object format, checked against the git binary since card 017, so writing its bytes is the whole job, and a second implementation would be a second model to keep in step (and a large dependency). The check that matters is unchanged: real git reads the repositories (`git fsck --strict`) and the clone agrees with both APIs (`TestCloneAgreesWithAPIs`). This holds for clones, where every commit is one the twin made. Pushes need more than go-git would have given: `gitmodel` can't yet represent what a client pushes (file modes, signed commits, exact message bytes, binary content), and that's a limit of the event model, not of the library that writes the objects ([git push groundwork](../tasks/backlog/git-push-groundwork.md)).
- **The git binary is a runtime dependency, not compiled in.** `gitserve` finds `git` on `PATH` and runs `git http-backend` through `net/http/cgi`; without it, git's endpoints answer 500 and the rest of the twin works (startup logs what was found), and the oracle tests skip. Linking git instead isn't an option: git is a set of programs, not a library (`die()` exits the process, global state, no stable API), and libgit2, the embeddable one, has no server side (`upload-pack`, `receive-pack`), is a second implementation whose bytes aren't git's, and would need cgo, which the project avoids (`modernc.org/sqlite` for the same reason). The twin doesn't pin or bundle a git: it uses the one it finds and degrades without it, and whoever ships it (Docker, Nix) may bundle one ([tools and shipping](tools-and-shipping.md)).
- **Written when asked, inside the lock.** Each git request writes the snapshot and runs the backend holding the twin, so refs can't move while git reads them and the repository is never behind the clock. Writing after every tick instead would cost every event a file write, for the few repositories anyone clones. The body is read before the lock and the response buffered, as for the APIs, so a slow client can't hold the twin. At test scale a clone takes milliseconds.
- **GitHub's URLs stay in bodies.** Rooting `clone_url` at the twin, as API URLs are, would diverge from every recording and from `html_url + ".git"`, and wouldn't help a consumer that builds its own URL. git's `insteadOf` points both kinds at the twin.
- **Merges are made by `gitmodel`, not by git.** A merge, a squash, a rebase and the test merge are three-way merges in the model (`gitmodel.MergeTrees`: whole-file rules, then xdiff's line merge), so the commits stay ones the twin hashes itself. The line merge is checked against `git merge-file` on 600 random cases (`TestLineMergeMatchesGit`); the tree rules (delete/modify, add/add, binary, a file against a directory) only by hand-written cases. **believed: the merge base.** Where two commits have several best common ancestors (a criss-cross merge), `Store.MergeBase` takes the newest by committer date, then the smallest SHA, while git's ort merges them into a virtual base first, so such a merge may differ from git's ([merge oracle against git](../tasks/backlog/merge-oracle-against-git.md)).
- **No faults on git yet.** Git requests aren't counted against `/_twin/faults` rules and carry none of the API's headers ([backlog](../tasks/backlog/git-clone-faults.md)).

## Not yet

- Pushes through `git-receive-pack`, and the hook that turns them into events ([writes now](writes-now.md), milestone 3); what has to change first is in [git push groundwork](../tasks/backlog/git-push-groundwork.md).
- A minimum git version checked at startup, and oracle tests that fail rather than skip without git ([git push groundwork](../tasks/backlog/git-push-groundwork.md)).
- `refs/pull/<n>/merge` ([test-merge-refs](../tasks/backlog/test-merge-refs.md)), and SSH.
- Git clone faults: failing or cut-off clones ([backlog](../tasks/backlog/git-clone-faults.md)).
- Recordings of the authenticated answers and of a private repository.
