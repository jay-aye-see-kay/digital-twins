#!/usr/bin/env bash
# What a webhook is told of a pull request: opened, pushed to, labelled, put
# in milestones, its branches renamed and deleted.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of a pull request"
needs owner author reviewer CAPTURE_HOOK_URL
wants "the repository allows auto-merge"
budget 190 60
creates "9 branches, 5 pull requests, a label, 2 milestones, a protection rule and a webhook"
leaves "closed pull requests"
start
milestone() { # <name>: sets MILESTONE
  ask owner POST "$R/milestones" "$(j --arg t "$TAG-$1" '{title: $t}')"
  must 201 || return 1
  MILESTONE=$(last .number)
  undo owner DELETE "$R/milestones/$MILESTONE"
}
beside() { ask owner GET "$R/pulls/$1"; } # what REST says at the same moment

step base "" "a webhook, and a base whose code owner is the reviewer"
branch owner pulls || exit 0
BASE=$BRANCH
put_file owner "$BASE" CODEOWNERS "* @$(login_of reviewer)" "Say who owns it"; must 201 200 || exit 0
hook pull_request pull_request_review push || exit 0

step a "W70 W26 W21" "one opened without a body, whose code owner is asked, then given one"
branch author pulls-one || exit 0
put_file author "$BRANCH" "$TAG/one.txt" one; must 201 || exit 0
HEAD_ONE=$BRANCH
ask author POST "$R/pulls" "$(j --arg h "$BRANCH" --arg b "$BASE" '{title: "Capture without a body", head: $h, base: $b}')"
must 201 || exit 0
ONE=$(last .number) ONE_ID=$(last -r .node_id)
undo author PATCH "$R/pulls/$ONE" '{"state":"closed"}'
beside "$ONE"
ask author PATCH "$R/pulls/$ONE" '{"body": "Now with one."}'

step b "W26 W100 W101" "a label; one milestone, then another, then none"
ask owner POST "$R/labels" "$(j --arg n "$TAG-label" '{name: $n, color: "ededed"}')"
if must 201; then undo owner DELETE "$R/labels/$TAG-label"; fi
ask author POST "$R/issues/$ONE/labels" "$(j --arg n "$TAG-label" '{labels: [$n]}')"
milestone m1 || exit 0
M1=$MILESTONE
milestone m2 || exit 0
for m in "$M1" "$MILESTONE" null "$MILESTONE"; do
  ask author PATCH "$R/issues/$ONE" "{\"milestone\": $m}"
  ask owner GET "$R/milestones/$MILESTONE"
done

step c "W25" "that label and that milestone deleted while it has them"
ask owner DELETE "$R/labels/$TAG-label"
ask owner DELETE "$R/milestones/$MILESTONE"
heard

step d "W5 W11 W28" "a review by who was asked, then a push that dismisses it: which events, in what order, from whom"
ask owner PUT "$R/branches/$BASE/protection" '{"required_status_checks": null, "enforce_admins": false, "restrictions": null,
  "required_pull_request_reviews": {"required_approving_review_count": 1, "dismiss_stale_reviews": true}}'
if must 200; then undo owner DELETE "$R/branches/$BASE/protection"; fi
ask reviewer POST "$R/pulls/$ONE/reviews" '{"event": "APPROVE"}'
beside "$ONE"
put_file author "$HEAD_ONE" "$TAG/two.txt" two
heard

step e "W71 W72" "auto-merge enabled and disabled by hand, then enabled and ended by a draft"
AUTO='mutation Auto($id: ID!) { enablePullRequestAutoMerge(input: {pullRequestId: $id}) { clientMutationId } }'
OFF='mutation Off($id: ID!) { disablePullRequestAutoMerge(input: {pullRequestId: $id}) { clientMutationId } }'
DRAFT='mutation Draft($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { clientMutationId } }'
for m in "$AUTO" "$OFF" "$AUTO" "$DRAFT"; do askq author "$m" "$(j --arg id "$ONE_ID" '{id: $id}')"; done
heard

step f "W22" "one pushed to while it is closed, then reopened"
ask author PATCH "$R/pulls/$ONE" '{"state": "closed"}'
put_file author "$HEAD_ONE" "$TAG/three.txt" three
ask author PATCH "$R/pulls/$ONE" '{"state": "open"}'
beside "$ONE"
heard

step g "W23" "its head renamed, and its base"
ask author POST "$R/branches/$HEAD_ONE/rename" "$(j --arg n "$HEAD_ONE-new" '{new_name: $n}')"
[ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/heads/$HEAD_ONE-new"
beside "$ONE"
branch owner pulls-base2 || exit 0
B2=$BRANCH
open_pull author pulls-two "$B2" || exit 0
ask owner POST "$R/branches/$B2/rename" "$(j --arg n "$B2-new" '{new_name: $n}')"
[ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/git/refs/heads/$B2-new"
beside "$PR"
heard

step h "W7 W24" "a stacked pull request whose base is deleted, and one whose head is"
open_pull author pulls-under "$BASE" || exit 0
UNDER=$BRANCH
open_pull author pulls-stacked "$UNDER" || exit 0
STACKED=$PR
ask author DELETE "$R/git/refs/heads/$UNDER"
beside "$STACKED"
ask author DELETE "$R/git/refs/heads/$TAG-pulls-stacked"
beside "$STACKED"
heard
