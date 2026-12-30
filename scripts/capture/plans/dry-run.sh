#!/usr/bin/env bash
# Runs capture plans against a local twin, never GitHub, to check that a plan
# itself runs, stays in its budget and leaves what it says. What the twin
# answers is not evidence.
#
#   scripts/capture/plans/dry-run.sh                  # every plan
#   scripts/capture/plans/dry-run.sh 10-rulesets-read # some
#
# Each plan gets a fresh twin on 127.0.0.1 serving the base world
# (docs/base-world.md), not the test org, by a configuration written here: so
# a plan that names an account of its own fails. lib.sh keeps every request
# on loopback, HTTPS on a closed port, and gh and 1Password unread.
# DRY_RUN_DIR keeps the captures and logs (default: a new temporary directory).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
[ "${BASH_VERSINFO[0]}" -ge 5 ] || {
  echo "the plans need bash 5 (nix develop has it), not $BASH_VERSION" >&2
  exit 2
}
[ $# -gt 0 ] || set -- "$here"/[0-9]*.sh
WORK=${DRY_RUN_DIR:-$(mktemp -d "${TMPDIR:-/tmp}/capture-plans.XXXXXX")}
mkdir -p "$WORK/keys"
TWIN_PID=
stop() {
  [ -z "$TWIN_PID" ] || { kill "$TWIN_PID" && wait "$TWIN_PID" || true; } 2>/dev/null
  TWIN_PID=
}
trap stop EXIT

(cd "$root" && go build -o "$WORK/github-twin" ./cmd/github-twin && go build -o "$WORK/app-key" ./cmd/app-key)

READER=acme-reader WRITER=cap-writer
cat >"$WORK/config.env" <<CONFIG
CAPTURE_ORG=acme
CAPTURE_REPO=api
CAPTURE_REPO_B=pages
CAPTURE_PRIVATE_REPO=ops
CAPTURE_GH_HOME=/nonexistent
CAPTURE_LOGIN_owner=owen
CAPTURE_LOGIN_author=alice
CAPTURE_LOGIN_reviewer=bob
CAPTURE_LOGIN_reader=dana
CAPTURE_LOGIN_outsider=erin
CAPTURE_OP_VAULT=none
CAPTURE_APP_reader=$READER
CAPTURE_APP_writer=$WRITER
CAPTURE_RULESET_REPO=acme/pages
CAPTURE_QUEUE_REPO=acme/pages
CAPTURE_QUEUE_BRANCH=main
CAPTURE_HOOK_URL=http://127.0.0.1:9/hook
CONFIG

for slug in $READER $WRITER; do
  "$WORK/app-key" "$slug" >"$WORK/keys/$slug.pem"
  openssl rsa -in "$WORK/keys/$slug.pem" -pubout -out "$WORK/keys/$slug.pub" 2>/dev/null
done
grants='{"administration":"write","checks":"write","contents":"write","issues":"write","members":"read","merge_queues":"read","metadata":"read","pull_requests":"write","repository_hooks":"write","statuses":"write"}'
events='["branch_protection_rule","create","delete","issue_comment","issues","label","merge_group","milestone","pull_request","pull_request_review","pull_request_review_comment","pull_request_review_thread","push","repository","repository_ruleset","status"]'
{
  for r in owner:owen author:alice reviewer:bob reader:dana outsider:erin; do
    jq -nc --arg t "gho_dry_${r%%:*}" --arg l "${r#*:}" \
      '{actor: "twin", type: "token_issued", payload: {token: $t, login: $l, scopes: (["gist", "repo", "user"] + (if $l == "owen" then ["admin:org", "admin:org_hook", "delete_repo"] else ["delete_repo", "read:org"] end)), oauth_client_id: "178c6fc778ccc68e1d6a"}}'
  done
  jq -nc '{actor: "owen", type: "repo_created", payload: {owner: "acme", name: "pages", visibility: "public", auto_init: true}}'
  jq -nc '{actor: "owen", type: "repo_settings_changed", payload: {repo: "acme/api", allow_auto_merge: true}}'
  jq -nc --arg s "$WRITER" --rawfile k "$WORK/keys/$WRITER.pub" --argjson p "$grants" --argjson e "$events" \
    '{actor: "owen", type: "app_registered", payload: {slug: $s, name: $s, owner: "acme", client_id: "fake-client-cap-writer", public_key: $k, url: "https://example.com/cap-writer",
      permissions: $p, events: $e, webhook: {url: "http://127.0.0.1:9/app", content_type: "json", secret: "fake-secret"}}}'
  jq -nc --arg s "$WRITER" --argjson p "$grants" '{actor: "owen", type: "app_installed", payload: {app: $s, org: "acme", repository_selection: "all", permissions: $p}}'
} >"$WORK/events.jsonl"

