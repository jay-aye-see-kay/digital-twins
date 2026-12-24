#!/usr/bin/env bash
# Capture: milestone 3's GraphQL git objects (card 051, part 1), in a
# throwaway public repository of its own (cap-gitq-<run>), with the standing
# private-sandbox for the private reads (no second throwaway: each creation
# counts toward GitHub's content-creation limit): the reads of
# Repository.object (by oid and by expression), Commit, Tree,
# TreeEntry, Blob, Tag, Ref (ref, refs, defaultBranchRef), GitActor, the
# signature types, Comparison and Blame, as each viewer; and the mutations
# createRef, updateRef, updateRefs, deleteRef, createCommitOnBranch and
# mergeBranch, permitted and refused. The repository's history is built over
# REST (the git database and the contents API: commits with old author and
# committer dates, a merge commit, a binary, an executable,
# a symlink, annotated and lightweight tags, a web-flow-signed commit).
# GraphQL has no version header, so this runs once.
#
# Viewers: admin (the owner), bravo (a collaborator with write), charlie (the
# flagged non-member), anon. NOT alpha (an owner until the invitation limit
# clears), and no read-only member or App (docs/raw-captures.md#card-051-progress).
#
# An answer the script did not expect is warned about and kept, except a rate
# limit, which stops the run. An EXIT trap deletes both repositories.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-git-graphql"
O=$CAPTURE_ORG
LOW=$(printf '%s' "$RUN" | tr 'A-Z' 'a-z')
NAME=cap-gitq-$LOW
R=$O/$NAME
P=$O/private-sandbox # standing, private; bravo has push, charlie none
BAD=0
CREATED=()
ANON_LEFT=4

undo() {
  set +e
  local r
  for r in ${CREATED[@]+"${CREATED[@]}"}; do
    gh_as admin api -X DELETE "/repos/$O/$r" >/dev/null 2>&1
  done
  _capture_cleanup
}
trap undo EXIT

limited() {
  [ "$(jq -r .persona "$CAPTURE_FILE")" != anon ] || return 0
  if jq -e '[.. | strings] | any(test("rate limit"; "i"))' "$CAPTURE_LAST" >/dev/null 2>&1 || [ "$CAPTURE_STATUS" = 429 ]; then
    echo "RATE LIMITED at $CAPTURE_FILE: stopping" >&2
    exit 1
  fi
}
# gq <persona> <ok|err> <query> [vars]
gq() {
  if [ "$1" = anon ]; then
    [ "$ANON_LEFT" -gt 0 ] || return 0
    ANON_LEFT=$((ANON_LEFT - 1))
  fi
  gql "$1" "$3" "${4:-}"
  limited
  local has
  has=$(jq -r 'if (.errors // null) then "err" else "ok" end' "$CAPTURE_LAST" 2>/dev/null || echo "?")
  if [ "$has" != "$2" ]; then
    echo "WARN $has (wanted $2, status $CAPTURE_STATUS) in $CAPTURE_FILE: $(jq -c '.errors // .message // .' "$CAPTURE_LAST" 2>/dev/null | cut -c1-200)" >&2
    BAD=$((BAD + 1))
  fi
  sleep 1
}
# gm <persona> <ok|err> <mutation> <selection> <input-json>
gm() {
  local op
  op="$(printf '%s' "${3:0:1}" | tr 'a-z' 'A-Z')${3:1}"
  gq "$1" "$2" "mutation $op(\$i: ${op}Input!) { $3(input: \$i) { $4 } }" "$(jq -nc --argjson i "$5" '{i: $i}')"
}
# rw <want> <persona> <method> <path> [body]: a REST write, paced, warned about.
rw() {
  rest "${@:2}"
  limited
  case "|${1//,/|}|" in *"|$CAPTURE_STATUS|"*) ;; *)
    echo "WARN status $CAPTURE_STATUS (wanted $1) in $CAPTURE_FILE: $(jq -c '.message // .' "$CAPTURE_LAST" | cut -c1-160)" >&2
    BAD=$((BAD + 1))
    ;;
  esac
  sleep 1
}
j() { jq -nc "$@"; }
b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
rid() { last -r "$1 // \"\""; }

