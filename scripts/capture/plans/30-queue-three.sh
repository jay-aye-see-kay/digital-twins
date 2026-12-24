#!/usr/bin/env bash
# Three pull requests through a merge queue at once, and everything GitHub
# says of it: the entries, the groups' branches and commits, the deliveries.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Three pull requests land through a merge queue"
needs owner author writer-app-jwt CAPTURE_HOOK_URL
wants "the writer App has Merge queues: read and its webhook takes merge_group, which only an App can"
wants "the repository is public and an organisation's, as a queue needs"
wants "nothing listens for merge_group in the repository, and it has no workflow"
budget 150 36
creates "4 branches, 3 pull requests, a webhook and a ruleset with a queue on one of the branches"
leaves "3 merged pull requests"
start
PULLS=() IDS=()

step base "" "a queue on a base of its own, a webhook, and three pull requests that are ready"
queue_base three || exit 0
hook pull_request push create delete check_suite || exit 0
for i in 1 2 3; do
  queued_pull "three-$i" || exit 0
  PULLS+=("$PR") IDS+=("$PR_ID")
done
pull_state author "${PULLS[0]}"

step a "Q20 Q21 Q70 W36" "all three queued, none reported on: positions, groups, what each merge_group's base_sha is, and what is sent of the groups' branches"
for id in "${IDS[@]}"; do enqueue author "$id"; done
settle 30
queue
heard
app_heard merge_group
group "${PULLS[0]}"
[ -z "$GROUP" ] || ask author GET "$R/commits/$GROUP"
pull_state author "${PULLS[0]}"

step b "Q6 Q22 Q72 W51" "all pass at once: how many pushes, whose, in what order, and whether their commits are distinct"
queue
REFS=$CAPTURE_LAST
for n in "${PULLS[@]}"; do
  CAPTURE_LAST=$REFS
  report "$n" success
done
settle 60
queue
heard
app_heard merge_group
queue_events "${PULLS[@]}"
ask author GET "$R/commits?sha=$BASE&per_page=8"
ask author GET "$R/issues/${PULLS[0]}/timeline?per_page=100"
