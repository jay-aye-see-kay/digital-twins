#!/usr/bin/env bash
# Capture: reviewDecision under a rule that requires reviews
# (domain-pull-requests.md P4, rules 1 to 8), and whether changing the rule or
# a stale dismissal bumps updatedAt.
#
# One PR on sandbox-b by alpha; bravo and admin review. sandbox-b's main gets
# branch protection for the run (one approval, dismiss stale reviews), changed
# along the way and removed at the end. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"
. "$here/pr.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO_B
RUN=$(date -u +%Y%m%dT%H%M%SZ)
BRANCH=capture/review-$RUN
FILE=capture/review-$RUN.txt
capture_start "$RUN-review-decision"

b64() { printf '%s' "$1" | base64 | tr -d '\n'; }
step() {
  pause
  note "$1"
}
p() { probe alpha "$REPO" "$PR"; }
push() { # <content>
  rest alpha GET "/repos/$REPO/contents/$FILE?ref=$BRANCH"
  expect 200
  rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg s "$(last -r .sha)" --arg c "$(b64 "$1")" '{message: "Push", branch: $b, sha: $s, content: $c}')"
  expect 200
}
review() { # <persona> <event> [body]
  rest "$1" POST "/repos/$REPO/pulls/$PR/reviews" "$(jq -nc --arg e "$2" --arg b "${3:-}" '{event: $e} + (if $b == "" then {} else {body: $b} end)')"
  expect 200
}
rule() { # <count> <dismiss-stale>
  rest admin PATCH "/repos/$REPO/branches/main/protection/required_pull_request_reviews" "$(jq -nc --argjson n "$1" --argjson d "$2" '{required_approving_review_count: $n, dismiss_stale_reviews: $d}')"
  expect 200
}

note "setup: protect main, one approval, dismiss stale reviews"
rest admin PUT "/repos/$REPO/branches/main/protection" '{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":{"dismiss_stale_reviews":true,"required_approving_review_count":1},"restrictions":null}'
expect 200
rest alpha GET "/repos/$REPO/git/ref/heads/main"
expect 200
rest alpha POST "/repos/$REPO/git/refs" "$(jq -nc --arg r "refs/heads/$BRANCH" --arg s "$(last -r .object.sha)" '{ref: $r, sha: $s}')"
expect 201
rest alpha PUT "/repos/$REPO/contents/$FILE" "$(jq -nc --arg b "$BRANCH" --arg c "$(b64 $'a\n')" '{message: "Add the review file", branch: $b, content: $c}')"
expect 201

step "pr opened under the rule"
rest alpha POST "/repos/$REPO/pulls" "$(jq -nc --arg h "$BRANCH" '{title: "Capture: review decision", head: $h, base: "main"}')"
expect 201
PR=$(last .number)
sleep 5
p

step "bravo COMMENTED"
review bravo COMMENT "Only a comment."
p

step "bravo APPROVED"
review bravo APPROVE
BRAVO_APPROVAL=$(last .id)
p

step "admin CHANGES_REQUESTED"
review admin REQUEST_CHANGES "Changes, please."
p

step "admin COMMENTED after requesting changes"
review admin COMMENT "Still a comment."
p

step "admin APPROVED"
review admin APPROVE
p

step "alpha pushed, dismiss stale reviews on"
push $'a\nb\n'
sleep 5
p

step "bravo APPROVED again"
review bravo APPROVE
BRAVO_APPROVAL=$(last .id)
p

step "rule: two approvals"
rule 2 true
p

step "admin APPROVED (two approvals)"
review admin APPROVE
p

step "admin dismissed bravo's approval"
rest admin PUT "/repos/$REPO/pulls/$PR/reviews/$BRAVO_APPROVAL/dismissals" '{"message":"Dismissed by the capture script.","event":"DISMISS"}'
expect 200
p

step "rule: one approval, dismiss stale reviews off"
rule 1 false
p

step "alpha pushed, dismiss stale reviews off"
push $'a\nb\nc\n'
sleep 5
p

step "bravo CHANGES_REQUESTED"
review bravo REQUEST_CHANGES "Changes from bravo."
p

step "bravo APPROVED after requesting changes"
review bravo APPROVE
p

step "closed"
rest alpha PATCH "/repos/$REPO/pulls/$PR" '{"state":"closed"}'
expect 200
p

note "cleanup: remove the protection and the branch"
rest admin DELETE "/repos/$REPO/branches/main/protection"
expect 204
rest alpha DELETE "/repos/$REPO/git/refs/heads/$BRANCH"
expect 204
echo "captured PR $PR into $CAPTURE_DIR"