note "setup over REST: a public repository, bravo with write (the private reads use the standing private-sandbox: each creation counts toward GitHub's content-creation limit)"
rw 201 admin POST "/orgs/$O/repos" "$(j --arg n "$NAME" '{name:$n, private:false, auto_init:true, has_wiki:false, description:"Throwaway repository for the git GraphQL capture"}')"
CREATED+=("$NAME")
REPO_ID=$(last -r '.node_id')
rw 201,204 admin PUT "/repos/$R/collaborators/ghtwin-bravo" '{"permission":"push"}'
rest admin GET "/repos/$R/git/ref/heads/main"
BASE=$(last -r '.object.sha')
rest admin GET "/repos/$R/git/commits/$BASE"
BASE_TREE=$(last -r '.tree.sha')

note "setup over REST: a history with old dates, a merge, odd files, tags"
rw 201 admin POST "/repos/$R/git/blobs" '{"content":"package main\n\nfunc main() {}\n","encoding":"utf-8"}'
GO=$(last -r .sha)
rw 201 admin POST "/repos/$R/git/blobs" "$(j --arg c "$(printf '\000\001\002binary\377' | base64 | tr -d '\n')" '{content:$c, encoding:"base64"}')"
BIN=$(last -r .sha)
rw 201 admin POST "/repos/$R/git/trees" "$(j --arg bt "$BASE_TREE" --arg g "$GO" --arg b "$BIN" '{base_tree:$bt, tree:[{path:"src/main.go", mode:"100644", type:"blob", sha:$g}, {path:"data/blob.bin", mode:"100644", type:"blob", sha:$b}, {path:"bin/run.sh", mode:"100755", type:"blob", content:"#!/bin/sh\necho hi\n"}, {path:"link", mode:"120000", type:"blob", content:"src/main.go"}]}')"
T1=$(last -r .sha)
rw 201 admin POST "/repos/$R/git/commits" "$(j --arg t "$T1" --arg p "$BASE" '{message:"Add odd files\n\nA body line.\n\nCo-authored-by: Bravo Person <bravo@example.com>\n", tree:$t, parents:[$p], author:{name:"Old Author", email:"old@example.com", date:"2020-01-02T03:04:05Z"}, committer:{name:"Other Committer", email:"committer@example.com", date:"2021-02-03T04:05:06+13:00"}}')"
C1=$(last -r .sha)
rw 201 admin POST "/repos/$R/git/trees" '{"tree":[{"path":"side.txt","mode":"100644","type":"blob","content":"a side branch\n"}]}'
T2=$(last -r .sha)
rw 201 bravo POST "/repos/$R/git/commits" "$(j --arg t "$T2" '{message:"A root commit on a side branch", tree:$t, parents:[]}')"
C2=$(last -r .sha)
rw 201 admin POST "/repos/$R/git/commits" "$(j --arg t "$T1" --arg a "$C1" --arg b "$C2" '{message:"Merge the side branch", tree:$t, parents:[$a, $b]}')"
C3=$(last -r .sha)
rw 201 admin POST "/repos/$R/git/refs" "$(j --arg s "$C1" '{ref:"refs/heads/work", sha:$s}')"
rw 201 admin POST "/repos/$R/git/refs" "$(j --arg s "$C2" '{ref:"refs/heads/side", sha:$s}')"
rw 201 admin POST "/repos/$R/git/refs" "$(j --arg s "$C3" '{ref:"refs/heads/merged", sha:$s}')"
rw 201 admin POST "/repos/$R/git/refs" "$(j --arg s "$C1" '{ref:"refs/tags/light", sha:$s}')"
rw 201 admin POST "/repos/$R/git/tags" "$(j --arg o "$C3" '{tag:"v1", message:"Release one\n", object:$o, type:"commit", tagger:{name:"Tagger Name", email:"tagger@example.com", date:"2022-03-04T05:06:07Z"}}')"
TAG=$(last -r .sha)
rw 201 admin POST "/repos/$R/git/refs" "$(j --arg s "$TAG" '{ref:"refs/tags/v1", sha:$s}')"
rw 201 bravo PUT "/repos/$R/contents/docs/signed.md" "$(j --arg c "$(b64 '# Signed by the web flow
')" '{message:"Add a file by the contents API", content:$c, branch:"work"}')"
WEB=$(last -r '.commit.sha')
rest admin GET "/repos/$P/git/ref/heads/main"
PBASE=$(last -r '.object.sha')

OBJ='__typename id oid abbreviatedOid commitUrl commitResourcePath repository { nameWithOwner }'
ACTOR='name email date avatarUrl user { login }'
COMMIT="... on Commit { messageHeadline messageBody messageBodyHTML messageHeadlineHTML message additions deletions changedFilesIfAvailable
  author { $ACTOR } committer { $ACTOR } authoredDate committedDate authoredByCommitter committedViaWeb
  authors(first: 5) { totalCount nodes { name email user { login } } }
  parents(first: 5) { totalCount nodes { oid } pageInfo { hasNextPage endCursor } }
  tree { oid entries { name } } url resourcePath treeUrl treeResourcePath tarballUrl zipballUrl
  onBehalfOf { login } viewerCanSubscribe viewerSubscription
  signature { __typename isValid state wasSignedByGitHub email payload signature verifiedAt signer { login } ... on GpgSignature { keyId } ... on SshSignature { keyFingerprint } }
  submodules(first: 5) { totalCount nodes { name path gitUrl branch subprojectCommitOid } }
  history(first: 3) { totalCount nodes { oid messageHeadline } pageInfo { hasNextPage endCursor } } }"
