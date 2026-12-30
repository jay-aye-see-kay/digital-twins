#!/usr/bin/env bash
# Collect every GraphQL query gh sends for the twin's domains (card 039): run
# gh's read commands, each --json field on its own and all together, against
# a twin on this machine, with GH_DEBUG=api, and write each distinct query
# with its variables and the commands that sent it to
# internal/github/graphql/testdata/gh-queries.json, which
# TestValidationAcceptsGhQueries replays (oxfmt in `mise run verify` lays
# it out). Run it again after a gh upgrade.
#
#   github-twin --addr 127.0.0.1:8090 --seed-file internal/world/base.jsonl &
#   scripts/gh-queries.sh [port]
#
# It only ever talks to the twin: the host is github.localhost, reached
# through HTTP_PROXY (docs/server.md, card 041), HTTPS goes to a closed port,
# and the token is the base world's fake one.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
PORT=${1:-8090}
OUT_FILE=$here/../internal/github/graphql/testdata/gh-queries.json
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

export HTTP_PROXY=http://127.0.0.1:$PORT HTTPS_PROXY=http://127.0.0.1:9 \
  http_proxy=http://127.0.0.1:$PORT https_proxy=http://127.0.0.1:9 NO_PROXY='' no_proxy='' \
  GH_HOST=github.localhost GH_TOKEN=fake-token-alice GH_CONFIG_DIR=$WORK/config \
  GH_NO_UPDATE_NOTIFIER=1 GH_PROMPT_DISABLED=1 GH_DEBUG=api
unset GITHUB_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN
mkdir -p "$GH_CONFIG_DIR"
[ "$GH_HOST" = github.localhost ] || exit 1
curl -sf -x "$HTTP_PROXY" -o /dev/null -H "Authorization: Bearer $GH_TOKEN" http://api.github.localhost/user || {
  echo "no twin at 127.0.0.1:$PORT" >&2
  exit 1
}

# run <args...>: one gh command, from $WORK, its debug log kept. A command
# that fails must fail with the twin's "not implemented", never validation.
run() {
  local log=$WORK/log
  if ! (cd "$WORK" && gh "$@" >/dev/null 2>"$log"); then
    if ! tail -n 1 "$log" | grep -q "not implemented"; then
      echo "gh $*: $(tail -n 1 "$log")" >&2
      FAILED=1
    fi
  fi
  # The log has "GraphQL query:\n<query>\nGraphQL variables: <json>" for
  # each query, among the HTTP lines. The query goes out JSON-escaped.
  awk -v cmd="gh $*" '
    /^GraphQL query:$/ { q = ""; inq = 1; next }
    inq && /^GraphQL variables: / { sub(/^GraphQL variables: /, ""); print cmd "\t" q "\t" $0; inq = 0; next }
    inq { gsub(/\\/, "\\\\"); gsub(/"/, "\\\""); gsub(/\t/, "\\t"); q = q (q == "" ? "" : "\\n") $0 }
  ' "$log" >>"$WORK/queries.tsv"
}
FAILED=0
# Asked for no fields, gh lists them and fails.
pr_fields=$({ gh pr view --json 2>&1 || true; } | sed -n 's/^  //p')
repo_fields=$({ gh repo view --json 2>&1 || true; } | sed -n 's/^  //p')
R=acme/api

run auth status --hostname github.localhost
run pr view 1 -R $R
run pr view 1 -R $R --comments
run pr view health-check -R $R
run pr view rework-routes -R $R --json number,title,reviewRequests
run pr view http://github.localhost/acme/api/pull/3 --json number,title
for f in $pr_fields; do run pr view 1 -R $R --json "$f"; done
run pr view 1 -R $R --json "$(paste -sd, - <<<"$pr_fields")"
run pr list -R $R
for s in open closed merged all; do run pr list -R $R --state $s; done
run pr list -R $R --limit 150 --state all
for f in $pr_fields; do run pr list -R $R --state all --json "$f"; done
run pr list -R $R --state all --json "$(paste -sd, - <<<"$pr_fields")"
for filter in "--label bug" "--base main" "--head rework-routes" --draft "--author alice" "--assignee alice"; do
  # shellcheck disable=SC2086 # the filter is a flag and its value
  run pr list -R $R $filter
done
run pr status -R $R
run pr checks 1 -R $R
run pr diff 1 -R $R
run repo view $R
for f in $repo_fields; do run repo view $R --json "$f"; done
run repo view $R --json "$(paste -sd, - <<<"$repo_fields")"
run repo list
run repo list alice
run repo list acme
run repo list acme --limit 150
for f in $repo_fields; do run repo list acme --json "$f"; done
for filter in --source --fork --archived --no-archived "--visibility private" "--language go" "--topic x"; do
  # shellcheck disable=SC2086
  run repo list acme $filter
done
run repo clone $R clone

# One entry per distinct query, in the order first sent.
jq -R -s '
  split("\n") | map(select(length > 0) | split("\t") | {command: .[0], query: ("\"" + .[1] + "\"" | fromjson), variables: (.[2] | fromjson)})
  | reduce .[] as $e ({order: [], by: {}};
      if .by[$e.query] then .by[$e.query].commands += [$e.command]
      else .order += [$e.query] | .by[$e.query] = {commands: [$e.command], query: $e.query, variables: $e.variables} end)
  | [.order[] as $q | .by[$q]]
' "$WORK/queries.tsv" >"$OUT_FILE"
echo "$(jq length "$OUT_FILE") queries written to $OUT_FILE"
exit "$FAILED"
