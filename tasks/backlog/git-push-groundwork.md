# Git push groundwork

What has to change before the twin takes pushes over HTTP or SSH. Card 022 serves clones from repositories written by `gitmodel` and `gitrepo`, which is enough for commits the twin makes itself. A real `git push` sends commits `gitmodel` can't represent, and the twin's git binary isn't pinned. See [git](../../docs/git.md#decisions).

## Commits gitmodel can't represent

A tree is `map[string]string` (path to content) and a commit is tree, parents, author, committer and message, so every pushed commit is re-hashed from a spec. Anything the spec drops gives a different SHA from the one the client pushed, and the clone and the APIs disagree:

- File modes: executables (`100755`), symlinks (`120000`) and submodules (`160000`) are all written `100644` (`buildTree`).
- Extra commit headers: `gpgsig` (signed commits are common), `encoding`, `mergetag`.
- Exact message bytes: `finish` trims trailing newlines and adds exactly one.
- Binary content: file content is a JSON string in events, and `encoding/json` replaces invalid UTF-8 with U+FFFD.
- Tags: none.

Proposed:

1. Two kinds of commit. Story-authored commits stay specs (what fixture authors want to write). Pushed commits are stored verbatim: the push event carries the objects the client sent. This is still a cause ("these objects were pushed to this ref"), not an effect. `gitmodel` parses raw commits and trees, and the SHA is the hash of the bytes, so it is exact by construction.
2. Widen `gitmodel`'s tree from path to content to path to (mode, blob), so stories can make executables and symlinks too.
3. Make event content binary-safe: base64, or check the msgpack path is byte-safe.

## Taking a push

- A `pre-receive` hook, not only `post-receive`, so the push is a command handler like other writes: validate against the projection (permission, archived, branch protection), append the event, apply it, and refuse with GitHub's message otherwise, before any ref moves. AGENTS.md names `post-receive`; update it when this lands.
- One owner of the bare repository. Today every git request rewrites it from the projection. Once `receive-pack` writes to it too, the projection must stay the source of truth: pushed objects count only once their event is appended, and the next snapshot must not lose them.
- Reading pushed objects: `git cat-file --batch` on the binary already needed, or the parser above. Not go-git or libgit2 (below).
- SSH is separate from the above: an sshd, or `golang.org/x/crypto/ssh`, that maps the key to a viewer and runs `git-upload-pack` / `git-receive-pack`.

## The git binary

The twin needs `git` on `PATH` (`gitserve.New`) to serve clones, and pushes will lean on it more. It is a runtime dependency, not compiled in (no cgo; git isn't a library and libgit2 has no server side, see [git](../../docs/git.md#decisions)).

- Decide whether git's version needs holding. The flake's `flake.lock` pins the dev shell's git, but the twin doesn't pin or bundle one (the twin ships as in [tools and shipping](../../docs/tools-and-shipping.md)), and git's version changes `http-backend`'s advertised capabilities, agent string and pack bytes, so "same seed, same bytes" doesn't hold across machines.
- Bundling a git with the twin (a container image, or a Nix package) is an option for whoever ships it, not a plan ([tools and shipping](../../docs/tools-and-shipping.md)); the twin uses the git it finds.
- Check git's version at startup against a minimum and fail only the git features with a clear error for one below it (a missing git already does; startup logs the version found, card 104).
- Fail, don't skip, the git oracle tests (`gitoracle_test.go`, `TestCloneAgreesWithAPIs`) under `mise run verify`, so a missing git can't quietly turn off the check that clones and APIs agree.
