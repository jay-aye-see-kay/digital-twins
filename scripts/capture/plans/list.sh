#!/usr/bin/env bash
# The capture plans, in the order to run them, with no request made
# (docs/capture-plans.md):
#
#   list.sh             # each plan: who it needs, what it costs and makes
#   list.sh questions   # each open question of the domain docs, and the steps that settle it
#
# The second fails on a question that no step settles and unplanned.txt
# doesn't explain, and on a step or a line there that names no open question.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)

describe() { for f in "$here"/[0-9]*.sh; do PLAN_DESCRIBE=1 "$BASH" "$f"; done; }
# settled: "<question>\t<plan> <step>" for every step and every by_hand.
settled() {
  awk 'BEGIN { OFS = "\t" }
    { plan = FILENAME; sub(/.*\//, "", plan); sub(/\.sh$/, "", plan) }
    match($0, /(^|[^a-z_])step [a-z0-9]+ "[^"]*"/) {
      s = substr($0, RSTART, RLENGTH); sub(/^.*step /, "", s); label = s; sub(/ .*/, "", label)
      sub(/^[^"]*"/, "", s); sub(/"$/, "", s); n = split(s, q, " ")
      for (i = 1; i <= n; i++) print q[i], plan " " label
    }
    match($0, /by_hand "[^"]*"/) {
      s = substr($0, RSTART + 9, RLENGTH - 10); n = split(s, q, " ")
      for (i = 1; i <= n; i++) print q[i], plan " " label ", by hand"
    }' "$here"/[0-9]*.sh
}
open_questions() {
  sed -nE 's/^\| *([RQW][0-9]+) *\|.*/\1/p' "$root"/docs/{rulesets,merge-queue,webhooks}.md
}

case ${1:-plans} in
plans)
  describe | jq -r '[.name, .kind, (.roles | join(" ")), .requests, .writes, "\(.minutes) min", .title] | @tsv' |
    column -t -s "$(printf '\t')"
  ;;
json) describe ;;
questions)
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  { settled; sed -nE 's/^([RQW][0-9]+) *\| *(.*)/\1\tnot planned: \2/p' "$here/unplanned.txt"; } |
    sort -s -t "$(printf '\t')" -k1,1 | awk -F '\t' '$1 != q { if (q) print q "\t" all; q = $1; all = $2; next } { all = all "; " $2 } END { if (q) print q "\t" all }' >"$work/settled"
  open_questions | sort >"$work/open"
  sort -V "$work/settled"
  cut -f1 "$work/settled" | sort >"$work/named"
  bad=0
  for q in $(comm -23 "$work/open" "$work/named"); do echo "$q is open, and no plan or unplanned.txt has it" >&2; bad=1; done
  for q in $(comm -13 "$work/open" "$work/named"); do echo "$q is no open question of the docs" >&2; bad=1; done
  exit $bad
  ;;
*)
  echo "usage: $0 [plans|json|questions]" >&2
  exit 2
  ;;
esac
