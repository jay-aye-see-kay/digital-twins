#!/usr/bin/env bash
# Dry-run capture scripts against a local twin serving the lab world, in the
# order given, on one twin (so each starts from what the last left), before
# they run against GitHub (card 087, docs/test-org.md "Runbook"):
#
#   scripts/capture/dry-run.sh scripts/capture/restore-org.sh scripts/capture/org-writes.sh ...
#
# Nothing here reaches GitHub. The twin listens on 127.0.0.1 and lib.sh, given
# CAPTURE_TWIN, sends every request there (gh's too), sends HTTPS to a closed
# port, never reads a gh login or 1Password, and refuses any other origin.
#
# The world is the lab's (`fidelity lab-seed`) whose clock runs, so it is the
# org as the recordings left it, a week on (charlie's invitation has expired,
# as GitHub's do after 7 days). On top of it the dry run issues each persona a
# token with the scopes the runbook asks for (gho_dry_<persona>), gives the
# reader App a key (the twin's fixture for its slug: the lab tells it without
# one) and registers and installs ghtwin-app-writer, which card 046 will make.
#
# Each script's capture goes to DRY_RUN_DIR/captures (default: a temporary
# directory, kept and printed), with the twin's log. Per script it prints
# whether it exited 0, the invitation-type changes it may have made (each invitation and
# membership over REST that was taken: they count against GitHub's 50 per org per
# 24 hours) and the answers it expected that the twin refused by name (a 501,
# which lib.sh's `expect` goes on past in a dry run), then the coverage of milestone 1 with these captures
# (`fidelity coverage`). DRY_INVITE_LIMIT (default 50) sets the twin's
# invitation rate limit, so a sitting that would overrun fails here first.
# DRY_PACKAGES=1 adds the replay's invented packages to the lab, which a script
# that asks the registries needs (registries.sh): the twin serves both.
# DRY_SKIP_COVERAGE=1 runs just the loopback scripts, e.g. for an explicitly
# partial sitting or if the REST descriptions aren't cached offline.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
[ $# -gt 0 ] || {
  echo "usage: $0 SCRIPT..." >&2
  exit 2
}
# The capture scripts need bash 4 or later (associative arrays, ${x,,}).
BASH_BIN=${CAPTURE_BASH:-$BASH}
"$BASH_BIN" -c '[ "${BASH_VERSINFO[0]}" -ge 4 ]' || {
  echo "the capture scripts need bash 4 or later; $BASH_BIN is $("$BASH_BIN" -c 'echo $BASH_VERSION'): set CAPTURE_BASH" >&2
  exit 2
}
WORK=${DRY_RUN_DIR:-$(mktemp -d "${TMPDIR:-/tmp}/capture-dry-run.XXXXXX")}
mkdir -p "$WORK/captures" "$WORK/keys"
TWIN_PID=
stop() { [ -z "$TWIN_PID" ] || kill "$TWIN_PID" 2>/dev/null || true; }
trap stop EXIT

GH_BIN=${CAPTURE_GH:-$(command -v gh)}
(cd "$root" && go build -o "$WORK/github-twin" ./cmd/github-twin && go build -o "$WORK/app-key" ./cmd/app-key)
(cd "$root" && go run ./cmd/fidelity lab-seed "$WORK/lab.jsonl" ${DRY_PACKAGES:+packages})

# The Apps' keys: the twin's fixtures, made from each slug.
for slug in ghtwin-app-reader ghtwin-app-writer; do
  "$WORK/app-key" "$slug" >"$WORK/keys/$slug.pem"
  openssl rsa -in "$WORK/keys/$slug.pem" -pubout -out "$WORK/keys/$slug.pub" 2>/dev/null
done
echo "client_id=Iv23liUPkZscxJs1XdUs" >"$WORK/keys/ghtwin-app-reader.env"
echo "client_id=Iv23dryrunwriter0000" >"$WORK/keys/ghtwin-app-writer.env"
# The lab doesn't know the reader App's homepage or App-level permissions
# (GET /app isn't recorded), so the dry run gives it a placeholder homepage
# and its installation's permissions, for GET /app to answer.
perms=$(jq -c 'select(.type == "app_installation_changed" and .payload.app == "ghtwin-app-reader") | .payload.permissions' "$WORK/lab.jsonl" | tail -n1)
jq -c --rawfile k "$WORK/keys/ghtwin-app-reader.pub" --argjson p "$perms" \
  'if .type == "app_registered" and .payload.slug == "ghtwin-app-reader" then .payload.public_key = $k | .payload.url = "https://example.com/ghtwin-app-reader" | .payload.permissions = $p else . end' \
  "$WORK/lab.jsonl" >"$WORK/seed.jsonl"

: >"$WORK/twin.log" # or a loop may read it before the background shell makes it
"$WORK/github-twin" --addr 127.0.0.1:0 --container-addr 127.0.0.1:0 --npm-addr 127.0.0.1:0 --seed-file "$WORK/seed.jsonl" --clock-run 2>"$WORK/twin.log" &
TWIN_PID=$!
ADDR=
for _ in $(seq 1 200); do
  ADDR=$(sed -n 's|^github-twin: listening on http://\([^ ]*\) .*|\1|p' "$WORK/twin.log")
  [ -z "$ADDR" ] || break
  sleep 0.1
