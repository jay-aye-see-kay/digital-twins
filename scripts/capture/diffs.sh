#!/usr/bin/env bash
# Capture: what GitHub shows for a pull request's changed files (docs/diffs.md):
# patches and their hunk headings and joins, renames either side of 50%
# similarity and with competing sources, binary files, CRLF, a last line
# without a newline, control characters, an empty file, a long file, and
# patches around the size GitHub stops showing them at; then the diff_hunk of
# review comments.
#
# `diffs.sh diff-lines` does the same for files around GitHub's line cap,
# with no review.
#
# The two trees come from `go run ./cmd/fidelity trees`, which the lab story's
# diffs chapter pushes too. alpha writes them to sandbox-a as two branches of
# one commit each through the Git Data API, opens a pull request between them,
# bravo comments on two lines, and alpha closes it.
# Writes to the test org: blobs, two commits, two branches, a pull request and
# a review. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
. "$here/pr.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
SCENARIO=${1:-diffs} # or diff-lines: added and rewritten files around the line cap
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BASE=capture/$SCENARIO-base-$RUN
HEAD=capture/$SCENARIO-head-$RUN
TREES=$(mktemp -d)
(cd "$here/../.." && go run ./cmd/fidelity trees "$SCENARIO" "$TREES")
capture_start "$RUN-$SCENARIO"

# tree_entries <side> [other-side]: sets ENTRIES to a JSON array of tree
# entries, a blob for each file of <side> and, when <other-side> is given, a
# deletion for each of its files that <side> doesn't have. (Not called in
# $(...): rest keeps state a subshell would lose.)
tree_entries() {
  local side=$1 other=${2:-} path sha entries='[]'
  while IFS= read -r path; do
    rest alpha POST "/repos/$REPO/git/blobs" "$(jq -nc --rawfile c <(base64 <"$TREES/$side/$path" | tr -d '\n') '{content: $c, encoding: "base64"}')"
    expect 201
    sha=$(last -r .sha)
    entries=$(jq -c --arg p "$path" --arg s "$sha" '. + [{path: $p, mode: "100644", type: "blob", sha: $s}]' <<<"$entries")
  done < <(cd "$TREES/$side" && find . -type f | sed 's|^\./||' | LC_ALL=C sort)
  if [ -n "$other" ]; then
    while IFS= read -r path; do
      [ -e "$TREES/$side/$path" ] || entries=$(jq -c --arg p "$path" '. + [{path: $p, mode: "100644", type: "blob", sha: null}]' <<<"$entries")
    done < <(cd "$TREES/$other" && find . -type f | sed 's|^\./||' | LC_ALL=C sort)
  fi
  ENTRIES=$entries
}

# commit <message> <parent> <entries>: a commit of the parent's tree with the
# entries applied; sets COMMIT.
commit() {
  rest alpha GET "/repos/$REPO/git/commits/$2"
  expect 200
  rest alpha POST "/repos/$REPO/git/trees" "$(jq -nc --arg b "$(last -r .tree.sha)" --argjson t "$3" '{base_tree: $b, tree: $t}')"
  expect 201
  rest alpha POST "/repos/$REPO/git/commits" "$(jq -nc --arg m "$1" --arg t "$(last -r .sha)" --arg p "$2" '{message: $m, tree: $t, parents: [$p]}')"
  expect 201
  COMMIT=$(last -r .sha)
}

FILES_QUERY='query Files($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      changedFiles additions deletions
      files(first: 100) { totalCount nodes { path changeType additions deletions } }
    }
  }
}'
THREADS_QUERY='query Threads($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      reviewThreads(first: 10) { nodes { path line diffSide comments(first: 5) { nodes { databaseId path diffHunk line originalLine } } } }
    }
  }
}'
vars() { jq -nc --arg o "${REPO%/*}" --arg r "${REPO#*/}" --argjson n "$PR" '{owner: $o, name: $r, number: $n}'; }

read_files() {
  rest alpha GET "/repos/$REPO/pulls/$PR"
  expect 200
  rest alpha GET "/repos/$REPO/pulls/$PR/files?per_page=100"
  expect 200
  gql alpha "$FILES_QUERY" "$(vars)"
}

note "setup: base branch"
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
MAIN_SHA=$(last -r .object.sha)
tree_entries base
commit "Add the $SCENARIO base" "$MAIN_SHA" "$ENTRIES"
BASE_SHA=$COMMIT
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BASE" --arg s "$BASE_SHA" '{ref: $r, sha: $s}')"
expect 201

note "setup: head branch"
tree_entries head base
commit "Change the $SCENARIO" "$BASE_SHA" "$ENTRIES"
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$HEAD" --arg s "$COMMIT" '{ref: $r, sha: $s}')"
expect 201

pause
note "pr opened"
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$HEAD" --arg b "$BASE" --arg s "$SCENARIO" '{title: ("Capture: " + $s), head: $h, base: $b, body: "Opened by the capture script."}')"
expect 201
PR=$(last .number)
sleep 5
read_files
sleep 10
note "reads: files again"
read_files

if [ "$SCENARIO" = diffs ]; then
pause
note "review comments (bravo)"
rest bravo POST "/repos/$REPO/pulls/$PR/reviews" "$(jq -nc --arg c "$COMMIT" '{commit_id: $c, event: "COMMENT", body: "", comments: [
  {path: "diffs/code.go", line: 21, side: "RIGHT", body: "On the first hunk."},
  {path: "diffs/code.go", line: 49, side: "RIGHT", body: "On the last hunk."},
  {path: "diffs/crlf.txt", line: 4, side: "RIGHT", body: "On a CRLF line."}]}')"
expect 200
sleep 3
rest alpha GET "/repos/$REPO/pulls/$PR/comments"
expect 200
gql alpha "$THREADS_QUERY" "$(vars)"
fi

pause
note "pr closed"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
rm -rf "$TREES"
echo "captured $CAPTURE_DIR (PR #$PR)"
