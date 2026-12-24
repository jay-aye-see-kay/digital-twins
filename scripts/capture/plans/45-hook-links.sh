#!/usr/bin/env bash
# What a webhook is told of sub-issues and dependencies, within a repository
# and across two.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of a link between issues"
needs owner CAPTURE_HOOK_URL CAPTURE_REPO_B
wants "the token can delete an issue, which only an admin's can"
touches "/repos/$CAPTURE_ORG/$CAPTURE_REPO_B/issues"
budget 88 28
creates "6 issues, one of them in the other repository, their links and a webhook"
leaves "closed issues; one is deleted"
start
B=/repos/$O/$CAPTURE_REPO_B
issue() { # <repository's path> <title>: sets NUMBER, ID, NODE
  ask owner POST "$1/issues" "$(j --arg t "Capture $2" '{title: $t}')"
  must 201 || return 1
  NUMBER=$(last .number) ID=$(last .id) NODE=$(last -r .node_id)
  undo owner PATCH "$1/issues/$NUMBER" '{"state":"closed"}'
}
sub() { ask owner POST "$R/issues/$1/sub_issues" "{\"sub_issue_id\": $2, \"replace_parent\": ${3:-false}}"; }

step base "" "a webhook, two parents, two children and one in the other repository"
hook sub_issues issue_dependencies || exit 0
issue "$R" "parent"; P1=$NUMBER
issue "$R" "another parent"; P2=$NUMBER
issue "$R" "child"; C1=$NUMBER C1_ID=$ID
issue "$R" "another child"; C2_ID=$ID C2_NODE=$NODE
issue "$B" "child elsewhere"; FAR_ID=$ID FAR=$NUMBER

step a "W185" "a sub-issue of the same repository and one of another: is the other issue's repository there?"
sub "$P1" "$C1_ID"
sub "$P1" "$FAR_ID"
ask owner GET "$R/issues/$P1"
ask owner GET "$B/issues/$FAR"
heard

step b "W180" "a parent replaced in one write"
sub "$P2" "$C1_ID" true
heard

step c "W184" "a sub-issue taken out, beside both issues read at once"
ask owner DELETE "$R/issues/$P2/sub_issue" "{\"sub_issue_id\": $C1_ID}"
ask owner GET "$R/issues/$P2"
ask owner GET "$R/issues/$C1"
heard

step d "W184 W185" "a dependency added and removed, here and across the two"
for id in "$C2_ID" "$FAR_ID"; do
  ask owner POST "$R/issues/$C1/dependencies/blocked_by" "{\"issue_id\": $id}"
  ask owner DELETE "$R/issues/$C1/dependencies/blocked_by/$id"
done
heard

step e "W181" "a sub-issue deleted while it has a parent"
sub "$P1" "$C2_ID"
askq owner 'mutation Delete($id: ID!) { deleteIssue(input: {issueId: $id}) { clientMutationId } }' "$(j --arg id "$C2_NODE" '{id: $id}')"
ask owner GET "$R/issues/$P1/sub_issues"
heard

step f "W181" "a sub-issue transferred while it has a parent"
sub "$P1" "$C1_ID"
if by_hand "W181" "transfer issue #$C1 to $CAPTURE_REPO_B on the website"; then heard; fi
