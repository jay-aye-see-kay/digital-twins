#!/usr/bin/env bash
# What a webhook is told of issues, their labels, milestones and types.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of an issue"
needs owner author CAPTURE_HOOK_URL
wants "the organisation has issue types and fewer than its limit of 25"
touches "/orgs/[^/]+/issue-types"
budget 110 40
creates "2 issues, a label, 2 milestones, 2 issue types of the organisation and a webhook"
leaves "closed issues, and by hand a merged pull request"
start
issue() { # <body>: sets ISSUE
  ask owner POST "$R/issues" "$1"
  must 201 || return 1
  ISSUE=$(last .number)
  undo owner PATCH "$R/issues/$ISSUE" '{"state":"closed"}'
}
edit() { ask owner PATCH "$R/issues/$ISSUE" "$1"; }

step base "" "a webhook, a label, two milestones and two types"
hook issues label milestone || exit 0
for n in one two; do
  ask owner POST "$R/milestones" "$(j --arg t "$TAG-$n" '{title: $t}')"
  must 201 || exit 0
  [ "$n" != one ] || M1=$(last .number)
  M2=$(last .number)
  undo owner DELETE "$R/milestones/$M2"
  ask owner POST "/orgs/$O/issue-types" "$(j --arg t "$TAG-$n" '{name: $t, is_enabled: true}')"
  [ "$CAPTURE_STATUS" != 200 ] || { TYPE=$(last .id); undo owner DELETE "/orgs/$O/issue-types/$TYPE"; }
done
ask owner POST "$R/labels" "$(j --arg n "$TAG-a" '{name: $n, color: "ededed"}')"
must 201 || exit 0
undo owner DELETE "$R/labels/$TAG-a"

step a "W80" "one opened with a label, an assignee, a milestone and a type"
issue "$(j --arg l "$TAG-a" --arg a "$(login_of author)" --argjson m "$M1" --arg t "$TAG-one" '{title: "Capture everything", labels: [$l], assignees: [$a], milestone: $m, type: $t}')" || exit 0
ask owner GET "$R/issues/$ISSUE"

step b "W81" "moved to another milestone, and given another type"
edit "{\"milestone\": $M2}"
edit "$(j --arg t "$TAG-two" '{type: $t}')"
heard

step c "W21 W83 W84" "opened bare: a body, an assignee and none, closed, closed for another reason, reopened"
issue '{"title": "Capture a status"}' || exit 0
edit '{"body": "A body after all"}'
edit "$(j --arg a "$(login_of author)" '{assignees: [$a]}')"
edit '{"assignees": []}'
edit '{"state": "closed", "state_reason": "completed"}'
edit '{"state": "closed", "state_reason": "not_planned"}'
edit '{"state": "open"}'
heard

step d "W85 W89" "a label's and a milestone's first description, a due date, and a milestone renamed and closed in one write"
ask owner PATCH "$R/labels/$TAG-a" '{"description": "The first"}'
ask owner PATCH "$R/milestones/$M1" '{"description": "The first"}'
ask owner PATCH "$R/milestones/$M1" '{"due_on": "2030-01-02T00:00:00Z"}'
ask owner PATCH "$R/milestones/$M1" "$(j --arg t "$TAG-renamed" '{title: $t, state: "closed"}')"
heard

step e "W25 W87" "the label, the milestone and the type of the first issue deleted"
ask owner DELETE "$R/labels/$TAG-a"
ask owner DELETE "$R/milestones/$M2"
[ -z "${TYPE:-}" ] || ask owner DELETE "/orgs/$O/issue-types/$TYPE"
heard

step f "W88" "one closed by a merge into the default branch, whose body says so"
if by_hand "W88" "open a pull request into main that changes nothing of note, with 'Closes #$ISSUE' in its body, and merge it"; then
  ask owner GET "$R/issues/$ISSUE"
  heard
fi

step g "W82" "one transferred to the other repository"
if by_hand "W82" "transfer issue #$ISSUE to $CAPTURE_REPO_B on the website"; then heard; fi
