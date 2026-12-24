#!/usr/bin/env bash
# Capture: page edges and pagination under change (card 020). 101 issue
# comments on one PR, posted in same-second batches, read at the 100 cap on
# both APIs; then a page read, an edit or a delete on the earlier page, and
# the next page read, on REST (page numbers) and GraphQL (cursors).
#
# One PR on sandbox-a by alpha, closed and its branch deleted at the end;
# bravo comments. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BRANCH=capture/edges-$RUN
capture_start "$RUN-edges"

b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
COMMENTS_QUERY='query EdgeComments($owner: String!, $name: String!, $number: Int!, $first: Int!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      comments(first: $first, after: $after) {
        totalCount pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
        nodes { databaseId createdAt updatedAt body }
      }
    }
  }
}'
vars() { jq -nc --arg o ghtwin-lab --arg r sandbox-a "$@"; }
page_vars() { # <first> <after-json>
  vars --argjson n "$PR" --argjson f "$1" --argjson a "$2" '{owner: $o, name: $r, number: $n, first: $f, after: $a}'
}

note "setup: a PR"
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
MAIN_SHA=$(last -r .object.sha)
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$MAIN_SHA" '{ref: $r, sha: $s}')"
expect 201
rest alpha PUT "/repos/$REPO/contents/capture/edges-$RUN.txt" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 edges)" '{message: "Edges file", branch: $b, content: $c}')"
expect 201
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" '{title: "Capture: page edges", head: $h, base: "main"}')"
expect 201
PR=$(last .number)
sleep 2
SINCE=$(date -u +%FT%TZ)

# Ten at a time, well under the secondary limit on content creation (80 a
# minute); each batch shares a second or two, so IDs break the ties.
note "parallel: 101 comments from bravo, in batches of ten"
for i in $(seq 1 101); do
  rest_bg bravo POST "/repos/$REPO/issues/$PR/comments" "$(jq -nc --arg b "Edge comment $i." '{body: $b}')"
  if [ $((i % 10)) = 0 ]; then
    wait
    sleep 8
  fi
done
wait
sleep 3

note "reads: 101 comments at the 100 cap"
rest alpha GET "/repos/$REPO/issues/$PR/comments?per_page=100"
rest alpha GET "/repos/$REPO/issues/$PR/comments?per_page=100&page=2"
gql alpha "$COMMENTS_QUERY" "$(page_vars 100 null)"
after=$(last -c '.data.repository.pullRequest.comments.pageInfo.endCursor')
gql alpha "$COMMENTS_QUERY" "$(page_vars 100 "$after")"
rest alpha GET "/repos/$REPO/pulls/$PR"
gql alpha 'query EdgeCount($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) { pullRequest(number: $number) { updatedAt comments { totalCount } } } }' \
  "$(vars --argjson n "$PR" '{owner: $o, name: $r, number: $n}')"

note "reads: repository comments since the first, sorted by created, both directions"
for dir in asc desc; do
  rest alpha GET "/repos/$REPO/issues/comments?sort=created&direction=$dir&per_page=100&since=$SINCE"
done

note "reads: repository comments sorted by updated, page 1 of 50"
rest alpha GET "/repos/$REPO/issues/comments?sort=updated&direction=asc&per_page=50&since=$SINCE"
EDIT_ID=$(last '.[9].id')
note "edit: bravo edits the tenth comment of page 1, moving it to the end"
rest bravo PATCH "/repos/$REPO/issues/comments/$EDIT_ID" '{"body":"Edge comment 10, edited."}'
expect 200
sleep 2
note "reads: repository comments sorted by updated, pages 2 and 3 of 50, after the edit"
rest alpha GET "/repos/$REPO/issues/comments?sort=updated&direction=asc&per_page=50&page=2&since=$SINCE"
rest alpha GET "/repos/$REPO/issues/comments?sort=updated&direction=asc&per_page=50&page=3&since=$SINCE"

note "reads: the PR's comments, page 1 of 50, on both APIs"
rest alpha GET "/repos/$REPO/issues/$PR/comments?per_page=50"
DELETE_ID=$(last '.[4].id')
gql alpha "$COMMENTS_QUERY" "$(page_vars 50 null)"
after=$(last -c '.data.repository.pullRequest.comments.pageInfo.endCursor')
note "delete: bravo deletes the fifth comment of page 1"
rest bravo DELETE "/repos/$REPO/issues/comments/$DELETE_ID"
expect 204
sleep 2
note "reads: the PR's comments, page 2 of 50 after the delete, by page number and by cursor"
rest alpha GET "/repos/$REPO/issues/$PR/comments?per_page=50&page=2"
gql alpha "$COMMENTS_QUERY" "$(page_vars 50 "$after")"

note "cleanup: close the PR, delete the branch"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
rest alpha DELETE "/repos/$REPO/git/refs/heads/$BRANCH"
expect 204
echo "captured PR $PR into $CAPTURE_DIR"
