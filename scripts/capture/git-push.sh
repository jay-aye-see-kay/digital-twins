#!/usr/bin/env bash
# Capture: git over HTTPS as a persona, and what the API shows after a push
# (card 051, part 1), in a throwaway public repository of its own
# (cap-push-<run>): the smart HTTP advertisements as each caller, `git
# clone`, `git push` (a fast-forward, a new branch with an executable, a
# symlink and a binary, tags, a rejected non-fast-forward, a force, a delete,
# a protected branch, callers without write, no credentials), and after each
# push the REST reads that show it (the repository's `pushed_at`, refs, the
# commits and their dates, tags, the events and activity lists) and one
# GraphQL read.
#
# Credentials. Git gets a persona's token only through a credential helper
# given on the command line, `gh auth git-credential` with that persona's
# GH_CONFIG_DIR, and nothing is stored: the user and system git
# configurations are ignored (GIT_CONFIG_GLOBAL and GIT_CONFIG_SYSTEM point
# at /dev/null, so no keychain helper runs), prompts are off, and any token
# shape in git's output is scrubbed before it is saved. The advertisements
# use curl with the token as Basic's password on stdin, as git sends it.
# In a dry run git talks to the twin (GIT_WEB) with the dry run's token, and
# no gh login is read.
#
# What is saved. REST and GraphQL exchanges are recorded as in the other
# scripts. A git command is saved as a note: the command line (no secrets),
# its exit status and its output, in the order it ran; the replay does not
# send these (the git transport is on another host), so they are the
# evidence for the push hook and for `docs/git.md`'s table of answers.
#
# Viewers: admin (the owner), bravo (a collaborator with write, an org
# member), charlie (the flagged non-member), anon. NOT alpha (an owner until
# the invitation limit clears), and no read-only member or App
# (docs/raw-captures.md#card-051-progress). An EXIT trap deletes the
# repository and the local clones.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-git-push"
O=$CAPTURE_ORG
LOW=$(printf '%s' "$RUN" | tr 'A-Z' 'a-z')
NAME=cap-push-$LOW
R=$O/$NAME
BAD=0
CREATED=0
ANON_LEFT=6

undo() {
  set +e
  if [ "$CREATED" = 1 ]; then
    gh_as admin api -X DELETE "/repos/$R" >/dev/null 2>&1
  fi
  _capture_cleanup
}
trap undo EXIT

want() {
  local w=${1//,/|}
  if { [ "$CAPTURE_STATUS" = 403 ] || [ "$CAPTURE_STATUS" = 429 ]; } && jq -e '(.message // "") | test("rate limit"; "i")' "$CAPTURE_LAST" >/dev/null 2>&1 &&
    [ "$(jq -r .persona "$CAPTURE_FILE")" != anon ]; then
    echo "RATE LIMITED at $CAPTURE_FILE: stopping" >&2
    exit 1
  fi
  case "|$w|" in *"|$CAPTURE_STATUS|"*) return 0 ;; esac
  echo "WARN status $CAPTURE_STATUS (wanted $w) in $CAPTURE_FILE: $(jq -c '.message // .' "$CAPTURE_LAST" 2>/dev/null | cut -c1-160)" >&2
  BAD=$((BAD + 1))
}
rd() { # <want> <persona> GET <path>
  if [ "$2" = anon ]; then
    [ "$ANON_LEFT" -gt 0 ] || return 0
    ANON_LEFT=$((ANON_LEFT - 1))
  fi
  rest "${@:2}"
  want "$1"
}
wr() {
  rest "${@:2}"
  want "$1"
  sleep 1
}
j() { jq -nc "$@"; }

# scrub: remove anything shaped like a token from git's output.
scrub() { sed -E 's/(gh[pousr]_|github_pat_)[A-Za-z0-9_]{16,}/<token>/g; s#(https://)[^/@ ]+@#\1<credentials>@#g'; }

