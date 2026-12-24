#!/usr/bin/env bash
# What takes a pull request out of a queue: a failure behind the front, one
# at the front, a conflict, and nobody reporting.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Failures in a merge queue"
needs owner author
budget 110 54
creates "6 branches, 5 pull requests and a ruleset with a queue on one of the branches"
leaves "closed and merged pull requests"
start
PULLS=() IDS=()

step base "" "a queue whose groups have a minute, and five pull requests, the last two of the same file"
queue_base fail '{"check_response_timeout_minutes": 1}' || exit 0
for i in 1 2 3; do
  queued_pull "fail-$i" || exit 0
  PULLS+=("$PR") IDS+=("$PR_ID")
done
for i in 4 5; do
  branch author "fail-$i" || exit 0
  put_file author "$BRANCH" "$TAG/same.txt" "$i"
  must 201 || exit 0
  ask author POST "$R/pulls" "$(j --arg h "$BRANCH" --arg b "$BASE" '{title: ("Capture " + $h), head: $h, base: $b}')"
  must 201 || exit 0
  PULLS+=("$(last .number)") IDS+=("$(last -r .node_id)")
  undo author PATCH "$R/pulls/${PULLS[-1]}" '{"state":"closed"}'
  post_status author "$SHA" success
done

step a "Q11 Q14" "three queued: the middle one's group fails, then the front one's, and nobody reports on what is left"
for i in 0 1 2; do enqueue author "${IDS[$i]}"; done
settle 30
queue
report "${PULLS[1]}" failure
settle 30
queue
report "${PULLS[0]}" failure
settle 30
queue
settle 90
queue
queue_events "${PULLS[@]:0:3}"

step b "Q9" "one that conflicts with the one ahead of it"
enqueue author "${IDS[3]}"
enqueue author "${IDS[4]}"
settle 30
queue
report "${PULLS[3]}" success
settle 30
queue
queue_events "${PULLS[3]}" "${PULLS[4]}"

step c "Q90 Q91" "HEADGREEN: the front one fails and the one behind it passes, with one between that conflicts; then a requirement added before anything lands"
ask owner PUT "$R/rulesets/$QUEUE_RULESET" "{\"rules\": $(rules "$(queue_rule '{"grouping_strategy": "HEADGREEN", "check_response_timeout_minutes": 5, "min_entries_to_merge": 2}')" "$(checks_rule false cap/test)")}"
if must 200; then
  for i in 0 4 2; do enqueue author "${IDS[$i]}"; done
  settle 30
  queue
  report "${PULLS[0]}" failure
  queue
  ask owner PUT "$R/rulesets/$QUEUE_RULESET" "{\"rules\": $(rules "$(queue_rule '{"grouping_strategy": "HEADGREEN", "min_entries_to_merge": 2}')" "$(checks_rule false cap/test)" "$(pull_rule 1)")}"
  queue
  report "${PULLS[2]}" success
  settle 30
  queue
  queue_events "${PULLS[0]}" "${PULLS[4]}" "${PULLS[2]}"
fi