serve() {
  : >"$1" # or the loop may read it before the background shell makes it
  "$WORK/github-twin" --addr 127.0.0.1:0 --seed-file "$root/internal/world/base.jsonl" --clock-run 2>"$1" &
  TWIN_PID=$!
  local addr=
  for _ in $(seq 1 200); do
    addr=$(sed -n 's|^github-twin: listening on http://\([^ ]*\) .*|\1|p' "$1")
    [ -z "$addr" ] || break
    sleep 0.05
  done
  TWIN=http://$addr
  [[ $TWIN =~ ^http://127\.0\.0\.1:[0-9]+$ ]] || {
    cat "$1" >&2
    exit 1
  }
  curl -sS --fail-with-body --data-binary @"$WORK/events.jsonl" "$TWIN/__control/events" >"$WORK/seeded.json" || {
    cat "$WORK/seeded.json" >&2
    exit 1
  }
  # The repository that the reading plans look at has a ruleset and a queue.
  jq -n '{name: "main", target: "branch", enforcement: "active", conditions: {ref_name: {include: ["~DEFAULT_BRANCH"], exclude: []}},
    rules: [{type: "deletion"}, {type: "merge_queue", parameters: {check_response_timeout_minutes: 5, grouping_strategy: "ALLGREEN", max_entries_to_build: 5, max_entries_to_merge: 5,
      merge_method: "SQUASH", min_entries_to_merge: 1, min_entries_to_merge_wait_minutes: 1}}]}' |
    curl -sSf -o /dev/null -H "Authorization: Bearer gho_dry_owner" --data-binary @- "$TWIN/repos/acme/pages/rulesets"
}
twin() { curl -sS -H "Authorization: Bearer gho_dry_owner" "$TWIN$1"; }
# What a plan may not leave: refs, rulesets, webhooks and open pull requests.
left() {
  twin "/repos/acme/api/git/matching-refs/heads/cap-" | jq -r '.[]?.ref'
  twin "/repos/acme/api/git/matching-refs/tags/cap-" | jq -r '.[]?.ref'
  twin "/repos/acme/api/rulesets" | jq -r '.[]? | "rulesets/\(.id)"'
  twin "/repos/acme/api/hooks" | jq -r '.[]? | "hooks/\(.id)"'
  twin "/orgs/acme/hooks" | jq -r '.[]? | "organisation hooks/\(.id)"'
  twin "/repos/acme/api/pulls?per_page=100" | jq -r '.[]? | select(.head.ref | startswith("cap-")) | "pulls/\(.number)"'
}

status=0
: >"$WORK/summary.jsonl"
report=()
for name in "$@"; do
  name=$(basename "$name" .sh)
  mkdir -p "$WORK/$name"
  serve "$WORK/$name/twin.log"
  sed -n 's/^/client_id=/p' <<<"$(twin "/apps/$READER" | jq -r .id)" >"$WORK/keys/$READER.env"
  echo client_id=fake-client-cap-writer >"$WORK/keys/$WRITER.env"
  rc=0
  CAPTURE_TWIN=$TWIN CAPTURE_TWIN_KEYS=$WORK/keys CAPTURE_CONFIG=$WORK/config.env CAPTURE_ROOT=$WORK/$name \
    CAPTURE_UNDO_DIR=$WORK/$name CAPTURE_GH=/usr/bin/false PLAN_SUMMARY=$WORK/summary.jsonl \
    "$BASH" "$here/$name.sh" >"$WORK/$name/log" 2>&1 || rc=$?
  result=ok
  [ "$rc" = 0 ] || result="FAILED ($rc)"
  # But what the twin wouldn't undo is the twin's (a branch that was a pull request's base).
  touch "$WORK/$name/not-implemented"
  leftovers=$(left | while read -r what; do grep -qF "${what#refs/}" "$WORK/$name/not-implemented" || echo "$what"; done | tr '\n' ' ')
  [ -z "$leftovers" ] || result="FAILED: left $leftovers"
  [ "$result" = ok ] || status=1
  report+=("$(printf '%-28s %s; %s' "$name" "$result" "$(tail -n 1 "$WORK/$name/log")")")
  stop
done
printf '%s\n' "${report[@]}"
echo "logs and captures in $WORK" >&2
exit $status
