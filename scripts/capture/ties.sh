#!/usr/bin/env bash
# Capture: same-second ties (domain-pull-requests.md P3, card 015). Bumps
# three PRs in one second, and posts five comments on one PR in one second,
# then reads the orders, cursors and Link headers a sync pages through.
#
# Three PRs on sandbox-a by alpha, closed and their branches deleted at the
# end; bravo comments. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
. "$here/pr.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-ties"

b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
LIST_QUERY='query Ties($owner: String!, $name: String!, $first: Int!, $after: String, $direction: OrderDirection!) {
  repository(owner: $owner, name: $name) {
    pullRequests(first: $first, after: $after, states: OPEN, orderBy: {field: UPDATED_AT, direction: $direction}) {
      totalCount pageInfo { hasNextPage endCursor }
      edges { cursor node { number databaseId createdAt updatedAt } }
    }
  }
}'
COMMENTS_QUERY='query TieComments($owner: String!, $name: String!, $number: Int!, $first: Int!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      updatedAt
      comments(first: $first, after: $after) {
        totalCount pageInfo { hasNextPage endCursor }
        edges { cursor node { databaseId createdAt updatedAt body } }
      }
    }
  }
}'
vars() { jq -nc --arg o ghtwin-lab --arg r sandbox-a "$@"; }

note "setup: three PRs"
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
MAIN_SHA=$(last -r .object.sha)
PRS=()
for i in 1 2 3; do
  branch=capture/ties-$RUN-$i
  rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$branch" --arg s "$MAIN_SHA" '{ref: $r, sha: $s}')"
  expect 201
  rest alpha PUT "/repos/$REPO/contents/capture/ties-$RUN-$i.txt" "$(jq -nc --arg b "$branch" --arg c "$(b64 "tie $i")" '{message: "Tie file", branch: $b, content: $c}')"
  expect 201
  rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$branch" --arg t "Capture: tie $i" '{title: $t, head: $h, base: "main"}')"
  expect 201
  PRS+=("$(last .number)")
done
sleep 3

note "parallel: one comment from bravo on each of the three PRs"
for n in "${PRS[@]}"; do
  rest_bg bravo POST "/repos/$REPO/issues/$n/comments" '{"body":"Same-second bump."}'
done
wait
sleep 2

note "reads: open PRs sorted by updated"
for dir in desc asc; do
  rest alpha GET "/repos/$REPO/pulls?state=open&sort=updated&direction=$dir&per_page=100"
  gql alpha "$LIST_QUERY" "$(vars --argjson f 100 --arg d "${dir^^}" '{owner: $o, name: $r, first: $f, after: null, direction: $d}')"
done
note "reads: the same, one per page"
for page in 1 2 3 4; do
  rest alpha GET "/repos/$REPO/pulls?state=open&sort=updated&direction=desc&per_page=1&page=$page"
done
after=null
for _ in 1 2 3 4; do
  gql alpha "$LIST_QUERY" "$(vars --argjson f 1 --argjson a "$after" '{owner: $o, name: $r, first: $f, after: $a, direction: "DESC"}')"
  after=$(last -c '.data.repository.pullRequests.pageInfo.endCursor')
  [ "$(last '.data.repository.pullRequests.pageInfo.hasNextPage')" = true ] || break
done

note "parallel: five comments from bravo on the first PR"
for i in 1 2 3 4 5; do
  rest_bg bravo POST "/repos/$REPO/issues/${PRS[0]}/comments" "$(jq -nc --arg b "Same-second comment $i." '{body: $b}')"
done
wait
sleep 2

note "reads: the first PR's comments"
rest alpha GET "/repos/$REPO/issues/${PRS[0]}/comments?per_page=100"
gql alpha "$COMMENTS_QUERY" "$(vars --argjson n "${PRS[0]}" --argjson f 100 '{owner: $o, name: $r, number: $n, first: $f, after: null}')"
note "reads: the same, two per page"
for page in 1 2 3 4; do
  rest alpha GET "/repos/$REPO/issues/${PRS[0]}/comments?per_page=2&page=$page"
done
after=null
for _ in 1 2 3 4; do
  gql alpha "$COMMENTS_QUERY" "$(vars --argjson n "${PRS[0]}" --argjson f 2 --argjson a "$after" '{owner: $o, name: $r, number: $n, first: $f, after: $a}')"
  after=$(last -c '.data.repository.pullRequest.comments.pageInfo.endCursor')
  [ "$(last '.data.repository.pullRequest.comments.pageInfo.hasNextPage')" = true ] || break
done
note "reads: repo issue comments since, sorted by updated"
rest alpha GET "/repos/$REPO/issues/comments?sort=updated&direction=asc&per_page=100&since=$(date -u -v-10M +%FT%TZ 2>/dev/null || date -u -d '-10 minutes' +%FT%TZ)"

for n in "${PRS[@]}"; do probe alpha "$REPO" "$n"; done

note "cleanup: close the PRs, delete the branches"
for i in 1 2 3; do
  rest alpha PATCH "/repos/$REPO/pulls/${PRS[$((i - 1))]}" '{"state":"closed"}'
  expect 200
  rest alpha DELETE "/repos/$REPO/git/refs/heads/capture/ties-$RUN-$i"
  expect 204
done
echo "captured PRs ${PRS[*]} into $CAPTURE_DIR"