# g <persona> <dir> <git args...>: git as a persona, saved as a note.
LASTOUT=
g() {
  local persona=$1 dir=$2 out rc cmd
  shift 2
  local helper=()
  if [ "$persona" != anon ]; then
    if [ -n "${CAPTURE_TWIN:-}" ]; then
      # A dry run: the dry run's own token, and no gh login read.
      helper=(-c "credential.helper=!f() { echo username=x-access-token; echo password=gho_dry_$persona; }; f")
    else
      helper=(-c "credential.helper=!GH_CONFIG_DIR=$(_gh_dir "$persona") gh auth git-credential")
    fi
  fi
  set +e
  out=$(cd "$dir" && GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null GIT_TERMINAL_PROMPT=0 \
    GIT_AUTHOR_NAME="Pushed Author" GIT_AUTHOR_EMAIL="pushed@example.com" \
    GIT_COMMITTER_NAME="Pushed Committer" GIT_COMMITTER_EMAIL="committer@example.com" \
    GIT_AUTHOR_DATE="${AD:-2019-05-06T07:08:09+00:00}" GIT_COMMITTER_DATE="${CD:-2020-06-07T08:09:10+02:00}" \
    git -c credential.helper= ${helper[@]+"${helper[@]}"} -c init.defaultBranch=main -c protocol.version=2 "$@" 2>&1)
  rc=$?
  set -e
  out=$(printf '%s' "$out" | scrub)
  cmd="git $*"
  note "git as $persona: $cmd (exit $rc)"
  jq --arg cmd "$cmd" --arg persona "$persona" --argjson rc "$rc" --arg out "$out" \
    '. + {command: $cmd, persona: $persona, exit: $rc, output: $out}' "$CAPTURE_FILE" >"$CAPTURE_FILE.tmp" && mv "$CAPTURE_FILE.tmp" "$CAPTURE_FILE"
  LASTOUT=$out
  LASTRC=$rc
  sleep 1
}
# adv <persona|bearer-persona|anon> <service> <repo>: the smart HTTP advertisement, as a note.
adv() {
  local who=$1 svc=$2 repo=$3 persona tok hdr out
  case $who in
  anon) persona=anon ;;
  bearer-*) persona=${who#bearer-} ;;
  *) persona=$who ;;
  esac
  if [ "$who" = anon ] && [ "$ANON_LEFT" -le 0 ]; then return 0; fi
  [ "$who" != anon ] || ANON_LEFT=$((ANON_LEFT - 1))
  local args=(-sS -D "$CAPTURE_TMP/adv.h" -o "$CAPTURE_TMP/adv.b" -K - -H "User-Agent: git/2.54.0" -H "Git-Protocol: version=2")
  if [ "$who" = anon ]; then
    out=$(curl "${args[@]}" "$GIT_WEB/$repo.git/info/refs?service=git-$svc" </dev/null 2>&1 || true)
  else
    _load_token "$persona"
    tok=${_TOKENS[$persona]}
    case $who in
    bearer-*) hdr="Bearer $tok" ;;
    *) hdr="Basic $(printf 'x-access-token:%s' "$tok" | base64 | tr -d '\n')" ;;
    esac
    out=$(printf 'header = "Authorization: %s"\n' "$hdr" | curl "${args[@]}" "$GIT_WEB/$repo.git/info/refs?service=git-$svc" 2>&1 || true)
  fi
  local status
  status=$(head -n1 "$CAPTURE_TMP/adv.h" | tr -d '\r' | cut -d' ' -f2)
  note "advertisement: $who asks $repo for git-$svc: $status"
  jq --arg who "$who" --arg svc "$svc" --arg repo "$repo" --arg status "$status" \
    --rawfile headers "$CAPTURE_TMP/adv.h" --rawfile body "$CAPTURE_TMP/adv.b" \
    '. + {advertisement: {caller: $who, service: $svc, repository: $repo, status: $status,
      headers: ($headers | gsub("\r"; "") | split("\n") | map(select(length > 0)) | map(select(test("^(set-cookie|x-github-request-id)"; "i") | not))),
      body: $body}}' "$CAPTURE_FILE" >"$CAPTURE_FILE.tmp" && mv "$CAPTURE_FILE.tmp" "$CAPTURE_FILE"
  sleep 1
}

api_state() { # <label>: what the API shows now
  note "the API after: $1"
  rd 200 admin GET "/repos/$R"
  rd 200 admin GET "/repos/$R/git/matching-refs/heads"
  rd 200 admin GET "/repos/$R/branches"
  rd 200 admin GET "/repos/$R/commits?per_page=5"
}

note "setup: a public repository, bravo with write"
wr 201 admin POST "/orgs/$O/repos" "$(j --arg n "$NAME" '{name:$n, private:false, auto_init:true, has_wiki:false, description:"Throwaway repository for the git push capture"}')"
CREATED=1
wr 201,204 admin PUT "/repos/$R/collaborators/ghtwin-bravo" '{"permission":"push"}'
rd 200 admin GET "/repos/$R/collaborators/ghtwin-bravo/permission"

