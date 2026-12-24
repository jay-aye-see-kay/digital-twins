#!/usr/bin/env bash
# Capture: milestone 3's REST git database (card 051, part 1), in throwaway
# repositories of its own (cap-git-<run>, public, and cap-git-<run>-priv,
# private), once per REST API version: blobs, trees, commits, refs and tags
# (annotated and lightweight) with their reads and error cases (unknown SHA,
# bad tree, non-fast-forward update, a protected branch, a viewer without
# write), a commit's `verification` as an API-made and a contents-API commit
# show it, and the neighbours that read the same objects: contents, branches,
# commits, compare, tags, hash algorithm, contributors, archives, merges.
#
# Viewers: admin (the owner), bravo (a collaborator with write, an org
# member), charlie (the flagged non-member: no write), anon. NOT alpha (an
# owner until the invitation limit clears), and no read-only member, outside
# collaborator or App (docs/raw-captures.md#card-051-progress). The org's
# membership is never changed. Branch protection (a `later` operation) is set
# up and removed as scaffolding for the protected-branch refusals.
#
# A status the script did not expect is warned about and kept (it is GitHub's
# answer, and a recording of it), not fatal, except a rate limit, which stops
# the run. An EXIT trap deletes both repositories. Writes are paced one a
# second (the secondary limit is 80 content-creating requests a minute and
# 500 an hour).
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-git-rest"
O=$CAPTURE_ORG
LOW=$(printf '%s' "$RUN" | tr 'A-Z' 'a-z')
NAME=cap-git-$LOW
R=$O/$NAME
P=$R-priv
BAD=0
CREATED=()

undo() {
  set +e
  local r
  for r in ${CREATED[@]+"${CREATED[@]}"}; do
    gh_as admin api -X DELETE "/repos/$O/$r" >/dev/null 2>&1
  done
  _capture_cleanup
}
trap undo EXIT

want() {
  local w=${1//,/|}
  if [ "$CAPTURE_STATUS" = 403 ] || [ "$CAPTURE_STATUS" = 429 ]; then
    if jq -e '(.message // "") | test("rate limit"; "i")' "$CAPTURE_LAST" >/dev/null 2>&1; then
      if [ "$(jq -r .persona "$CAPTURE_FILE")" = anon ]; then
        echo "anon is rate limited: no more anon requests" >&2
        ANON_LEFT=0
        BAD=$((BAD + 1))
        return 0
      fi
      echo "RATE LIMITED at $CAPTURE_FILE: stopping" >&2
      exit 1
    fi
  fi
  case "|$w|" in *"|$CAPTURE_STATUS|"*) return 0 ;; esac
  echo "WARN status $CAPTURE_STATUS (wanted $w) in $CAPTURE_FILE: $(jq -c '.message // .' "$CAPTURE_LAST" 2>/dev/null | cut -c1-160)" >&2
  BAD=$((BAD + 1))
}
ANON_LEFT=0
spend_anon() {
  [ "$1" != anon ] && return 0
  [ "$ANON_LEFT" -gt 0 ] || return 1
  ANON_LEFT=$((ANON_LEFT - 1))
}
rd() { # <want> <persona> GET <path>
  spend_anon "$2" || return 0
  rest "${@:2}"
  want "$1"
}
wr() { # <want> <persona> <method> <path> [body]
  spend_anon "$2" || return 0
  rest "${@:2}"
  want "$1"
  sleep 1
}
j() { jq -nc "$@"; }
b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
sha() { last -r '.sha // ""'; }

note "setup: a public and a private repository, bravo with write on both"
wr 201 admin POST "/orgs/$O/repos" "$(j --arg n "$NAME" '{name:$n, private:false, auto_init:true, has_wiki:false, description:"Throwaway repository for the git database capture"}')"
CREATED+=("$NAME")
wr 201 admin POST "/orgs/$O/repos" "$(j --arg n "$NAME-priv" '{name:$n, private:true, auto_init:true, has_wiki:false}')"
CREATED+=("$NAME-priv")
wr 201,204 admin PUT "/repos/$R/collaborators/ghtwin-bravo" '{"permission":"push"}'
wr 201,204 admin PUT "/repos/$P/collaborators/ghtwin-bravo" '{"permission":"push"}'
rd 200 admin GET "/repos/$R/collaborators/ghtwin-bravo/permission"
rd 200 admin GET "/repos/$R/git/ref/heads/main"
BASE=$(last -r '.object.sha')
rd 200 admin GET "/repos/$R/git/commits/$BASE"
BASE_TREE=$(last -r '.tree.sha')
rd 200 admin GET "/repos/$R/git/trees/$BASE_TREE"
README_SHA=$(last -r '.tree[] | select(.path == "README.md") | .sha')
rd 200 admin GET "/repos/$P/git/ref/heads/main"
PBASE=$(last -r '.object.sha')
ZERO=0000000000000000000000000000000000000000
UNKNOWN=0123456789abcdef0123456789abcdef01234567