TREE="... on Tree { entries { name nameRaw path pathRaw type mode oid size isGenerated lineCount extension language { name } submodule { name } object { __typename oid } } }"
BLOB="... on Blob { byteSize isBinary isTruncated text }"
TAGQ="... on Tag { name message tagger { $ACTOR } target { __typename oid } }"
OBJQ="$OBJ $COMMIT $TREE $BLOB $TAGQ"
REFQ="id name prefix repository { nameWithOwner } target { $OBJ $COMMIT $TAGQ }"

note "reads: Repository.object by oid, as each viewer"
for p in admin bravo charlie anon; do
  gq $p ok "query ObjCommit(\$o: String!, \$n: String!, \$oid: GitObjectID!) { repository(owner: \$o, name: \$n) { object(oid: \$oid) { $OBJQ } } }" "$(j --arg o "$O" --arg n "$NAME" --arg oid "$C1" '{o:$o, n:$n, oid:$oid}')"
done
for oid in "$C3" "$C2" "$WEB" "$BASE" "$TAG" "$T1" "$GO" "$BIN"; do
  gq admin ok "query Obj(\$o: String!, \$n: String!, \$oid: GitObjectID!) { repository(owner: \$o, name: \$n) { object(oid: \$oid) { $OBJQ } } }" "$(j --arg o "$O" --arg n "$NAME" --arg oid "$oid" '{o:$o, n:$n, oid:$oid}')"