note "evidence: the smart HTTP advertisements, as each caller"
adv anon upload-pack "$R"
adv anon receive-pack "$R"
adv bravo upload-pack "$R"
adv bravo receive-pack "$R"
adv admin receive-pack "$R"
adv charlie receive-pack "$R"
adv charlie upload-pack "$R"
adv bearer-admin upload-pack "$R"
adv anon upload-pack "$R-no-such"
adv bravo receive-pack "$R-no-such"

note "evidence: the state before any push"
rd 200 admin GET "/repos/$R"
rd 200 admin GET "/repos/$R/git/matching-refs/heads"
rd 200 anon GET "/repos/$R/commits?per_page=5"

W=$CAPTURE_TMP/clones
mkdir -p "$W"
URL=$GIT_WEB/$R.git
g anon "$W" ls-remote "$URL"
g bravo "$W" ls-remote --symref "$URL"
g bravo "$W" clone "$URL" bravo
BR=$W/bravo
g bravo "$BR" log --format='%H %an <%ae> %aI | %cn <%ce> %cI | %s' --date=iso-strict
g bravo "$BR" cat-file -p HEAD

note "push 1: a fast-forward of main as bravo, with fixed old author and committer dates"
printf '# Pushed\n\nA file pushed with git.\n' >"$BR/pushed.md"
g bravo "$BR" add pushed.md
g bravo "$BR" commit -m "Add a file by push" -m "A body paragraph."
g bravo "$BR" rev-parse HEAD
SHA1=$LASTOUT
g bravo "$BR" push origin main
sleep 2
api_state "after push 1 (main fast-forwarded to $SHA1)"
rd 200 admin GET "/repos/$R/commits/$SHA1"
rd 200 anon GET "/repos/$R/git/commits/$SHA1"
rd 200 admin GET "/repos/$R/git/ref/heads/main"
rd 200 admin GET "/repos/$R/compare/main~1...main"
g bravo "$BR" push origin main
note "the same push again: nothing to do"

note "push 2: a new branch with an executable, a symlink, a binary and a unicode message; tags"
g bravo "$BR" checkout -b feature
mkdir -p "$BR/bin" "$BR/data"
printf '#!/bin/sh\necho pushed\n' >"$BR/bin/run.sh"
chmod 755 "$BR/bin/run.sh"
ln -s pushed.md "$BR/link"
printf '\000\001\002binary\377' >"$BR/data/blob.bin"
awk 'BEGIN { for (i = 0; i < 12000; i++) printf "line %06d of a large text file padded out to be long\n", i }' >"$BR/data/big.txt"
g bravo "$BR" add .
AD=2018-01-02T03:04:05+00:00 CD=2018-01-02T03:04:05+00:00 g bravo "$BR" commit -m "Add odd files: caf$(printf '\303\251')" -m "Second paragraph."
printf 'more\n' >>"$BR/pushed.md"
g bravo "$BR" commit -am "Edit the pushed file"
g bravo "$BR" rev-parse HEAD
SHA2=$LASTOUT
g bravo "$BR" tag light
g bravo "$BR" tag -a v1 -m "Annotated release one"
g bravo "$BR" rev-parse v1
TAGSHA=$LASTOUT
g bravo "$BR" push origin feature
g bravo "$BR" push origin --tags
sleep 2
api_state "after push 2 (feature at $SHA2, tags light and v1)"
rd 200 admin GET "/repos/$R/git/ref/tags/light"
rd 200 admin GET "/repos/$R/git/ref/tags/v1"
rd 200 admin GET "/repos/$R/git/tags/$TAGSHA"
rd 200 admin GET "/repos/$R/tags"
rd 200 admin GET "/repos/$R/git/commits/$SHA2"
rd 200 admin GET "/repos/$R/contents/bin/run.sh?ref=feature"
rd 200 admin GET "/repos/$R/contents/link?ref=feature"
rd 200 admin GET "/repos/$R/git/trees/feature?recursive=1"
gql admin 'query Big($o: String!, $n: String!) { repository(owner: $o, name: $n) { small: object(expression: "feature:pushed.md") { ... on Blob { byteSize isBinary isTruncated text } } big: object(expression: "feature:data/big.txt") { ... on Blob { byteSize isBinary isTruncated } } bin: object(expression: "feature:data/blob.bin") { ... on Blob { byteSize isBinary isTruncated text } } } }' "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
rd 200 admin GET "/repos/$R/compare/main...feature"
rd 200 admin GET "/repos/$R/commits/$SHA2/branches-where-head"

