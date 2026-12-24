#!/usr/bin/env bash
# Capture: merges that succeed under a review rule (backlog: merge-review-gate,
# test-merge-commits). With main on sandbox-b protected (one approval): PR 1
# is approved by bravo and merged by bravo (merge commit); PR 2 is squash
# merged by admin with no approval (does an admin bypass?); PR 3 is rebased
# by bravo after approval. Each merge is followed by reads on both APIs. The
# protection and branches are removed at the end. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
. "$here/pr.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO_B
RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-merge-ok"
b64() { printf '%s' "$1" | base64 | tr -d '\n'; }

open_pr() { # <suffix>: sets PR and BRANCH
  BRANCH=capture/merge-ok-$RUN-$1
  rest alpha GET "/repos/$REPO/git/ref/heads/main"
  expect 200
  rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$(last -r .object.sha)" '{ref: $r, sha: $s}')"
  expect 201
  rest alpha PUT "/repos/$REPO/contents/capture/merge-ok-$RUN-$1.txt" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 "$1"$'\n')" '{message: "Add a file", branch: $b, content: $c}')"
  expect 201
  rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" --arg t "Capture: merge $1" '{title: $t, head: $h, base: "main"}')"
  expect 201
  PR=$(last .number)
  sleep 6
}
after() {
  rest alpha GET "/repos/$REPO/pulls/$PR/merge"
  probe alpha "$REPO" "$PR"
  rest alpha GET "/repos/$REPO/git/ref/heads/main"
  rest alpha GET "/repos/$REPO/commits?sha=main&per_page=3"
  rest alpha GET "/repos/$REPO/issues/$PR/events"
  rest alpha GET "/repos/$REPO/branches/$BRANCH"
}

note "setup: protect main, one approval"
rest admin PUT "/repos/$REPO/branches/main/protection" '{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":{"dismiss_stale_reviews":false,"required_approving_review_count":1},"restrictions":null}'
expect 200

note "pr 1: approved by bravo, merged by bravo with a merge commit"
open_pr one
probe alpha "$REPO" "$PR"
rest bravo POST "/repos/$REPO/pulls/$PR/reviews" '{"event":"APPROVE"}'
expect 200
sleep 4
probe alpha "$REPO" "$PR"
rest bravo PUT "/repos/$REPO/pulls/$PR/merge" '{"merge_method":"merge","commit_title":"Capture merge one"}'
expect 200
after
note "merge again"
rest bravo PUT "/repos/$REPO/pulls/$PR/merge" '{}'

note "pr 2: squash by admin with no approval"
open_pr two
probe alpha "$REPO" "$PR"
rest admin PUT "/repos/$REPO/pulls/$PR/merge" '{"merge_method":"squash"}'
after

note "pr 3: approved, rebased by bravo"
open_pr three
rest bravo POST "/repos/$REPO/pulls/$PR/reviews" '{"event":"APPROVE"}'
expect 200
sleep 4
rest bravo PUT "/repos/$REPO/pulls/$PR/merge" '{"merge_method":"rebase"}'
after

note "teardown"
rest admin DELETE "/repos/$REPO/branches/main/protection"
expect 204
for s in one two three; do
  rest alpha DELETE "/repos/$REPO/git/refs/heads/capture/merge-ok-$RUN-$s"
done