pass() { # <version> <tag> <anon budget>
  API_VERSION=$1
  ANON_LEFT=$3
  local tag=$2 B1 B2 B3 B4 T1 T2 T3 T4 C1 C2 C3 C4 TG1 TG2 TG3 K1 K2 FS FS2
  note "[$tag] ===== REST API $1 ====="

  note "[$tag] reads of the initial state, as each viewer"
  for p in admin bravo charlie anon; do
    rd 200 $p GET "/repos/$R/git/ref/heads/main"
    rd 200 $p GET "/repos/$R/git/commits/$BASE"
    rd 200 $p GET "/repos/$R/git/trees/$BASE_TREE"
    rd 200 $p GET "/repos/$R/git/blobs/$README_SHA"
  done
  note "[$tag] reads of the private repository: members and not"
  rd 404 anon GET "/repos/$P/git/ref/heads/main"
  for p in admin bravo charlie; do
    rd 200,404 $p GET "/repos/$P/git/ref/heads/main"
    rd 200,404 $p GET "/repos/$P/git/commits/$PBASE"
    rd 200,404 $p GET "/repos/$P/git/trees/$PBASE"
    rd 200,404 $p GET "/repos/$P/git/matching-refs/heads"
  done
  wr 201,404 bravo POST "/repos/$P/git/blobs" '{"content":"private by bravo","encoding":"utf-8"}'
  wr 404 charlie POST "/repos/$P/git/blobs" '{"content":"private by charlie","encoding":"utf-8"}'
  wr 404,401 anon POST "/repos/$P/git/blobs" '{"content":"private by anon","encoding":"utf-8"}'

  note "[$tag] refs: reads, listing and not found"
  rd 200 admin GET "/repos/$R/git/matching-refs/heads"
  rd 200 admin GET "/repos/$R/git/matching-refs/heads/ma"
  rd 200 admin GET "/repos/$R/git/matching-refs/tags"
  rd 200 admin GET "/repos/$R/git/matching-refs/refs/heads/main"
  rd 200 admin GET "/repos/$R/git/matching-refs/"
  rd 404 admin GET "/repos/$R/git/ref/heads/no-such-branch"
  rd 404 admin GET "/repos/$R/git/ref/tags/no-such-tag"
  rd 404 admin GET "/repos/$R/git/ref/heads"
  rd 200,404 admin GET "/repos/$R/git/ref/refs/heads/main"
  rd 200,404,405 admin GET "/repos/$R/git/refs"
  rd 404 admin GET "/repos/$R-no-such/git/ref/heads/main"
  rd 404 anon GET "/repos/$R-no-such/git/ref/heads/main"
  rd 200 anon GET "/repos/$R/git/matching-refs/heads"

  note "[$tag] blobs: create (utf-8, base64, default, empty), refusals"
  wr 201 bravo POST "/repos/$R/git/blobs" "$(j --arg c "Hello from bravo [$tag]
second line
" '{content:$c, encoding:"utf-8"}')"
  B1=$(sha)
  wr 201 admin POST "/repos/$R/git/blobs" "$(j --arg c "$(printf '\000\001\002binary\377' | base64 | tr -d '\n')" '{content:$c, encoding:"base64"}')"
  B2=$(sha)
  wr 201 admin POST "/repos/$R/git/blobs" '{"content":"no encoding given\n"}'
  B3=$(sha)
  wr 201 admin POST "/repos/$R/git/blobs" '{"content":"","encoding":"utf-8"}'
  B4=$(sha)
  wr 201 admin POST "/repos/$R/git/blobs" "$(j --arg c "Hello from bravo [$tag]
second line
" '{content:$c, encoding:"utf-8"}')"
  wr 201 admin POST "/repos/$R/git/blobs" '{"content":"unicode: café ☃\n","encoding":"utf-8"}'
  # GitHub took an unknown encoding and bad base64 (20261203T153415Z-git-rest 067, 069)
  wr 201 admin POST "/repos/$R/git/blobs" '{"content":"x","encoding":"latin1"}'
  wr 422 admin POST "/repos/$R/git/blobs" '{"encoding":"utf-8"}'
  wr 201 admin POST "/repos/$R/git/blobs" '{"content":"!!!not base64!!!","encoding":"base64"}'
  wr 422,400 admin POST "/repos/$R/git/blobs" '{"content":5}'
  wr 422,400 admin POST "/repos/$R/git/blobs" 'not json'
  wr 404,403 charlie POST "/repos/$R/git/blobs" '{"content":"by charlie","encoding":"utf-8"}'
  wr 401 anon POST "/repos/$R/git/blobs" '{"content":"by anon","encoding":"utf-8"}'
  wr 401 invalid POST "/repos/$R/git/blobs" '{"content":"by nobody","encoding":"utf-8"}'
  wr 404 admin POST "/repos/$R-no-such/git/blobs" '{"content":"x","encoding":"utf-8"}'

  note "[$tag] blobs: read"
  for p in admin bravo charlie anon; do rd 200 $p GET "/repos/$R/git/blobs/$B1"; done
  rd 200 admin GET "/repos/$R/git/blobs/$B2"
  rd 200 admin GET "/repos/$R/git/blobs/$B3"
  rd 200 admin GET "/repos/$R/git/blobs/$B4"
  ACCEPT=application/vnd.github.raw+json rd 200 admin GET "/repos/$R/git/blobs/$B1"
  ACCEPT=application/vnd.github.raw+json rd 200 admin GET "/repos/$R/git/blobs/$B2"
  rd 404 admin GET "/repos/$R/git/blobs/$UNKNOWN"
  rd 404 admin GET "/repos/$R/git/blobs/$ZERO"
  rd 422,404 admin GET "/repos/$R/git/blobs/not-a-sha"
  rd 200,404,422 admin GET "/repos/$R/git/blobs/${B1:0:7}"
  rd 404,422 admin GET "/repos/$R/git/blobs/$BASE_TREE"
  rd 404,422 admin GET "/repos/$R/git/blobs/$BASE"

  note "[$tag] trees: create, with a base tree, modes, nesting, deletion, refusals"
  wr 201 bravo POST "/repos/$R/git/trees" "$(j --arg b "$B1" --arg bt "$BASE_TREE" '{base_tree:$bt, tree:[{path:"docs/a.txt", mode:"100644", type:"blob", sha:$b}, {path:"bin/run.sh", mode:"100755", type:"blob", content:"#!/bin/sh\necho hi\n"}, {path:"link", mode:"120000", type:"blob", content:"docs/a.txt"}]}')"
  T1=$(sha)
  wr 201 admin POST "/repos/$R/git/trees" '{"tree":[{"path":"only.txt","mode":"100644","type":"blob","content":"x\n"}]}'
  T2=$(sha)
  wr 201 admin POST "/repos/$R/git/trees" "$(j --arg t "$T1" '{base_tree:$t, tree:[{path:"link", mode:"100644", type:"blob", sha:null}]}')"
  T3=$(sha)
  wr 201,422 admin POST "/repos/$R/git/trees" '{"tree":[]}'
  wr 201 admin POST "/repos/$R/git/trees" "$(j --arg t "$T2" --arg b "$B2" '{tree:[{path:"d", mode:"040000", type:"tree", sha:$t}, {path:"z.bin", mode:"100644", type:"blob", sha:$b}, {path:"a b.txt", mode:"100644", type:"blob", content:"space in name\n"}]}')"
  T4=$(sha)
  wr 201,422 admin POST "/repos/$R/git/trees" "$(j --arg c "$BASE" '{tree:[{path:"sub", mode:"160000", type:"commit", sha:$c}]}')"
  wr 201 admin POST "/repos/$R/git/trees" "$(j --arg b "$B1" '{tree:[{path:"b.txt", mode:"100644", type:"blob", sha:$b}, {path:"a.txt", mode:"100644", type:"blob", sha:$b}]}')"
  wr 422 admin POST "/repos/$R/git/trees" "$(j --arg u "$UNKNOWN" '{tree:[{path:"x", mode:"100644", type:"blob", sha:$u}]}')"
  wr 422 admin POST "/repos/$R/git/trees" "$(j --arg b "$B1" '{tree:[{path:"x", mode:"100666", type:"blob", sha:$b}]}')"
  wr 422 admin POST "/repos/$R/git/trees" "$(j --arg b "$B1" '{tree:[{mode:"100644", type:"blob", sha:$b}]}')"
  wr 422 admin POST "/repos/$R/git/trees" "$(j --arg b "$B1" '{tree:[{path:"../x", mode:"100644", type:"blob", sha:$b}]}')"
  wr 422 admin POST "/repos/$R/git/trees" "$(j --arg b "$B1" '{tree:[{path:".git/config", mode:"100644", type:"blob", sha:$b}]}')"
  wr 422 admin POST "/repos/$R/git/trees" "$(j --arg b "$B1" '{tree:[{path:"x", mode:"100644", type:"tree", sha:$b}]}')"
  wr 422 admin POST "/repos/$R/git/trees" "$(j --arg b "$B1" '{tree:[{path:"x", mode:"100644", type:"blob", sha:$b, content:"both"}]}')"
  wr 422 admin POST "/repos/$R/git/trees" "$(j --arg u "$UNKNOWN" '{base_tree:$u, tree:[{path:"x", mode:"100644", type:"blob", content:"y"}]}')"
  # a commit as the base tree is taken as its tree (108)
  wr 201 admin POST "/repos/$R/git/trees" "$(j --arg b "$BASE" '{base_tree:$b, tree:[{path:"x", mode:"100644", type:"blob", content:"a commit as the base tree"}]}')"
  wr 422,400 admin POST "/repos/$R/git/trees" '{}'
  wr 404,403 charlie POST "/repos/$R/git/trees" '{"tree":[{"path":"x","mode":"100644","type":"blob","content":"c"}]}'
  wr 401 anon POST "/repos/$R/git/trees" '{"tree":[{"path":"x","mode":"100644","type":"blob","content":"a"}]}'

  note "[$tag] trees: read"
  for p in admin bravo charlie anon; do rd 200 $p GET "/repos/$R/git/trees/$T1"; done
  rd 200 admin GET "/repos/$R/git/trees/$T1?recursive=1"
  rd 200 admin GET "/repos/$R/git/trees/$T1?recursive=true"
  rd 200 admin GET "/repos/$R/git/trees/$T1?recursive=0"
  rd 200 admin GET "/repos/$R/git/trees/$T4?recursive=1"
  rd 200 admin GET "/repos/$R/git/trees/$T3"
  rd 200 admin GET "/repos/$R/git/trees/$BASE"
  rd 200 admin GET "/repos/$R/git/trees/main"
  rd 200 admin GET "/repos/$R/git/trees/main?recursive=1"
  rd 200 admin GET "/repos/$R/git/trees/heads/main"
  rd 404 admin GET "/repos/$R/git/trees/$UNKNOWN"
  rd 404,422 admin GET "/repos/$R/git/trees/no-such-branch"
  rd 404,422 admin GET "/repos/$R/git/trees/$B1"
  rd 200,404 admin GET "/repos/$R/git/trees/4b825dc642cb6eb9a060e54bf8d69288fbee4904"

  note "[$tag] commits: create (default identity, custom dates, root, merge), refusals"
  wr 201 bravo POST "/repos/$R/git/commits" "$(j --arg t "$T1" --arg p "$BASE" '{message:"First API commit\n\nWith a body.\n", tree:$t, parents:[$p]}')"
  C1=$(sha)
  wr 201 admin POST "/repos/$R/git/commits" "$(j --arg t "$T3" --arg p "$C1" '{message:"Second API commit", tree:$t, parents:[$p], author:{name:"Old Author", email:"old@example.com", date:"2020-01-02T03:04:05Z"}, committer:{name:"Other Committer", email:"committer@example.com", date:"2021-02-03T04:05:06+13:00"}}')"
  C2=$(sha)
  wr 201 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"A root commit", tree:$t, parents:[]}')"
  C3=$(sha)
  wr 201 admin POST "/repos/$R/git/commits" "$(j --arg t "$T4" --arg a "$C2" --arg b "$C3" '{message:"A merge commit", tree:$t, parents:[$a, $b]}')"
  C4=$(sha)
  wr 201 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"No parents key", tree:$t}')"
  wr 201 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"Author only", tree:$t, parents:[], author:{name:"Only Author", email:"only@example.com"}}')"
  wr 201,422 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"", tree:$t, parents:[]}')"
  wr 201,422 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"Future date", tree:$t, parents:[], author:{name:"F", email:"f@example.com", date:"2099-01-01T00:00:00Z"}}')"
  wr 422 admin POST "/repos/$R/git/commits" "$(j --arg u "$UNKNOWN" '{message:"unknown tree", tree:$u, parents:[]}')"
  wr 422 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" --arg u "$UNKNOWN" '{message:"unknown parent", tree:$t, parents:[$u]}')"
  wr 422 admin POST "/repos/$R/git/commits" "$(j --arg b "$B1" '{message:"a blob as the tree", tree:$b, parents:[]}')"
  wr 422 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"a tree as the parent", tree:$t, parents:[$t]}')"
  wr 422 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"bad date", tree:$t, parents:[], author:{name:"A", email:"a@example.com", date:"yesterday"}}')"
  wr 422 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"no email", tree:$t, parents:[], author:{name:"A"}}')"
  wr 422 admin POST "/repos/$R/git/commits" "$(j '{message:"no tree", parents:[]}')"
  wr 422 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{tree:$t, parents:[]}')"
  # a signature that isn't one is stored as given (147)
  wr 201 admin POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"a bad signature", tree:$t, parents:[], signature:"-----BEGIN PGP SIGNATURE-----\n\nbogus\n-----END PGP SIGNATURE-----"}')"
  wr 404,403 charlie POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"by charlie", tree:$t, parents:[]}')"
  wr 401 anon POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"by anon", tree:$t, parents:[]}')"

  note "[$tag] commits: read the git database commit, and verification"
  for p in admin bravo charlie anon; do rd 200 $p GET "/repos/$R/git/commits/$C1"; done
  rd 200 admin GET "/repos/$R/git/commits/$C2"
  rd 200 admin GET "/repos/$R/git/commits/$C3"
  rd 200 admin GET "/repos/$R/git/commits/$C4"
  rd 404 admin GET "/repos/$R/git/commits/$UNKNOWN"
  rd 404,422 admin GET "/repos/$R/git/commits/$T1"
  rd 404,422 admin GET "/repos/$R/git/commits/main"
  rd 200,404,422 admin GET "/repos/$R/git/commits/${C1:0:7}"
  rd 200,404 admin GET "/repos/$R/commits/$C1"
  rd 200,404 admin GET "/repos/$R/commits/$C2"

  note "[$tag] refs: create"
  wr 201 bravo POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/api-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/api-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 201 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/tags/light-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 201 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/feature/nested-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 201,422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/feature" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 201,422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/notes/n-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 201,422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/custom/c-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 201,422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/to-a-blob-$tag" --arg s "$B1" '{ref:$r, sha:$s}')"
  wr 201,422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/to-a-tree-$tag" --arg s "$T1" '{ref:$r, sha:$s}')"
  wr 422 admin POST "/repos/$R/git/refs" "$(j --arg r "heads/no-prefix-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/bad name" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/bad..name" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/unknown-$tag" --arg s "$UNKNOWN" '{ref:$r, sha:$s}')"
  wr 422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/short-$tag" '{ref:$r, sha:"abc"}')"
  wr 422 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/nosha-$tag" '{ref:$r}')"
  wr 422 admin POST "/repos/$R/git/refs" "$(j --arg s "$C1" '{sha:$s}')"
  wr 404,403 charlie POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/by-charlie-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"
  wr 401 anon POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/by-anon-$tag" --arg s "$C1" '{ref:$r, sha:$s}')"

  note "[$tag] refs: read what was made"
  rd 200 admin GET "/repos/$R/git/ref/heads/api-$tag"
  rd 200 admin GET "/repos/$R/git/ref/tags/light-$tag"
  rd 200 admin GET "/repos/$R/git/ref/heads/feature/nested-$tag"
  rd 200,404 admin GET "/repos/$R/git/ref/heads/feature"
  rd 200 admin GET "/repos/$R/git/matching-refs/heads"
  rd 200 admin GET "/repos/$R/git/matching-refs/heads/feature"
  rd 200 admin GET "/repos/$R/git/matching-refs/heads/api"
  rd 200 admin GET "/repos/$R/git/matching-refs/tags"
  rd 200 admin GET "/repos/$R/git/matching-refs/notes"
  rd 200 admin GET "/repos/$R/git/matching-refs/heads?per_page=2"
  rd 200 anon GET "/repos/$R/git/ref/tags/light-$tag"

  note "[$tag] refs: update (fast-forward, non-fast-forward, force) and refusals"
  wr 200 bravo PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$C2" '{sha:$s}')"
  rd 200 admin GET "/repos/$R/git/ref/heads/api-$tag"
  wr 200 admin PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$C2" '{sha:$s}')"
  wr 422 admin PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$C3" '{sha:$s}')"
  wr 422 admin PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$C3" '{sha:$s, force:false}')"
  rd 200 admin GET "/repos/$R/git/ref/heads/api-$tag"
  wr 200 admin PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$C3" '{sha:$s, force:true}')"
  rd 200 admin GET "/repos/$R/git/ref/heads/api-$tag"
  wr 200 admin PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$C2" '{sha:$s, force:true}')"
  wr 422 admin PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$UNKNOWN" '{sha:$s, force:true}')"
  wr 422 admin PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$B1" '{sha:$s, force:true}')"
  wr 422 admin PATCH "/repos/$R/git/refs/heads/api-$tag" '{"force":true}'
  wr 422 admin PATCH "/repos/$R/git/refs/heads/api-$tag" '{"sha":"abc","force":true}'
  wr 422,404 admin PATCH "/repos/$R/git/refs/heads/no-such-$tag" "$(j --arg s "$C2" '{sha:$s, force:true}')"
  wr 404,403 charlie PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$C1" '{sha:$s, force:true}')"
  wr 401 anon PATCH "/repos/$R/git/refs/heads/api-$tag" "$(j --arg s "$C1" '{sha:$s, force:true}')"
  wr 200,422 admin PATCH "/repos/$R/git/refs/tags/light-$tag" "$(j --arg s "$C2" '{sha:$s, force:true}')"
  wr 200,422 admin PATCH "/repos/$R/git/refs/heads/main" "$(j --arg s "$C3" '{sha:$s}')"

  note "[$tag] tags: create annotated tag objects, refusals"
  wr 201 bravo POST "/repos/$R/git/tags" "$(j --arg t "v1-$tag" --arg o "$C1" '{tag:$t, message:"Release one\n", object:$o, type:"commit", tagger:{name:"Tagger Name", email:"tagger@example.com", date:"2022-03-04T05:06:07Z"}}')"
  TG1=$(sha)
  wr 201 admin POST "/repos/$R/git/tags" "$(j --arg t "v2-$tag" --arg o "$C2" '{tag:$t, message:"Release two, default tagger", object:$o, type:"commit"}')"
  TG2=$(sha)
  wr 201,422 admin POST "/repos/$R/git/tags" "$(j --arg t "blob-tag-$tag" --arg o "$B1" '{tag:$t, message:"Tags a blob", object:$o, type:"blob"}')"
  wr 201,422 admin POST "/repos/$R/git/tags" "$(j --arg t "tree-tag-$tag" --arg o "$T1" '{tag:$t, message:"Tags a tree", object:$o, type:"tree"}')"
  wr 201,422 admin POST "/repos/$R/git/tags" "$(j --arg t "tag-of-tag-$tag" --arg o "$TG1" '{tag:$t, message:"Tags a tag", object:$o, type:"tag"}')"
  TG3=$(sha)
  wr 201,422 admin POST "/repos/$R/git/tags" "$(j --arg t "bad name $tag" --arg o "$C1" '{tag:$t, message:"A tag name with a space", object:$o, type:"commit"}')"
  # a type that isn't the object's, or isn't a type, is stored as given (216, 218)
  wr 201 admin POST "/repos/$R/git/tags" "$(j --arg t "mismatch-$tag" --arg o "$C1" '{tag:$t, message:"wrong type", object:$o, type:"tree"}')"
  wr 422 admin POST "/repos/$R/git/tags" "$(j --arg t "unknown-$tag" --arg o "$UNKNOWN" '{tag:$t, message:"unknown object", object:$o, type:"commit"}')"
  wr 201 admin POST "/repos/$R/git/tags" "$(j --arg t "badtype-$tag" --arg o "$C1" '{tag:$t, message:"bad type", object:$o, type:"foo"}')"
  wr 422 admin POST "/repos/$R/git/tags" "$(j --arg t "nomsg-$tag" --arg o "$C1" '{tag:$t, object:$o, type:"commit"}')"
  wr 422 admin POST "/repos/$R/git/tags" "$(j --arg o "$C1" '{message:"no tag name", object:$o, type:"commit"}')"
  wr 422 admin POST "/repos/$R/git/tags" "$(j --arg t "badtagger-$tag" --arg o "$C1" '{tag:$t, message:"bad date", object:$o, type:"commit", tagger:{name:"T", email:"t@example.com", date:"soon"}}')"
  wr 404,403 charlie POST "/repos/$R/git/tags" "$(j --arg t "by-charlie-$tag" --arg o "$C1" '{tag:$t, message:"c", object:$o, type:"commit"}')"
  wr 401 anon POST "/repos/$R/git/tags" "$(j --arg t "by-anon-$tag" --arg o "$C1" '{tag:$t, message:"a", object:$o, type:"commit"}')"

  note "[$tag] tags: read, and the refs that name them"
  for p in admin bravo charlie anon; do rd 200 $p GET "/repos/$R/git/tags/$TG1"; done
  rd 200 admin GET "/repos/$R/git/tags/$TG2"
  rd 200,404 admin GET "/repos/$R/git/tags/$TG3"
  rd 404 admin GET "/repos/$R/git/tags/$UNKNOWN"
  rd 404,422 admin GET "/repos/$R/git/tags/$C1"
  rd 404,422 admin GET "/repos/$R/git/tags/v1-$tag"
  wr 201 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/tags/v1-$tag" --arg s "$TG1" '{ref:$r, sha:$s}')"
  wr 201 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/tags/v2-$tag" --arg s "$TG2" '{ref:$r, sha:$s}')"
  rd 200 admin GET "/repos/$R/git/ref/tags/v1-$tag"
  rd 200 admin GET "/repos/$R/git/matching-refs/tags/v"
  rd 200 anon GET "/repos/$R/git/ref/tags/v1-$tag"
  rd 200 admin GET "/repos/$R/tags"
  rd 200 anon GET "/repos/$R/tags?per_page=1"
  rd 200 admin GET "/repos/$R/commits/v1-$tag"
  rd 200 admin GET "/repos/$R/git/commits/$C1"

  note "[$tag] refs: delete"
  wr 204 bravo DELETE "/repos/$R/git/refs/heads/feature/nested-$tag"
  wr 422 admin DELETE "/repos/$R/git/refs/heads/feature/nested-$tag"
  rd 404 admin GET "/repos/$R/git/ref/heads/feature/nested-$tag"
  wr 204 admin DELETE "/repos/$R/git/refs/tags/light-$tag"
  wr 204,422 admin DELETE "/repos/$R/git/refs/notes/n-$tag"
  wr 204,422 admin DELETE "/repos/$R/git/refs/custom/c-$tag"
  wr 422,404 admin DELETE "/repos/$R/git/refs/heads/no-such-$tag"
  wr 404,403 charlie DELETE "/repos/$R/git/refs/heads/api-$tag"
  wr 401 anon DELETE "/repos/$R/git/refs/heads/api-$tag"
  wr 204 admin DELETE "/repos/$R/git/refs/tags/v2-$tag"
  rd 200 admin GET "/repos/$R/git/matching-refs/heads"

  note "[$tag] a protected branch: the refusals (protection is set up here and removed after)"
  wr 201 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/prot-$tag" --arg s "$BASE" '{ref:$r, sha:$s}')"
  wr 200 admin PUT "/repos/$R/branches/prot-$tag/protection" '{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null,"allow_force_pushes":false,"allow_deletions":false}'
  rd 200 admin GET "/repos/$R/branches/prot-$tag"
  rd 200 anon GET "/repos/$R/branches/prot-$tag"
  rd 200 bravo GET "/repos/$R/branches?protected=true"
  wr 422,403 bravo PATCH "/repos/$R/git/refs/heads/prot-$tag" "$(j --arg s "$C1" '{sha:$s}')"
  wr 422,403 admin PATCH "/repos/$R/git/refs/heads/prot-$tag" "$(j --arg s "$C1" '{sha:$s}')"
  wr 422,403 admin PATCH "/repos/$R/git/refs/heads/prot-$tag" "$(j --arg s "$C3" '{sha:$s, force:true}')"
  wr 422,403 admin DELETE "/repos/$R/git/refs/heads/prot-$tag"
  wr 409,422,403 bravo PUT "/repos/$R/contents/protected-$tag.txt" "$(j --arg c "$(b64 'refused by protection')" --arg b "prot-$tag" '{message:"Commit to a protected branch", content:$c, branch:$b}')"
  wr 200 admin PUT "/repos/$R/branches/prot-$tag/protection" '{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null,"allow_force_pushes":false,"allow_deletions":false}'
  wr 409,422,403,201 admin PUT "/repos/$R/contents/protected-$tag.txt" "$(j --arg c "$(b64 'owner bypasses without enforce_admins')" --arg b "prot-$tag" '{message:"Admin commit to a protected branch", content:$c, branch:$b}')"
  wr 204 admin DELETE "/repos/$R/branches/prot-$tag/protection"
  wr 204 admin DELETE "/repos/$R/git/refs/heads/prot-$tag"

  note "[$tag] contents: write commits (signed by the web flow), reads, conflicts"
  wr 201 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/contents-$tag" --arg s "$BASE" '{ref:$r, sha:$s}')"
  wr 201 bravo PUT "/repos/$R/contents/docs/new-$tag.md" "$(j --arg c "$(b64 "# New file [$tag]
")" --arg b "contents-$tag" '{message:"Add a file by the contents API", content:$c, branch:$b}')"
  FS=$(last -r '.content.sha // ""')
  K1=$(last -r '.commit.sha // ""')
  rd 200 admin GET "/repos/$R/git/commits/$K1"
  rd 200 anon GET "/repos/$R/git/commits/$K1"
  rd 200 admin GET "/repos/$R/commits/$K1"
  wr 200 admin PUT "/repos/$R/contents/docs/new-$tag.md" "$(j --arg c "$(b64 "# New file, edited [$tag]
")" --arg b "contents-$tag" --arg s "$FS" '{message:"Edit it", content:$c, branch:$b, sha:$s, committer:{name:"Custom Committer", email:"cc@example.com", date:"2021-05-06T07:08:09Z"}, author:{name:"Custom Author", email:"ca@example.com", date:"2019-01-02T03:04:05Z"}}')"
  K2=$(last -r '.commit.sha // ""')
  FS2=$(last -r '.content.sha // ""')
  rd 200 admin GET "/repos/$R/git/commits/$K2"
  wr 409,422 admin PUT "/repos/$R/contents/docs/new-$tag.md" "$(j --arg c "$(b64 'stale')" --arg b "contents-$tag" --arg s "$FS" '{message:"Stale sha", content:$c, branch:$b, sha:$s}')"
  wr 422 admin PUT "/repos/$R/contents/docs/new-$tag.md" "$(j --arg c "$(b64 'no sha')" --arg b "contents-$tag" '{message:"No sha for an existing file", content:$c, branch:$b}')"
  wr 422 admin PUT "/repos/$R/contents/docs/bad-$tag.md" "$(j --arg b "contents-$tag" '{message:"No content", branch:$b}')"
  wr 422 admin PUT "/repos/$R/contents/docs/bad-$tag.md" "$(j --arg b "contents-$tag" '{content:"eA==", branch:$b}')"
  wr 404,422 admin PUT "/repos/$R/contents/docs/bad-$tag.md" "$(j '{message:"No such branch", content:"eA==", branch:"no-such-branch"}')"
  wr 404,403 charlie PUT "/repos/$R/contents/docs/by-charlie-$tag.md" "$(j --arg b "contents-$tag" '{message:"c", content:"eA==", branch:$b}')"
  wr 401 anon PUT "/repos/$R/contents/docs/by-anon-$tag.md" "$(j --arg b "contents-$tag" '{message:"a", content:"eA==", branch:$b}')"
  rd 200 admin GET "/repos/$R/contents/README.md"
  rd 200 anon GET "/repos/$R/contents/README.md"
  rd 200 admin GET "/repos/$R/contents/docs?ref=contents-$tag"
  rd 200 admin GET "/repos/$R/contents/docs/new-$tag.md?ref=contents-$tag"
  rd 200 admin GET "/repos/$R/contents/docs/new-$tag.md?ref=$K1"
  rd 200 admin GET "/repos/$R/contents/"
  rd 200 admin GET "/repos/$R/contents?ref=contents-$tag"
  rd 404 admin GET "/repos/$R/contents/no-such-file.md"
  rd 404 admin GET "/repos/$R/contents/README.md?ref=no-such-ref"
  ACCEPT=application/vnd.github.raw+json rd 200 admin GET "/repos/$R/contents/README.md"
  ACCEPT=application/vnd.github.object+json rd 200 admin GET "/repos/$R/contents/docs?ref=contents-$tag"
  rd 200 admin GET "/repos/$R/readme"
  rd 200 admin GET "/repos/$R/readme?ref=contents-$tag"
  rd 200,404 admin GET "/repos/$R/readme/docs"
  rd 302 admin GET "/repos/$R/tarball/main"
  rd 302 admin GET "/repos/$R/zipball/main"
  rd 302,404 anon GET "/repos/$R/tarball"
  # an empty sha is a 409 (292, which sent one by mistake and so deleted nothing)
  wr 409 admin DELETE "/repos/$R/contents/docs/new-$tag.md" "$(j --arg b "contents-$tag" '{message:"Delete it, with an empty sha", sha:"", branch:$b}')"
  wr 200 admin DELETE "/repos/$R/contents/docs/new-$tag.md" "$(j --arg b "contents-$tag" --arg s "$FS2" '{message:"Delete it", sha:$s, branch:$b}')"
  rd 404 admin GET "/repos/$R/contents/docs/new-$tag.md?ref=contents-$tag"
  wr 404,409,422 admin DELETE "/repos/$R/contents/docs/new-$tag.md" "$(j --arg b "contents-$tag" '{message:"Delete it again", sha:"0123456789abcdef0123456789abcdef01234567", branch:$b}')"
  wr 404,409,422 admin DELETE "/repos/$R/contents/README.md" "$(j --arg b "contents-$tag" '{message:"Wrong sha", sha:"0123456789abcdef0123456789abcdef01234567", branch:$b}')"
  wr 404,403 charlie DELETE "/repos/$R/contents/README.md" "$(j --arg b "contents-$tag" --arg s "$README_SHA" '{message:"c", sha:$s, branch:$b}')"

  note "[$tag] branches and commits"
  rd 200 admin GET "/repos/$R/branches"
  rd 200 anon GET "/repos/$R/branches?per_page=2"
  rd 200 admin GET "/repos/$R/branches?per_page=2&page=2"
  rd 200 admin GET "/repos/$R/branches/main"
  rd 200 charlie GET "/repos/$R/branches/contents-$tag"
  rd 404 admin GET "/repos/$R/branches/no-such-branch"
  rd 200 admin GET "/repos/$R/commits"
  rd 200 anon GET "/repos/$R/commits?per_page=2"
  rd 200 admin GET "/repos/$R/commits?sha=contents-$tag&per_page=3"
  rd 200 admin GET "/repos/$R/commits?path=README.md"
  rd 200 admin GET "/repos/$R/commits?author=ghtwin-bravo"
  rd 200 admin GET "/repos/$R/commits?since=2030-01-01T00:00:00Z"
  rd 200 admin GET "/repos/$R/commits?until=2000-01-01T00:00:00Z"
  rd 200,404,409 admin GET "/repos/$R/commits?sha=$C2"
  rd 200 admin GET "/repos/$R/commits/main"
  rd 200 admin GET "/repos/$R/commits/heads/contents-$tag"
  rd 200 charlie GET "/repos/$R/commits/$BASE"
  rd 404,422 admin GET "/repos/$R/commits/no-such-ref"
  rd 200 admin GET "/repos/$R/commits/$BASE/branches-where-head"
  rd 200 admin GET "/repos/$R/commits/$K1/branches-where-head"
  rd 200,422,404 admin GET "/repos/$R/commits/$UNKNOWN/branches-where-head"
  rd 200 admin GET "/repos/$R/compare/main...contents-$tag"
  rd 200 anon GET "/repos/$R/compare/main...contents-$tag?per_page=1"
  rd 200 admin GET "/repos/$R/compare/contents-$tag...main"
  rd 404 admin GET "/repos/$R/compare/main..contents-$tag" # two dots (319)
  rd 200 admin GET "/repos/$R/compare/main...main"
  rd 200,404 admin GET "/repos/$R/compare/$BASE...$K2"
  rd 404 admin GET "/repos/$R/compare/main...no-such-branch"
  rd 404 admin GET "/repos/$R/compare/main"
  rd 200 admin GET "/repos/$R/hash-algorithm"
  rd 200 anon GET "/repos/$R/hash-algorithm"
  rd 200,202,204 admin GET "/repos/$R/contributors"
  rd 200 admin GET "/search/commits?q=repo:$R+API"
  wr 201 admin POST "/repos/$R/git/refs" "$(j --arg r "refs/heads/ren-$tag" --arg s "$C2" '{ref:$r, sha:$s}')"
  wr 404,403 charlie POST "/repos/$R/branches/ren-$tag/rename" '{"new_name":"renamed-by-charlie"}'
  wr 201 admin POST "/repos/$R/branches/ren-$tag/rename" "$(j --arg n "renamed-$tag" '{new_name:$n}')"
  # the old name redirects, once GitHub has caught up (330: still the branch; 657: the 301)
  rd 200,301 admin GET "/repos/$R/branches/ren-$tag"
  rd 200 admin GET "/repos/$R/git/ref/heads/renamed-$tag"
  wr 404 admin POST "/repos/$R/branches/no-such-$tag/rename" '{"new_name":"whatever"}'
  wr 201,204,409 admin POST "/repos/$R/merges" "$(j --arg b "contents-$tag" '{base:$b, head:"main", commit_message:"Merge main in"}')"
  wr 204 admin POST "/repos/$R/merges" "$(j --arg b "contents-$tag" '{base:$b, head:"main"}')"
  wr 404 admin POST "/repos/$R/merges" "$(j --arg b "contents-$tag" '{base:$b, head:"no-such-head"}')"
  wr 404,403 charlie POST "/repos/$R/merges" "$(j --arg b "contents-$tag" '{base:$b, head:"main"}')"
  wr 201,409 bravo POST "/repos/$R/merges" "$(j --arg b "main" --arg h "renamed-$tag" '{base:$b, head:$h}')"
  wr 204,422 admin DELETE "/repos/$R/git/refs/heads/renamed-$tag"
  wr 204,422 admin DELETE "/repos/$R/git/refs/heads/api-$tag"
  wr 204,422 admin DELETE "/repos/$R/git/refs/heads/contents-$tag"
  wr 204,422 admin DELETE "/repos/$R/git/refs/tags/v1-$tag"
}

pass 2022-11-28 a 12
pass 2026-03-10 b 8

echo "captured $CAPTURE_DIR; $BAD unexpected statuses" >&2
