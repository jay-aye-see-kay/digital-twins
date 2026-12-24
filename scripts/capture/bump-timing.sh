#!/usr/bin/env bash
# Capture: the delayed updatedAt path. pr-bumps.sh found that reviews and
# their comments bump the PR's updatedAt late, and some causes not at all.
# This isolates each cause with 30 s of quiet before it, then submits reviews
# at shrinking gaps (debounce?), polling updatedAt on both APIs about every
# second throughout. See docs/raw-captures.md.
#
# One PR on sandbox-a by alpha, closed and its branch deleted at the end.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
. "$here/pr.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BRANCH=capture/timing-$RUN
FILE=capture/timing-$RUN.txt
capture_start "$RUN-bump-timing"

b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
POLL_QUERY='query Poll($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) { pullRequest(number: $number) { updatedAt reviewDecision } }
}'
poll_for() { # <seconds>: poll until that many seconds have passed
  local end=$(($(date +%s) + $1))
  while [ "$(date +%s)" -lt "$end" ]; do
    gql alpha "$POLL_QUERY" "$(jq -nc --argjson n "$PR" '{owner: "ghtwin-lab", name: "sandbox-a", number: $n}')"
    rest alpha GET "/repos/$REPO/pulls/$PR"
    rest alpha GET "/repos/$REPO/issues/$PR"
    sleep 1
  done
}
review() { # <persona> <event> [body] [comments-json]
  rest "$1" POST "/repos/$REPO/pulls/$PR/reviews" "$(jq -nc --arg e "$2" --arg b "${3:-}" --argjson c "${4:-[]}" '{event: $e} + (if $b == "" then {} else {body: $b} end) + (if $c == [] then {} else {comments: $c} end)')"
  expect 200
}

note "setup"
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$(last -r .object.sha)" '{ref: $r, sha: $s}')"
expect 201
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 $'one\ntwo\nthree\n')" '{message: "Add the timing file", branch: $b, content: $c}')"
expect 201
note "pr opened"
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" '{title: "Capture: bump timing", head: $h, base: "main"}')"
expect 201
PR=$(last .number)
poll_for 30

note "isolated: review COMMENTED with an inline comment (bravo)"
review bravo COMMENT "Review with a comment." "$(jq -nc --arg f "$FILE" '[{path: $f, line: 2, side: "RIGHT", body: "On line two."}]')"
poll_for 30
probe alpha "$REPO" "$PR"
THREAD=$(last -r '.data.repository.pullRequest.reviewThreads.nodes[0].id')
RC=$(last '.data.repository.pullRequest.reviewThreads.nodes[0].comments.nodes[0].databaseId')

note "isolated: reply to the review comment (alpha)"
rest alpha POST "/repos/$REPO/pulls/$PR/comments/$RC/replies" '{"body":"A reply."}'
expect 201
poll_for 30

note "isolated: review comment edited (bravo)"
rest bravo PATCH "/repos/$REPO/pulls/comments/$RC" '{"body":"On line two, edited."}'
expect 200
poll_for 30

note "isolated: thread resolved (alpha)"
gql alpha 'mutation Resolve($id: ID!) { resolveReviewThread(input: {threadId: $id}) { thread { isResolved } } }' "$(jq -nc --arg id "$THREAD" '{id: $id}')"
last -e '.errors == null' >/dev/null
poll_for 30

note "isolated: review APPROVED with no body (bravo)"
review bravo APPROVE
poll_for 30

for gap in 3 6 9 12; do
  note "gap $gap s: review COMMENTED (admin)"
  review admin COMMENT "Comment before a $gap s gap."
  poll_for "$gap"
done
poll_for 30

note "isolated: review CHANGES_REQUESTED (admin)"
review admin REQUEST_CHANGES "Changes, please."
CHANGES=$(last .id)
poll_for 30

note "isolated: change request dismissed (admin)"
rest admin PUT "/repos/$REPO/pulls/$PR/reviews/$CHANGES/dismissals" '{"message":"Dismissed by the capture script.","event":"DISMISS"}'
expect 200
poll_for 30
probe alpha "$REPO" "$PR"

note "cleanup: close, delete the branch"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
rest alpha DELETE "/repos/$REPO/git/refs/heads/$BRANCH"
expect 204
echo "captured PR $PR into $CAPTURE_DIR"
