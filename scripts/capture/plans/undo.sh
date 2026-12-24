#!/usr/bin/env bash
# Undoes what a stopped plan left behind, from the list it kept, once the
# account is clear (docs/capture-plans.md#when-a-plan-stops):
#
#   CAPTURE_CONFIG=... PLAN_GO=undo scripts/capture/plans/undo.sh .capture-undo/<run>-<plan>.jsonl
#
# What still can't be undone is kept in a new list.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
file=${1:-}
[ -z "$file" ] || file=$(cd "$(dirname "$file")" && pwd)/$(basename "$file")
lines=$([ -z "$file" ] || wc -l <"$file")

plan creates "Undo what a stopped plan left behind"
needs owner
if [ -n "$file" ]; then
  # Whoever made a thing undoes it.
  while read -r role; do [ "$role" = owner ] || needs "$role"; done < <(jq -r '.[0]' "$file" | sort -u)
fi
budget $((${lines:-0} + 4)) $((${lines:-0}))
start
[ -n "$file" ] || {
  echo "usage: $0 <undo list>" >&2
  exit 2
}
step undo "" "what $(basename "$file") says"
mapfile -t _PLAN_UNDO <"$file"
rm "$file"