done
[ -n "$ADDR" ] || {
  cat "$WORK/twin.log" >&2
  exit 1
}
TWIN=http://$ADDR
[[ $TWIN =~ ^http://127\.0\.0\.1:[0-9]+$ ]] || {
  echo "the twin isn't on loopback: $TWIN" >&2
  exit 1
}

# The registries say where they listen after the API does.
registry_at() { # <name in the log>
  local at=
  for _ in $(seq 1 200); do
    at=$(sed -n "s|^github-twin: $1 registry: listening on \(http://127\.0\.0\.1:[0-9]*\)\$|\1|p" "$WORK/twin.log")
    [ -z "$at" ] || break
    sleep 0.1
  done
  [ -n "$at" ] || {
    echo "the twin's $1 registry isn't on loopback" >&2
    return 1
  }
  echo "$at"
}
TWIN_CONTAINER=$(registry_at container)
TWIN_NPM=$(registry_at npm)

# The runbook's tokens (docs/test-org.md "Runbook"), and the writer App.
scopes() {
  case $1 in
  admin) echo '["admin:org","delete_repo","gist","repo"]' ;;
  alpha) echo '["admin:public_key","admin:ssh_signing_key","gist","read:org","repo","user","write:org"]' ;;
  bravo) echo '["gist","read:org","repo","user"]' ;;
  charlie) echo '["gist","read:org","repo"]' ;;
  esac
}
{
  for p in admin alpha bravo charlie; do
    jq -nc --arg t "gho_dry_$p" --arg l "ghtwin-$p" --argjson s "$(scopes $p)" \
      '{actor: "twin", type: "token_issued", payload: {token: $t, login: $l, scopes: $s, oauth_client_id: "178c6fc778ccc68e1d6a"}}'
  done
  jq -nc --rawfile k "$WORK/keys/ghtwin-app-writer.pub" \
    '{actor: "ghtwin-admin", type: "app_registered", payload: {slug: "ghtwin-app-writer", name: "ghtwin-app-writer", owner: "ghtwin-lab", client_id: "Iv23dryrunwriter0000", public_key: $k,
      url: "https://example.com/ghtwin-app-writer", permissions: {checks: "write", contents: "write", issues: "write", metadata: "read", pull_requests: "write"}}}'
  # An index that anybody may pull.
  [ -z "${DRY_PACKAGES:-}" ] ||
    jq -nc '{actor: "ghtwin-admin", type: "package_visibility_changed", payload: {type: "container", package: "ghtwin-lab/sandbox-a/web", visibility: "public"}}'
  jq -nc '{actor: "ghtwin-admin", type: "app_installed", payload: {app: "ghtwin-app-writer", org: "ghtwin-lab", repository_selection: "all",
    permissions: {checks: "write", contents: "write", issues: "write", metadata: "read", pull_requests: "write"}}}'
} | curl -sSf -o /dev/null --data-binary @- "$TWIN/__control/events"
curl -sSf -X PUT -o /dev/null -d "{\"invitation_rate_limit\": ${DRY_INVITE_LIMIT:-50}}" "$TWIN/__control/limits"

invitation_changes() {
  find "$WORK/captures" -name '*.json' -print0 | xargs -0 -r jq -r 'select(.kind == "exchange" and .response.status < 300) | .request | "\(.method) \(.url)"' |
    grep -cE '^(POST .*/orgs/[^/]+/invitations|PUT .*/orgs/[^/]+/(teams/[^/]+/)?memberships/[^/]+)$' || true
}

status=0
total=0
dirs=()
summary=()
for script in "$@"; do
  before=$(invitation_changes)
  before_dirs=$(ls "$WORK/captures")
  echo "== $script" >&2
  rc=0
  CAPTURE_TWIN=$TWIN CAPTURE_TWIN_CONTAINER=$TWIN_CONTAINER CAPTURE_TWIN_NPM=$TWIN_NPM CAPTURE_TWIN_KEYS="$WORK/keys" CAPTURE_ROOT="$WORK/captures" CAPTURE_GH="$GH_BIN" \
    "$BASH_BIN" "$script" >"$WORK/$(basename "$script" .sh).log" 2>&1 || rc=$?
  after=$(invitation_changes)
  total=$((total + after - before))
  for d in "$WORK"/captures/*; do
    [ -d "$d" ] || continue
    grep -qxF "$(basename "$d")" <<<"$before_dirs" || dirs+=("$d")
  done
  result=ok
  [ "$rc" = 0 ] || {
    result="FAILED ($rc): see $WORK/$(basename "$script" .sh).log"
    status=1
  }
  refused=$(grep -c '^DRY RUN: the twin answers 501' "$WORK/$(basename "$script" .sh).log" || true)
  summary+=("$(printf '%-40s %s, %d invitation-type changes, %d expected answers the twin refused (501)' "$(basename "$script")" "$result" $((after - before)) "$refused")")
done
echo "dry run in $WORK" >&2
printf '%s\n' "${summary[@]}" >&2
echo "invitation-type changes in all: $total (GitHub allows 50 per org per 24 hours)" >&2
if [ "${DRY_SKIP_COVERAGE:-0}" = 1 ]; then
  echo "REST coverage not checked (DRY_SKIP_COVERAGE=1)" >&2
elif [ ${#dirs[@]} -gt 0 ]; then
  (cd "$root" && go run ./cmd/fidelity coverage "${dirs[@]}") || status=1
fi
exit $status