note "push 3: a non-fast-forward as bravo is refused, a force is taken"
g bravo "$BR" checkout main
g bravo "$BR" commit --amend -m "Add a file by push, amended"
g bravo "$BR" rev-parse HEAD
SHA3=$LASTOUT
g bravo "$BR" push origin main
rd 200 admin GET "/repos/$R/git/ref/heads/main"
g bravo "$BR" push --force origin main
sleep 2
rd 200 admin GET "/repos/$R/git/ref/heads/main"
rd 200 admin GET "/repos/$R/git/commits/$SHA3"
rd 200 admin GET "/repos/$R/commits?per_page=5"
rd 200 admin GET "/repos/$R/commits/$SHA1"

note "push 4: delete the branch and a tag by push"
g bravo "$BR" push origin --delete feature
g bravo "$BR" push origin --delete light
sleep 2
rd 404 admin GET "/repos/$R/git/ref/heads/feature"
rd 404 admin GET "/repos/$R/git/ref/tags/light"
rd 200 admin GET "/repos/$R/git/matching-refs/tags"

note "push 5: callers who may not push"
g charlie "$W" clone "$URL" charlie
CH=$W/charlie
printf 'by charlie\n' >"$CH/charlie.md"
g charlie "$CH" add charlie.md
g charlie "$CH" commit -m "Push by charlie"
g charlie "$CH" push origin main
g charlie "$CH" push origin HEAD:refs/heads/charlie-branch
g anon "$W" clone "$URL" anon
AN=$W/anon
printf 'by anon\n' >"$AN/anon.md"
g anon "$AN" add anon.md
g anon "$AN" commit -m "Push by anon"
g anon "$AN" push origin main
g bravo "$BR" push "$GIT_WEB/$R-no-such.git" main
rd 200 admin GET "/repos/$R/git/matching-refs/heads"

note "push 6: a protected branch (protection is set up here and removed after)"
g bravo "$BR" push origin main:refs/heads/prot
wr 200 admin PUT "/repos/$R/branches/prot/protection" '{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null,"allow_force_pushes":false,"allow_deletions":false}'
printf 'to a protected branch\n' >"$BR/prot.md"
g bravo "$BR" add prot.md
g bravo "$BR" commit -m "Push to a protected branch"
g bravo "$BR" push origin main:refs/heads/prot
g bravo "$BR" push --force origin main:refs/heads/prot
g bravo "$BR" push origin --delete prot
g admin "$W" clone "$URL" admin-clone
g admin "$BR" push origin main:refs/heads/prot
sleep 2
rd 200 admin GET "/repos/$R/git/ref/heads/prot"
wr 204 admin DELETE "/repos/$R/branches/prot/protection"
wr 204 admin DELETE "/repos/$R/git/refs/heads/prot"

note "after: what each kind of clone shows, and the history"
rd 200 admin GET "/repos/$R/events?per_page=10"
rd 200 admin GET "/repos/$R/activity?per_page=10"
rd 200 admin GET "/repos/$R/commits?per_page=10"
rd 200 admin GET "/repos/$R/branches"
gql admin 'query Pushed($o: String!, $n: String!) { repository(owner: $o, name: $n) { pushedAt updatedAt createdAt defaultBranchRef { name target { oid ... on Commit { messageHeadline authoredDate committedDate author { name email date } committer { name email date } } } } refs(refPrefix: "refs/", first: 20) { totalCount nodes { name prefix target { oid __typename } } } } }' "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
g anon "$W" clone "$URL" anon-clone
g anon "$W/anon-clone" log --format='%H %an <%ae> %aI | %cn <%ce> %cI | %s' --date=iso-strict --all
g anon "$W" clone --depth 1 "$URL" shallow
g anon "$W/shallow" log --format='%H %s'
g anon "$W" clone --filter=blob:none --no-checkout "$URL" partial
g bravo "$W" ls-remote "$URL"

echo "captured $CAPTURE_DIR; $BAD unexpected statuses" >&2
