#!/usr/bin/env bash
# Capture: what card 017 left out of reviews and threads (backlog:
# review-comment-extras): a pending review (seen by its author and by others),
# its submission later, a file-level comment, a multi-line comment, a pending
# review deleted, and a review dismissed. One PR on sandbox-a by alpha,
# reviewed by bravo and admin; probed on both APIs after each step. Closed and
# its branch deleted at the end. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
. "$here/pr.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BRANCH=capture/review-extras-$RUN
FILE=capture/review-extras-$RUN.txt
capture_start "$RUN-review-extras"
b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
step() {
  pause
  note "$1"
}
both() { # probe as the author and as bravo
  probe alpha "$REPO" "$PR"
  probe bravo "$REPO" "$PR"
}

note "setup"
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$(last -r .object.sha)" '{ref: $r, sha: $s}')"
expect 201
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 $'1\n2\n3\n4\n5\n6\n7\n8\n')" '{message: "Add the file", branch: $b, content: $c}')"
expect 201
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" '{title: "Capture: review extras", head: $h, base: "main"}')"
expect 201
PR=$(last .number)
HEAD=$(last -r .head.sha)
sleep 5

step "bravo starts a pending review with a line comment"
rest bravo POST "/repos/$REPO/pulls/$PR/reviews" "$(jq -nc --arg p "$FILE" --arg c "$HEAD" '{commit_id: $c, body: "Pending body", comments: [{path: $p, line: 2, side: "RIGHT", body: "Pending line"}]}')"
expect 200
PENDING=$(last .id)
both
rest bravo GET "/repos/$REPO/pulls/$PR/reviews/$PENDING"
rest alpha GET "/repos/$REPO/pulls/$PR/reviews/$PENDING"
rest bravo GET "/repos/$REPO/pulls/$PR/reviews/$PENDING/comments"

step "bravo submits it later as COMMENT"
sleep 5
rest bravo POST "/repos/$REPO/pulls/$PR/reviews/$PENDING/events" '{"event":"COMMENT","body":"Submitted body"}'
expect 200
both

step "admin: a file-level comment"
rest admin POST "/repos/$REPO/pulls/$PR/comments" "$(jq -nc --arg p "$FILE" --arg c "$HEAD" '{commit_id: $c, path: $p, subject_type: "file", body: "About the whole file"}')"
expect 201
both

step "admin: a multi-line comment, 3 to 5"
rest admin POST "/repos/$REPO/pulls/$PR/comments" "$(jq -nc --arg p "$FILE" --arg c "$HEAD" '{commit_id: $c, path: $p, start_line: 3, start_side: "RIGHT", line: 5, side: "RIGHT", body: "Three lines"}')"
expect 201
both

step "admin: a pending review, then deleted"
rest admin POST "/repos/$REPO/pulls/$PR/reviews" "$(jq -nc --arg p "$FILE" --arg c "$HEAD" '{commit_id: $c, comments: [{path: $p, line: 7, body: "Never sent"}]}')"
expect 200
GONE=$(last .id)
both
rest admin DELETE "/repos/$REPO/pulls/$PR/reviews/$GONE"
expect 200
both

step "bravo requests changes; admin dismisses it"
rest bravo POST "/repos/$REPO/pulls/$PR/reviews" '{"event":"REQUEST_CHANGES","body":"Change it"}'
expect 200
RC=$(last .id)
both
pause
rest admin PUT "/repos/$REPO/pulls/$PR/reviews/$RC/dismissals" '{"message":"Not needed","event":"DISMISS"}'
expect 200
both

step "teardown"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
rest alpha DELETE "/repos/$REPO/git/refs/heads/$BRANCH"
expect 204
