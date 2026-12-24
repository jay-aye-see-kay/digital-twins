#!/usr/bin/env bash
# Capture: milestone 1's App operations (card 087, for card 049), once per
# REST API version: the reader App as itself (its JWT: GET /app, its
# installations, one installation, and a token made, narrowed to one
# repository, used and revoked), as its installation (the repositories it
# reaches), GET /apps/{slug} as the App, a member, the owner and no one, and
# the refusals (a user's token or none where a JWT is needed, an unknown
# installation, a token asking for more than the installation holds). Then
# the writer App's JWT and installation once, if WRITER=1 (card 046 makes it).
#
# Makes nothing but installation tokens, each revoked before the script ends
# (lib.sh revokes its own at exit). No invitation-type changes. Needs `op`
# (1Password) for the App keys. See docs/raw-captures.md and docs/test-org.md
# "Runbook".
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-org-apps"
O=$CAPTURE_ORG
APP=$CAPTURE_APP_reader

# expect is soft (a probe is saved whatever it answers, and the run goes on);
# must stops the run, for the steps the rest depends on.
must() { # <status>...
  local s
  for s in "$@"; do [ "$CAPTURE_STATUS" = "$s" ] && return 0; done
  echo "unexpected status $CAPTURE_STATUS (wanted $*) in $CAPTURE_FILE:" >&2
  last -c . >&2
  exit 1
}
expect() {
  local s
  for s in "$@"; do [ "$CAPTURE_STATUS" = "$s" ] && return 0; done
  echo "note: status $CAPTURE_STATUS, not $* ($CAPTURE_FILE)" >&2
}

# The token a pass makes, saved as persona "<app>-made" (its value is
# redacted from the capture by redact.jq).
made_token() { # <persona-name>: take the token from the last response
  _TOKENS[$1]=$(last -r .token)
  _TOKEN_AT[$1]=$(date +%s)
}

app_pass() { # <reader|writer>
  local a=$1-app j=$1-app-jwt made=$1-app-made inst
  note "REST $API_VERSION: $a as itself (its JWT): the App, its installations, one installation"
  rest "$j" GET /app; must 200
  rest "$j" GET /app/installations; must 200
  inst=$(last -r --arg o "$O" '.[] | select(.account.login == $o) | .id')
  rest "$j" GET "/app/installations/$inst"; expect 200
  rest "$j" GET /app/installations/1; expect 404
  rest "$j" GET "/apps/$(_config APP "$1")"; expect 200

  note "REST $API_VERSION: $a makes an installation token narrowed to sandbox-a and two permissions, uses it, revokes it"
  rest "$j" POST "/app/installations/$inst/access_tokens" '{"repositories":["sandbox-a"],"permissions":{"metadata":"read","contents":"read"}}'; must 201
  made_token "$made"
  rest "$made" GET /installation/repositories; expect 200
  rest "$made" GET "/repos/$O/sandbox-b"; expect 404 200
  rest "$made" DELETE /installation/token; must 204
  rest "$made" GET /installation/repositories; expect 401
  rest "$made" DELETE /installation/token; expect 401
  note "REST $API_VERSION: $a: a token with every permission the installation holds, then one asking for more than it holds, and an unknown repository"
  rest "$j" POST "/app/installations/$inst/access_tokens"; must 201
  made_token "$made"
  rest "$made" GET "/installation/repositories?per_page=2"; expect 200
  rest "$made" DELETE /installation/token; must 204
  rest "$j" POST "/app/installations/$inst/access_tokens" '{"permissions":{"administration":"write"}}'; expect 422
  rest "$j" POST "/app/installations/$inst/access_tokens" '{"repositories":["nobody-ghtwin-404"]}'; expect 422
  rest "$j" POST /app/installations/1/access_tokens; expect 404

  note "REST $API_VERSION: $a as its installation (lib.sh's token)"
  rest "$a" GET /installation/repositories; expect 200
  rest "$a" GET "/installation/repositories?per_page=1&page=2"; expect 200
  rest "$a" GET /app; expect 401 403
  rest "$a" GET "/apps/$(_config APP "$1")"; expect 200 404
}

for N in 1 2; do
  if [ "$N" = 1 ]; then API_VERSION=2022-11-28; else API_VERSION=2026-03-10; fi
  app_pass reader
  note "REST $API_VERSION: the App by slug, as a member, the owner, the flagged non-member and no one; the JWT-only operations refused to a user's token and to no credentials"
  for p in alpha admin charlie anon; do rest "$p" GET "/apps/$APP"; done
  rest alpha GET /app; expect 401
  rest anon GET /app; expect 401
  rest alpha GET /app/installations; expect 401
  rest alpha POST /app/installations/1/access_tokens; expect 401
  rest alpha GET /installation/repositories; expect 403 401
  rest alpha DELETE /installation/token; expect 401 403 404
  rest anon DELETE /installation/token; expect 401
  rest invalid GET /installation/repositories; expect 401
  [ -z "${WRITER:-}" ] || app_pass writer
done
API_VERSION=2022-11-28
echo "captured into $CAPTURE_DIR"
