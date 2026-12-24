#!/usr/bin/env bash
# Capture: how long a push takes to reach its pull request (backlog:
# push-visibility-lag). One PR on sandbox-a by alpha; three pushes through the
# contents API, each followed by back-to-back reads of the PR on both APIs
# (about 4 a second) for 8 s. Closed and its branch deleted at the end. See
# docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BRANCH=capture/lag-$RUN
FILE=capture/lag-$RUN.txt
capture_start "$RUN-push-lag"

b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
LQ='query Lag($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) { pullRequest(number: $number) {
    updatedAt headRefOid mergeable changedFiles additions commits { totalCount } } } }'
watch() { # <seconds>
  local end=$((SECONDS + $1))
  while ((SECONDS < end)); do
    rest alpha GET "/repos/$REPO/pulls/$PR"
    gql alpha "$LQ" "$(jq -nc --argjson n "$PR" '{owner: "ghtwin-lab", name: "sandbox-a", number: $n}')"
    rest alpha GET "/repos/$REPO/pulls/$PR/commits"
  done
}
push() { # <content>
  rest alpha GET "/repos/$REPO/contents/$FILE?ref=$BRANCH"
  expect 200
  rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg s "$(last -r .sha)" --arg c "$(b64 "$1")" '{message: "Push", branch: $b, sha: $s, content: $c}')"
  expect 200
}

note "setup: branch, file, pr"
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$(last -r .object.sha)" '{ref: $r, sha: $s}')"
expect 201
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 $'a\n')" '{message: "Add the lag file", branch: $b, content: $c}')"
expect 201
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" '{title: "Capture: push lag", head: $h, base: "main"}')"
expect 201
PR=$(last .number)
sleep 15

for i in 1 2 3; do
  note "push $i, then watch"
  push "$(printf 'a\n%.0s' $(seq 0 $i))"
  watch 8
  sleep 12
done

note "teardown"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
rest alpha DELETE "/repos/$REPO/git/refs/heads/$BRANCH"
expect 204