done
gq bravo ok "query Obj(\$o: String!, \$n: String!, \$oid: GitObjectID!) { repository(owner: \$o, name: \$n) { object(oid: \$oid) { $OBJQ } } }" "$(j --arg o "$O" --arg n "$NAME" --arg oid "$T1" '{o:$o, n:$n, oid:$oid}')"
gq anon ok "query Obj(\$o: String!, \$n: String!, \$oid: GitObjectID!) { repository(owner: \$o, name: \$n) { object(oid: \$oid) { $OBJQ } } }" "$(j --arg o "$O" --arg n "$NAME" --arg oid "$TAG" '{o:$o, n:$n, oid:$oid}')"
note "reads: an unknown oid, a short oid, a bad oid"
gq admin ok "query Obj(\$o: String!, \$n: String!, \$oid: GitObjectID!) { repository(owner: \$o, name: \$n) { object(oid: \$oid) { $OBJ } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n, oid:"0123456789abcdef0123456789abcdef01234567"}')"
gq admin ok "query Obj(\$o: String!, \$n: String!, \$oid: GitObjectID!) { repository(owner: \$o, name: \$n) { object(oid: \$oid) { $OBJ } } }" "$(j --arg o "$O" --arg n "$NAME" --arg oid "${C1:0:7}" '{o:$o, n:$n, oid:$oid}')"
gq admin err "query Obj(\$o: String!, \$n: String!, \$oid: GitObjectID!) { repository(owner: \$o, name: \$n) { object(oid: \$oid) { $OBJ } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n, oid:"not-an-oid"}')"
gq admin err "query Obj(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { object { oid } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin err "query Obj(\$o: String!, \$n: String!, \$oid: GitObjectID!) { repository(owner: \$o, name: \$n) { object(oid: \$oid, expression: \"main\") { oid } } }" "$(j --arg o "$O" --arg n "$NAME" --arg oid "$C1" '{o:$o, n:$n, oid:$oid}')"

note "reads: Repository.object by expression"
for e in "main" "work" "merged:src/main.go" "main:README.md" "merged:data" "v1" "work~1" "merged^2" "merged^{tree}" "no-such" "$C1:bin/run.sh" "merged:link" "main:no/such/path"; do
  gq admin ok "query Expr(\$o: String!, \$n: String!, \$e: String!) { repository(owner: \$o, name: \$n) { object(expression: \$e) { $OBJQ } } }" "$(j --arg o "$O" --arg n "$NAME" --arg e "$e" '{o:$o, n:$n, e:$e}')"
done
gq anon ok "query Expr(\$o: String!, \$n: String!, \$e: String!) { repository(owner: \$o, name: \$n) { object(expression: \$e) { $OBJQ } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n, e:"main"}')"
gq charlie ok "query Expr(\$o: String!, \$n: String!, \$e: String!) { repository(owner: \$o, name: \$n) { object(expression: \$e) { $OBJQ } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n, e:"merged:src/main.go"}')"
# charlie can't see the private repository: NOT_FOUND
for p in admin bravo charlie; do
  gq $p "$([ $p = charlie ] && echo err || echo ok)" 'query Priv($o: String!, $n: String!, $oid: GitObjectID!) { repository(owner: $o, name: $n) { byOid: object(oid: $oid) { __typename oid } byExpression: object(expression: "main") { __typename oid } } }' "$(j --arg o "$O" --arg n "private-sandbox" --arg oid "$PBASE" '{o:$o, n:$n, oid:$oid}')"
done

note "reads: refs, as each viewer"
for p in admin bravo charlie anon; do
  gq $p ok "query Refs(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { defaultBranchRef { $REFQ } ref(qualifiedName: \"refs/heads/work\") { $REFQ } }}" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
done
gq admin ok "query Refs(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) {
  heads: refs(refPrefix: \"refs/heads/\", first: 10, orderBy: {field: ALPHABETICAL, direction: ASC}) { totalCount nodes { $REFQ } pageInfo { hasNextPage hasPreviousPage startCursor endCursor } edges { cursor } }
  tags: refs(refPrefix: \"refs/tags/\", first: 10) { totalCount nodes { $REFQ } }
  page: refs(refPrefix: \"refs/heads/\", first: 2, orderBy: {field: TAG_COMMIT_DATE, direction: DESC}) { totalCount nodes { name } pageInfo { hasNextPage endCursor } }
  last: refs(refPrefix: \"refs/heads/\", last: 2) { nodes { name } pageInfo { hasPreviousPage startCursor } }
  q: refs(refPrefix: \"refs/heads/\", query: \"s\", first: 10) { totalCount nodes { name } }
  all: refs(refPrefix: \"refs/\", first: 20) { totalCount nodes { name prefix } }
  none: refs(refPrefix: \"refs/nothing/\", first: 5) { totalCount nodes { name } }
  full: ref(qualifiedName: \"heads/work\") { name prefix }
  short: ref(qualifiedName: \"work\") { name prefix }
  tag: ref(qualifiedName: \"refs/tags/v1\") { $REFQ }
  light: ref(qualifiedName: \"refs/tags/light\") { $REFQ }
  none1: ref(qualifiedName: \"refs/heads/no-such\") { name }
}}" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin err "query Refs(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { refs(first: 5) { totalCount } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin err "query Refs(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { refs(refPrefix: \"refs/heads/\", first: 101) { totalCount } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin ok "query Refs(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { refs(refPrefix: \"refs/heads/\", first: 2, after: \"bogus\") { totalCount } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin ok "query Cmp(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { ref(qualifiedName: \"refs/heads/merged\") { compare(headRef: \"main\") { id status aheadBy behindBy baseTarget { oid } headTarget { oid } commits(first: 5) { totalCount authorCount nodes { oid } pageInfo { hasNextPage } edges { cursor } } } } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin ok "query Cmp(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { ref(qualifiedName: \"refs/heads/main\") { compare(headRef: \"merged\") { status aheadBy behindBy commits(first: 5) { totalCount nodes { oid } } } } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin ok "query Blame(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { ref(qualifiedName: \"refs/heads/merged\") { target { ... on Commit { blame(path: \"src/main.go\") { ranges { startingLine endingLine age commit { oid } } } file(path: \"src/main.go\") { name path type mode oid size } } } } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin err "query Blame(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { ref(qualifiedName: \"refs/heads/merged\") { target { ... on Commit { blame(path: \"no/such\") { ranges { startingLine } } } } } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gq admin ok "query Hist(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { ref(qualifiedName: \"refs/heads/merged\") { target { ... on Commit {
  all: history(first: 2) { totalCount nodes { oid } pageInfo { hasNextPage endCursor } edges { cursor node { oid } } }
  path: history(first: 5, path: \"src/main.go\") { totalCount nodes { oid } }
  since: history(first: 5, since: \"2030-01-01T00:00:00Z\") { totalCount nodes { oid } }
  until: history(first: 5, until: \"2020-06-01T00:00:00Z\") { totalCount nodes { oid } }
  author: history(first: 5, author: {emails: [\"old@example.com\"]}) { totalCount nodes { oid } }
  last: history(last: 2) { nodes { oid } }
} } } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"

note "mutations: createRef"
rest admin GET "/repos/$R"
gq admin ok 'query Ids($o: String!, $n: String!) { repository(owner: $o, name: $n) { id } }' "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
RID=$(rid .data.repository.id)
gq charlie ok 'query Ids($o: String!, $n: String!) { repository(owner: $o, name: $n) { id } }' "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"
gm bravo ok createRef "clientMutationId ref { $REFQ }" "$(j --arg r "$RID" --arg s "$C1" '{repositoryId:$r, name:"refs/heads/gql-branch", oid:$s, clientMutationId:"cap-1"}')"
GQL_REF=$(rid .data.createRef.ref.id)
gm admin ok createRef "ref { name prefix target { oid } }" "$(j --arg r "$RID" --arg s "$C1" '{repositoryId:$r, name:"refs/tags/gql-light", oid:$s}')"
gm admin err createRef "ref { name }" "$(j --arg r "$RID" --arg s "$C1" '{repositoryId:$r, name:"refs/heads/gql-branch", oid:$s}')"
gm admin err createRef "ref { name }" "$(j --arg r "$RID" --arg s "$C1" '{repositoryId:$r, name:"heads/no-prefix", oid:$s}')"
gm admin err createRef "ref { name }" "$(j --arg r "$RID" '{repositoryId:$r, name:"refs/heads/unknown", oid:"0123456789abcdef0123456789abcdef01234567"}')"
gm admin err createRef "ref { name }" "$(j --arg r "$RID" --arg s "$T1" '{repositoryId:$r, name:"refs/heads/to-a-tree", oid:$s}')"
gm admin err createRef "ref { name }" "$(j --arg s "$C1" '{repositoryId:"R_nope", name:"refs/heads/x", oid:$s}')"
gm charlie err createRef "ref { name }" "$(j --arg r "$RID" --arg s "$C1" '{repositoryId:$r, name:"refs/heads/by-charlie", oid:$s}')"

note "mutations: updateRef, updateRefs"
gm bravo ok updateRef "ref { name target { oid } }" "$(j --arg r "$GQL_REF" --arg s "$C3" '{refId:$r, oid:$s}')"
gm admin err updateRef "ref { name }" "$(j --arg r "$GQL_REF" --arg s "$C2" '{refId:$r, oid:$s}')"
gm admin ok updateRef "ref { name target { oid } }" "$(j --arg r "$GQL_REF" --arg s "$C2" '{refId:$r, oid:$s, force:true}')"
gm admin err updateRef "ref { name }" "$(j --arg r "$GQL_REF" '{refId:$r, oid:"0123456789abcdef0123456789abcdef01234567", force:true}')"
gm admin err updateRef "ref { name }" "$(j --arg s "$C1" '{refId:"REF_nope", oid:$s, force:true}')"
gm charlie err updateRef "ref { name }" "$(j --arg r "$GQL_REF" --arg s "$C1" '{refId:$r, oid:$s, force:true}')"
gm admin ok updateRefs "clientMutationId" "$(j --arg r "$RID" --arg a "$C2" --arg b "$C1" '{repositoryId:$r, refUpdates:[{name:"refs/heads/gql-branch", beforeOid:$a, afterOid:$b, force:true}]}')"
gm admin err updateRefs "clientMutationId" "$(j --arg r "$RID" --arg a "$C3" --arg b "$C1" '{repositoryId:$r, refUpdates:[{name:"refs/heads/gql-branch", beforeOid:$a, afterOid:$b, force:true}]}')"
# a name of its own: if this makes the branch, the later steps' "no-such" is still no branch
gm admin err updateRefs "clientMutationId" "$(j --arg r "$RID" --arg b "$C1" '{repositoryId:$r, refUpdates:[{name:"refs/heads/not-yet", afterOid:$b}]}')"
gm charlie err updateRefs "clientMutationId" "$(j --arg r "$RID" --arg b "$C1" '{repositoryId:$r, refUpdates:[{name:"refs/heads/gql-branch", afterOid:$b, force:true}]}')"

note "mutations: createCommitOnBranch (signed by GitHub), mergeBranch"
gm bravo ok createCommitOnBranch "clientMutationId commit { oid messageHeadline messageBody author { $ACTOR } committer { $ACTOR } committedViaWeb signature { __typename isValid state wasSignedByGitHub email signer { login } } parents(first: 3) { nodes { oid } } tree { oid } } ref { name target { oid } }" "$(j --arg o "$WEB" --arg nwo "$R" --arg c "$(b64 'made by createCommitOnBranch
')" '{branch:{repositoryNameWithOwner:$nwo, branchName:"work"}, message:{headline:"Commit by GraphQL", body:"With a body."}, expectedHeadOid:$o, fileChanges:{additions:[{path:"docs/gql.md", contents:$c}], deletions:[{path:"link"}]}, clientMutationId:"cap-2"}')"
NEW=$(rid .data.createCommitOnBranch.commit.oid)
gm admin err createCommitOnBranch "commit { oid }" "$(j --arg o "$WEB" --arg nwo "$R" '{branch:{repositoryNameWithOwner:$nwo, branchName:"work"}, message:{headline:"Stale head"}, expectedHeadOid:$o, fileChanges:{additions:[{path:"x.md", contents:"eA=="}]}}')"
gm admin err createCommitOnBranch "commit { oid }" "$(j --arg o "${NEW:-$WEB}" --arg nwo "$R" '{branch:{repositoryNameWithOwner:$nwo, branchName:"no-such"}, message:{headline:"No branch"}, expectedHeadOid:$o, fileChanges:{additions:[{path:"x.md", contents:"eA=="}]}}')"
gm admin err createCommitOnBranch "commit { oid }" "$(j --arg o "${NEW:-$WEB}" --arg nwo "$R" '{branch:{repositoryNameWithOwner:$nwo, branchName:"work"}, message:{headline:"Delete a missing file"}, expectedHeadOid:$o, fileChanges:{deletions:[{path:"no/such/file"}]}}')"
gm charlie err createCommitOnBranch "commit { oid }" "$(j --arg o "${NEW:-$WEB}" --arg nwo "$R" '{branch:{repositoryNameWithOwner:$nwo, branchName:"work"}, message:{headline:"By charlie"}, expectedHeadOid:$o, fileChanges:{additions:[{path:"x.md", contents:"eA=="}]}}')"
gm admin ok mergeBranch "mergeCommit { oid messageHeadline parents(first: 3) { totalCount } signature { __typename state wasSignedByGitHub } }" "$(j --arg r "$RID" '{repositoryId:$r, base:"side", head:"work", commitMessage:"Merge work into side", authorEmail:"admin@example.com"}')"
gm admin err mergeBranch "mergeCommit { oid }" "$(j --arg r "$RID" '{repositoryId:$r, base:"side", head:"no-such"}')"
gm admin err mergeBranch "mergeCommit { oid }" "$(j --arg r "$RID" '{repositoryId:$r, base:"side", head:"work"}')"
gm charlie err mergeBranch "mergeCommit { oid }" "$(j --arg r "$RID" '{repositoryId:$r, base:"side", head:"work"}')"

note "mutations: deleteRef"
gm charlie err deleteRef "clientMutationId" "$(j --arg r "$GQL_REF" '{refId:$r}')"
gm bravo ok deleteRef "clientMutationId" "$(j --arg r "$GQL_REF" '{refId:$r, clientMutationId:"cap-3"}')"
gm admin err deleteRef "clientMutationId" "$(j --arg r "$GQL_REF" '{refId:$r}')"
gm admin err deleteRef "clientMutationId" '{"refId":"REF_nope"}'
gq admin ok "query After(\$o: String!, \$n: String!) { repository(owner: \$o, name: \$n) { refs(refPrefix: \"refs/\", first: 30) { totalCount nodes { name prefix target { oid } } } } }" "$(j --arg o "$O" --arg n "$NAME" '{o:$o, n:$n}')"

echo "captured $CAPTURE_DIR; $BAD unexpected answers" >&2
