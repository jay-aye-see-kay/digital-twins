#!/usr/bin/env bash
# Capture: merging under a review rule, and mergeable after the base moves
# (backlog: merge-review-gate, more-consistency-toggles P8, test-merge-commits).
#
# One PR on sandbox-b by alpha, with main protected (one approval) for the
# run. bravo (write, not admin) tries to merge before approval; admin moves
# main without and then with a conflict, while both APIs are polled; the merge
# refusals are recorded at each stage. The PR is closed, the protection
# removed and the branch deleted at the end. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
. "$here/pr.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO_B
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BRANCH=capture/merge-$RUN
FILE=capture/merge-$RUN.txt
capture_start "$RUN-merge-gate"

b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
MQ='query Merge($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) { pullRequest(number: $number) {
    number updatedAt mergeable mergeStateStatus reviewDecision headRefOid baseRefOid potentialMergeCommit { oid } } } }'
poll() { # <n>: n quick reads of mergeability on both APIs
  local i
  for ((i = 0; i < $1; i++)); do
    rest alpha GET "/repos/$REPO/pulls/$PR"
    gql alpha "$MQ" "$(jq -nc --argjson n "$PR" '{owner: "ghtwin-lab", name: "sandbox-b", number: $n}')"
  done
}
merge() { # <persona> [json-body]
  rest "$1" PUT "/repos/$REPO/pulls/$PR/merge" "${2:-{\}}"
}
put_main() { # <path> <content>: admin commits to main
  rest admin GET "/repos/$REPO/contents/$1?ref=main"
  local sha=""
  [ "$CAPTURE_STATUS" != 200 ] || sha=$(last -r .sha)
  rest admin PUT "/repos/$REPO/contents/$1" "$(jq -nc --arg c "$(b64 "$2")" --arg s "$sha" '{message: "Move main", branch: "main", content: $c} + (if $s == "" then {} else {sha: $s} end)')"
  expect 200 201
}

note "setup: protect main, one approval"
rest admin PUT "/repos/$REPO/branches/main/protection" '{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":{"dismiss_stale_reviews":false,"required_approving_review_count":1},"restrictions":null}'
expect 200
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$(last -r .object.sha)" '{ref: $r, sha: $s}')"
expect 201
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 $'one\ntwo\nthree\n')" '{message: "Add the merge file", branch: $b, content: $c}')"
expect 201

note "pr opened; poll mergeable from the start"
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" '{title: "Capture: merge gate", head: $h, base: "main"}')"
expect 201
PR=$(last .number)
poll 12
sleep 3
poll 2

note "merge refused: bravo, no approval"
merge bravo
note "merge refused: alpha (author), no approval"
merge alpha
note "merge: wrong sha"
merge bravo '{"sha":"0000000000000000000000000000000000000000"}'
note "merge: bad merge_method"
merge bravo '{"merge_method":"nope"}'
note "merge status of an unmerged PR"
rest alpha GET "/repos/$REPO/pulls/$PR/merge"

note "base moves, no conflict: poll"
put_main "capture/base-$RUN.txt" $'unrelated\n'
poll 12
sleep 3
poll 2

note "base moves with a conflict: poll"
put_main "$FILE" $'one\nTWO\nthree\n'
poll 12
sleep 5
poll 2
note "merge refused: conflict, no approval"
merge bravo

note "bravo approves; conflict remains"
rest bravo POST "/repos/$REPO/pulls/$PR/reviews" '{"event":"APPROVE"}'
expect 200
sleep 3
poll 2
note "merge refused: conflict, approved"
merge bravo
note "admin merge refused: conflict"
merge admin

note "head fixes the conflict: poll"
rest alpha GET "/repos/$REPO/contents/$FILE?ref=$BRANCH"
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg s "$(last -r .sha)" --arg c "$(b64 $'one\nTWO\nthree\nfour\n')" '{message: "Resolve", branch: $b, sha: $s, content: $c}')"
expect 200
poll 12
sleep 5
poll 2
note "merge refused? approval was before the push (not dismissed)"
merge bravo '{"merge_method":"nope2"}'

note "teardown: close, unprotect, delete the branch and base file"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
rest admin DELETE "/repos/$REPO/branches/main/protection"
expect 204
rest alpha DELETE "/repos/$REPO/git/refs/heads/$BRANCH"
expect 204
