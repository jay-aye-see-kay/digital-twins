# Raw capture library: call real GitHub as a test-org persona and save each
# exchange, unnormalised, as one JSON file. Sourced by the scenario scripts
# next to it. See docs/raw-captures.md.
#
#   . scripts/capture/lib.sh
#   capture_start <scenario>             # output dir: captures/<scenario>/
#   rest <persona> <method> <path> [json-body]   # method may be HEAD
#   gql <persona> <query> [variables-json]   # OPNAME=... sends operationName
#   rest_bg <persona> <method> <path> [json-body]  # in parallel; then `wait`
#   last [jq args...] <filter>           # read the last response body with jq
#   expect <status>...                   # fail unless the last status is one of these
#   note <text>                          # a step marker, saved in order
#   lab_id <persona|org:login> <id>      # an account's GitHub ID (the twin's in a dry run)
#   gh_as <persona> <gh args>...         # the gh command as a persona, not saved
#   login_of <persona>                   # its login
#
# and, of the package registries, reading only (docs/raw-captures.md "Registries"):
#
#   registry <anon|invalid> <GET|HEAD> <container|npm> <path>
#   follow <GET|HEAD> <NNN>              # where exchange NNN redirected to
#   token_says <NNN> [earlier NNN]       # a note on the registry token NNN gave
#   location_says <NNN>                  # a note on NNN's redirect: its URL's times
#
# Which organisation, accounts and Apps these are is configuration, not code:
# CAPTURE_CONFIG names a file like config/example.env, and
# config/ghtwin-lab.env is the default.
#
# Call rest and gql directly, not in $(...): they keep state (the sequence
# number, cached tokens) that a subshell would lose. Read results with last.
#
# Persona tokens come from gh (GH_CONFIG_DIR=$CAPTURE_GH_HOME/<persona>);
# `anon` sends no token and `invalid` a well-formed token GitHub won't know.
# Prefix a call with API_VERSION=... to send another REST API version, or
# API_VERSION= to send none, and with HEADER="Name: value" to send one more
# request header (a conditional request's If-None-Match, say), and with
# ACCEPT=... to send another Accept than application/vnd.github+json (a
# media type, application/vnd.github.v3.diff say).
#
# Apps. `reader-app` and `writer-app` act as the installation of
# the App that CAPTURE_APP_reader or CAPTURE_APP_writer names: the library mints an installation
# token from the App's key in 1Password (`op`), keeps it in memory for the run
# and revokes it when the script exits. `reader-app-jwt` and `writer-app-jwt`
# act as the App itself, with a short-lived App JWT (GET /app,
# /app/installations: the `app` profile). A JWT needs "Authorization: Bearer"
# (the only scheme used here). `writer-app` fails with a clear message until
# the App's item exists.
#
# Tokens and JWTs reach curl on stdin, never on a command line, the key reaches
# openssl as a file descriptor, and the saved request names the persona
# instead of the token. redact.jq also scrubs anything shaped like a GitHub
# token or a JWT, in case a response echoes one.
set -euo pipefail

_CAPTURE_LIB=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
CAPTURE_ROOT=${CAPTURE_ROOT:-$_CAPTURE_LIB/../../captures}
API=https://api.github.com
GIT_WEB=https://github.com # where git clones from and pushes to
CONTAINER=https://ghcr.io
NPM=https://npm.pkg.github.com
DOWNLOADS='^https://([a-z0-9-]+\.)+githubusercontent\.com/' # where a registry may redirect to
CAPTURE_CONFIG=${CAPTURE_CONFIG:-$_CAPTURE_LIB/config/ghtwin-lab.env}
[ -f "$CAPTURE_CONFIG" ] || {
  echo "no capture configuration at $CAPTURE_CONFIG (CAPTURE_CONFIG; see scripts/capture/config/example.env)" >&2
  exit 1
}
# shellcheck source=/dev/null
. "$CAPTURE_CONFIG"

_config() { # <prefix> <name>: the value of CAPTURE_<prefix>_<name>, maybe empty
  local var=CAPTURE_$1_${2//-/_}
  printf '%s' "${!var:-}"
}

login_of() { # <persona>
  local l
  l=$(_config LOGIN "$1")
  [ -n "$l" ] || {
    echo "$CAPTURE_CONFIG names no login for $1 (CAPTURE_LOGIN_$1)" >&2
    return 1
  }
  printf '%s' "$l"
}

_gh_dir() { # <persona>: its gh configuration directory
  local d
  d=$(_config GH "$1")
  printf '%s/%s' "$CAPTURE_GH_HOME" "${d:-$1}"
}

gh_as() { GH_CONFIG_DIR=$(_gh_dir "$1") gh "${@:2}"; }

# Dry run (card 087): with CAPTURE_TWIN set (scripts/capture/dry-run.sh sets
# it), every request goes to a twin on this machine's loopback instead of
# GitHub. Persona tokens are the dry run's own (gho_dry_<persona>, issued by
# dry-run.sh), the Apps sign their JWTs with keys from CAPTURE_TWIN_KEYS (the
# twin's fixtures, never 1Password), `gh` is a function that sends gh to the
# twin (so a script's own gh calls, its precondition and undo, go there too),
# `op` refuses, a pause under 30 s returns at once, and HTTPS goes to a closed port, so
# nothing reaches GitHub even by mistake.
if [ -n "${CAPTURE_TWIN:-}" ]; then
  [[ $CAPTURE_TWIN =~ ^http://127\.0\.0\.1:[0-9]+$ ]] || {
    echo "CAPTURE_TWIN must be http://127.0.0.1:<port> (a twin on loopback), not $CAPTURE_TWIN" >&2
    exit 1
  }
  API=$CAPTURE_TWIN
  GIT_WEB=$CAPTURE_TWIN
  # A twin with no registries (another dry run's) has none here either.
  CONTAINER=${CAPTURE_TWIN_CONTAINER:-} NPM=${CAPTURE_TWIN_NPM:-} DOWNLOADS=
  for _origin in "$CONTAINER" "$NPM"; do
    [[ $_origin =~ ^(http://127\.0\.0\.1:[0-9]+)?$ ]] || {
      echo "a dry run's registry must be http://127.0.0.1:<port>, not $_origin" >&2
      exit 1
    }
  done
  unset GITHUB_TOKEN GH_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN
  export HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 ALL_PROXY=http://127.0.0.1:9 all_proxy=http://127.0.0.1:9
  export NO_PROXY=127.0.0.1 no_proxy=127.0.0.1
  _CAPTURE_GH=${CAPTURE_GH:-$(command -v gh)}
  _CAPTURE_GH_HOME=$(mktemp -d)
  # gh <args>: the persona is GH_CONFIG_DIR's last part (gh_as sets it), as
  # the real gh's per-persona config directories are named.
  gh() {
    local p=${GH_CONFIG_DIR:-}
    p=${p##*/}
    env -u GITHUB_TOKEN -u GH_ENTERPRISE_TOKEN -u GITHUB_ENTERPRISE_TOKEN \
      GH_HOST=github.localhost GH_TOKEN="gho_dry_${p:-none}" GH_CONFIG_DIR="$_CAPTURE_GH_HOME" \
      HTTP_PROXY="$CAPTURE_TWIN" http_proxy="$CAPTURE_TWIN" NO_PROXY= no_proxy= \
      GH_NO_UPDATE_NOTIFIER=1 GH_PROMPT_DISABLED=1 "$_CAPTURE_GH" "$@"
  }
  op() {
    echo "op: not used in a dry run" >&2
    return 1
  }
  # A pause returns at once; a wait of 30 s or more is kept, as it waits out a
  # limit (search's 30 a minute) the twin enforces on its wall clock too.
  sleep() { [ "${1%%.*}" -lt 30 ] || command sleep "$@"; }
fi
API_VERSION=${API_VERSION-2022-11-28}
USER_AGENT=${CAPTURE_USER_AGENT:-api-capture}
declare -A _TOKENS=()
declare -A _TOKEN_AT=()  # when an App token was minted (epoch seconds)
_INSTALLATION_PERSONAS=() # the installation tokens to revoke at exit

capture_start() { # <scenario>
  CAPTURE_DIR="$CAPTURE_ROOT/$1"
  [ ! -e "$CAPTURE_DIR" ] || {
    echo "already captured: $CAPTURE_DIR (move it away to re-run)" >&2
    exit 1
  }
  mkdir -p "$CAPTURE_DIR"
  CAPTURE_SEQ=0
  CAPTURE_TMP=$(mktemp -d)
  trap '_capture_cleanup' EXIT
}

_capture_cleanup() {
  local p
  for p in ${_INSTALLATION_PERSONAS[@]+"${_INSTALLATION_PERSONAS[@]}"}; do
    printf 'header = "Authorization: Bearer %s"\n' "${_TOKENS[$p]}" |
      curl -sS -K - -X DELETE -H "Accept: application/vnd.github+json" -H "User-Agent: $USER_AGENT" \
        -o /dev/null -w "$p installation token revoked: %{http_code}\n" "$API/installation/token" >&2 || true
  done
  rm -rf "${CAPTURE_TMP:-}" "${_CAPTURE_GH_HOME:-}"
}

_b64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }

# _app_ref <reader|writer> <field>: a field of the App's 1Password item.
_app_ref() {
  local item
  item=$(_config APP "$1")
  [ -n "$item" ] || {
    echo "$CAPTURE_CONFIG names no $1 App (CAPTURE_APP_$1)" >&2
    return 1
  }
  if [ -n "${CAPTURE_TWIN:-}" ]; then
    _twin_app_ref "$@"
    return
  fi
  op read "op://$CAPTURE_OP_VAULT/$item/$2" 2>/dev/null || {
    echo "cannot read op://$CAPTURE_OP_VAULT/$item/$2: the item may not exist yet, or 1Password is locked" >&2
    return 1
  }
}

# _twin_app_ref <reader|writer> <field>: in a dry run, the App's client ID
# (which a JWT may name as its issuer), its key (CAPTURE_TWIN_KEYS/<slug>.pem)
# and its installation on the organisation, asked of the twin with a JWT.
_twin_app_ref() {
  local slug
  slug=$(_config APP "$1")
  case $2 in
  app-id) sed -n 's/^client_id=//p' "$CAPTURE_TWIN_KEYS/$slug.env" ;;
  private-key.pem) cat "$CAPTURE_TWIN_KEYS/$slug.pem" ;;
  installation-id)
    local jwt
    jwt=$(_app_jwt "$1") || return 1
    printf 'header = "Authorization: Bearer %s"\n' "$jwt" |
      curl -sS -K - -H "Accept: application/vnd.github+json" "$API/app/installations" |
      jq -er --arg o "$CAPTURE_ORG" '.[] | select(.account.login == $o) | .id'
    ;;
  *) return 1 ;;
  esac
}

# _app_jwt <reader|writer>: print an App JWT (valid 9 minutes).
_app_jwt() {
  local app_id now header payload sig
  app_id=$(_app_ref "$1" app-id) || return 1
  now=$(date +%s)
  header=$(printf '{"alg":"RS256","typ":"JWT"}' | _b64url)
  payload=$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' $((now - 60)) $((now + 540)) "$app_id" | _b64url)
  sig=$(printf '%s.%s' "$header" "$payload" |
    openssl dgst -sha256 -sign <(_app_ref "$1" private-key.pem) -binary | _b64url) || return 1
  printf '%s.%s.%s' "$header" "$payload" "$sig"
}

# _load_app <persona>: persona is <reader|writer>-app or <reader|writer>-app-jwt.
_load_app() {
  local persona=$1 which=${1%%-*} now
  now=$(date +%s)
  # JWTs last 9 minutes and installation tokens an hour: re-mint well before.
  if [ -n "${_TOKENS[$persona]:-}" ]; then
    case $persona in
    *-jwt) [ $((now - ${_TOKEN_AT[$persona]})) -lt 420 ] && return 0 ;;
    *) [ $((now - ${_TOKEN_AT[$persona]})) -lt 3000 ] && return 0 ;;
    esac
  fi
  local jwt
  jwt=$(_app_jwt "$which") || exit 1
  case $persona in
  *-jwt) _TOKENS[$persona]=$jwt ;;
  *)
    local inst resp tok
    inst=$(_app_ref "$which" installation-id) || exit 1
    resp=$(printf 'header = "Authorization: Bearer %s"\n' "$jwt" |
      curl -sS -K - -X POST -H "Accept: application/vnd.github+json" -H "User-Agent: $USER_AGENT" \
        "$API/app/installations/$inst/access_tokens")
    tok=$(jq -r '.token // empty' <<<"$resp")
    [ -n "$tok" ] || {
      echo "could not mint an installation token for $persona: $(jq -r '.message // "no message"' <<<"$resp")" >&2
      exit 1
    }
    _TOKENS[$persona]=$tok
    if ! printf '%s\n' ${_INSTALLATION_PERSONAS[@]+"${_INSTALLATION_PERSONAS[@]}"} | grep -qx "$persona"; then
      _INSTALLATION_PERSONAS+=("$persona")
    fi
    ;;
  esac
  _TOKEN_AT[$persona]=$now
}

_load_token() { # <persona>
  case $1 in
  reader-app | writer-app | reader-app-jwt | writer-app-jwt)
    _load_app "$1"
    return
    ;;
  esac
  if [ -z "${_TOKENS[$1]:-}" ] && [ -n "${CAPTURE_TWIN:-}" ]; then
    _TOKENS[$1]=gho_dry_$1
  fi
  if [ -z "${_TOKENS[$1]:-}" ]; then
    _TOKENS[$1]=$(gh_as "$1" auth token)
  fi
}

# lab_id <persona|org:login> <github-id>: an account's ID, as GitHub gave it,
# or in a dry run the twin's (whose IDs come from its own sequence). Not saved.
lab_id() {
  if [ -z "${CAPTURE_TWIN:-}" ]; then
    echo "$2"
    return
  fi
  case $1 in
  org:*) printf 'header = "Authorization: Bearer gho_dry_admin"\n' | curl -sSf -K - "$API/orgs/${1#org:}" | jq -er .id ;;
  *) printf 'header = "Authorization: Bearer gho_dry_%s"\n' "$1" | curl -sSf -K - "$API/user" | jq -er .id ;;
  esac
}

last() { # [jq args...] <filter>
  jq "$@" "$CAPTURE_LAST"
}

_next() { # <label>: sets CAPTURE_FILE to the next numbered file
  CAPTURE_SEQ=$((CAPTURE_SEQ + 1))
  CAPTURE_FILE=$(printf '%s/%03d-%s.json' "$CAPTURE_DIR" "$CAPTURE_SEQ" "$(printf '%s' "$1" | tr -c 'a-zA-Z0-9\n' '-' | tr -s '-' | sed 's/^-//; s/-$//' | cut -c1-60)")
}

note() { # <text>
  _next "note-$1"
  jq -n --arg text "$1" --arg at "$(date -u +%FT%TZ)" '{kind: "note", text: $text, captured_at: $at}' >"$CAPTURE_FILE"
}

# _send <persona> <method> <url> <label> [body]: one exchange, saved.
# CAPTURE_WRITE_GAP=<seconds> (opt-in; 0 by default): a write (any method but
# GET and HEAD, and a GraphQL mutation) waits until that long after the last
# write, and any answer naming a rate limit (403 or 429) stops the script, so
# its EXIT trap cleans up. The milestone 2 scripts pace themselves (WRITE_GAP)
# and leave it unset.
CAPTURE_WRITE_GAP=${CAPTURE_WRITE_GAP:-0}
_CAPTURE_LAST_WRITE=0
CAPTURE_WRITES=0

_pace_write() { # <method> <url> [body]
  case $1 in GET | HEAD) return 0 ;; esac
  if [[ $2 == */graphql ]] && [[ ${3:-} != '{"query":"mutation'* ]]; then return 0; fi
  CAPTURE_WRITES=$((CAPTURE_WRITES + 1))
  [ "$CAPTURE_WRITE_GAP" -gt 0 ] || return 0
  local now wait
  now=$(date +%s)
  wait=$((_CAPTURE_LAST_WRITE + CAPTURE_WRITE_GAP - now))
  [ "$wait" -le 0 ] || sleep "$wait"
  _CAPTURE_LAST_WRITE=$(date +%s)
}

_send() {
  _next "$4"
  _pace_write "$2" "$3" "${5:-}"
  _exchange "$CAPTURE_FILE" "$@"
  CAPTURE_LAST="$CAPTURE_TMP/$(basename "$CAPTURE_FILE").body"
  CAPTURE_STATUS=$(jq .response.status "$CAPTURE_FILE")
  if [ "$CAPTURE_WRITE_GAP" -gt 0 ] && { [ "$CAPTURE_STATUS" = 403 ] || [ "$CAPTURE_STATUS" = 429 ] || [ "$CAPTURE_STATUS" = 200 ]; } &&
    jq -e '((.message // "") + ([.errors[]?.type // empty] | join(" "))) | test("rate limit|RATE_LIMITED"; "i")' "$CAPTURE_LAST" >/dev/null 2>&1; then
    echo "RATE LIMITED at $CAPTURE_FILE after $CAPTURE_WRITES writes: stopping" >&2
    exit 1
  fi
}

# _exchange <file> <persona> <method> <url> <label> [body]: send one request
# and save it to <file>, using temp files named after it, so exchanges can run
# in parallel (rest_bg). Tokens must already be loaded.
_exchange() {
  local file=$1 persona=$2 method=$3 url=$4 body=${6:-}
  local t
  t="$CAPTURE_TMP/$(basename "$file")"
  local hdr="$t.headers" out="$t.body" req="$t.request"
  local at
  at=$(date -u +%FT%TZ)
  : >"$out" # a 304 has no body, and curl writes no file for it
  local accept=${ACCEPT:-application/vnd.github+json}
  local args=(-sS -K - -D "$hdr" -o "$out"
    -H "Accept: $accept"
    -H "User-Agent: $USER_AGENT")
  # curl -X HEAD would wait for a body that never comes; -I doesn't.
  if [ "$method" = HEAD ]; then args+=(-I); else args+=(-X "$method"); fi
  [ -z "$API_VERSION" ] || args+=(-H "X-GitHub-Api-Version: $API_VERSION")
  [ -z "${HEADER:-}" ] || args+=(-H "$HEADER")
  if [ -n "$body" ]; then
    printf '%s' "$body" >"$req"
    args+=(-H "Content-Type: application/json" --data-binary "@$req")
  else
    : >"$req"
  fi
  {
    case $persona in
    anon) ;;
    invalid) printf 'header = "Authorization: Bearer %s"\n' "ghp_000000000000000000000000000000000000" ;;
    *) printf 'header = "Authorization: Bearer %s"\n' "${_TOKENS[$persona]}" ;;
    esac
  } | curl "${args[@]}" "$url"
  [ "$method" != HEAD ] || : >"$out" # -I writes the headers there too
  # Headers: the last response block (curl -D keeps 1xx blocks too), as
  # ordered [name, value] pairs, names lowercased, values as sent.
  jq -n \
    --arg persona "$persona" --arg method "$method" --arg url "$url" \
    --arg version "$API_VERSION" --arg ua "$USER_AGENT" --arg at "$at" --arg extra "${HEADER:-}" --arg accept "$accept" \
    --rawfile reqbody "$req" --rawfile resbody "$out" --rawfile rawhdr "$hdr" '
    def parse: . as $s | try fromjson catch $s;
    ($rawhdr | gsub("\r"; "") | split("\n\n") | map(select(length > 0)) | last | split("\n")) as $lines
    | {
        kind: "exchange",
        captured_at: $at,
        persona: $persona,
        request: {
          method: $method, url: $url,
          headers: ([["accept", $accept], ["user-agent", $ua]]
                    + (if $version == "" then [] else [["x-github-api-version", $version]] end)
                    + (if $extra == "" then [] else [$extra | capture("^(?<n>[^:]+):[ ]?(?<v>.*)$") | [(.n | ascii_downcase), .v]] end)
                    + (if $persona == "anon" then []
                       elif $persona == "invalid" then [["authorization", "Bearer <an invalid token>"]]
                       else [["authorization", "Bearer <\($persona) token>"]] end)
                    + (if $reqbody == "" then [] else [["content-type", "application/json"]] end)),
          body: (if $reqbody == "" then null else ($reqbody | parse) end)
        },
        response: {
          status: ($lines[0] | split(" ")[1] | tonumber),
          headers: ($lines[1:] | map(select(length > 0) | capture("^(?<n>[^:]+):[ ]?(?<v>.*)$") | [(.n | ascii_downcase), .v])),
          body: (if $resbody == "" then null else ($resbody | parse) end)
        }
      }' | jq -f "$_CAPTURE_LIB/redact.jq" >"$file"
}

expect() { # <status>...
  local s
  for s in "$@"; do [ "$CAPTURE_STATUS" = "$s" ] && return 0; done
  # In a dry run a 501 is the twin saying it doesn't know yet, which is what
  # the capture is for: say so and go on, so the rest is rehearsed too.
  if [ -n "${CAPTURE_TWIN:-}" ] && [ "$CAPTURE_STATUS" = 501 ]; then
    echo "DRY RUN: the twin answers 501 (wanted $*) in $CAPTURE_FILE: $(last -r '.message // .errors[0].message // "not implemented"' 2>/dev/null | cut -c1-200)" >&2
    return 0
  fi
  echo "unexpected status $CAPTURE_STATUS (wanted $*) in $CAPTURE_FILE:" >&2
  last -c . >&2
  exit 1
}

_load() { # <persona>
  case $1 in anon | invalid) ;; *) _load_token "$1" ;; esac
}

rest() { # <persona> <method> <path> [json-body]
  _load "$1"
  _send "$1" "$2" "$API$3" "$1-$2-$3" "${4:-}"
}

# rest_bg: as rest, but in the background, so several requests land in the
# same second. Call `wait` after the batch; last and expect don't apply.
rest_bg() { # <persona> <method> <path> [json-body]
  _load "$1"
  _next "$1-$2-$3"
  _exchange "$CAPTURE_FILE" "$1" "$2" "$API$3" "" "${4:-}" &
}

gql() { # <persona> <query> [variables-json]
  local q=$2 vars=${3:-'{}'} label
  label="$1-graphql-$(printf '%s' "$q" | sed -nE 's/^[[:space:]]*(query|mutation)[[:space:]]+([A-Za-z0-9_]*).*/\2/p' | head -n1)"
  _load "$1"
  _send "$1" POST "$API/graphql" "$label" "$(jq -nc --arg q "$q" --argjson v "$vars" --arg op "${OPNAME:-}" '{query: $q, variables: $v} + (if $op == "" then {} else {operationName: $op} end)')"
}

# The package registries, reading only: anonymous GETs and HEADs, for a probe.
# Each request is one exchange in the format of docs/fidelity.md "A registry's
# exchanges". Only the headers named here are sent: no Accept unless ACCEPT is
# set (ACCEPT='*/*' is what curl sends by itself), and no API version.
#
#   TOKEN_OF=<NNN> registry anon ...     # with the registry token exchange NNN gave
#
# After each, CAPTURE_STATUS (000 if there was no answer), CAPTURE_LAST (the
# redacted body, for `last`), CAPTURE_N (its number, NNN) and CAPTURE_SHA256 (of
# the body's exact bytes).
#
# What is refused, before anything is sent: another method or persona, a token
# for more than pulling one repository, a host that isn't a registry's or
# GitHub's for downloads, and more than REGISTRY_MAX requests. REGISTRY_PAUSE
# seconds are left between two, none is sent again, and a limit stops the script.
#
# Tokens and signed URLs are kept in this shell's memory: curl reads them on
# stdin and its answer comes back through a pipe, so not even a temporary file
# has them. registry.jq redacts them, and what is about to be saved is searched
# for them first.
REGISTRY_MAX=${REGISTRY_MAX:-30}
REGISTRY_PAUSE=${REGISTRY_PAUSE:-2}
REGISTRY_MAX_BYTES=${REGISTRY_MAX_BYTES:-4194304}
REGISTRY_SENT=0
CAPTURE_N=
CAPTURE_SHA256=
_REGISTRY_FAILED=0
declare -A _REGISTRY_TOKENS=() _REGISTRY_LOCATIONS=() _REGISTRY_AT=() # by exchange
_REGISTRY_SECRETS='[]'

_refuse() {
  echo "refused, nothing sent: $1" >&2
  exit 2
}

_registry_jq() { # <filter> [jq args...]: its errors could quote a secret
  jq -L "$_CAPTURE_LIB" "${@:2}" "include \"registry\"; $1" 2>/dev/null
}

registry() { # <anon|invalid> <GET|HEAD> <container|npm> <path>
  local origin
  case $3 in
  container)
    origin=$CONTAINER
    [[ $4 =~ ^/token\?service=ghcr\.io\&scope=repository:[a-z0-9._/-]+:pull$ ||
      ($4 =~ ^/v2/[A-Za-z0-9._:/?=\&-]*$ && $4 != *scope=* && $4 != *..*) ]] ||
      _refuse "$4 is neither /v2/ nor a token to pull with"
    ;;
  npm)
    origin=$NPM
    [[ $4 =~ ^/[A-Za-z0-9@%._:/-]*$ && $4 != *..* ]] || _refuse "$4 isn't a package's path"
    ;;
  *) _refuse "no registry is called $3" ;;
  esac
  [ -n "$origin" ] || _refuse "this twin has no $3 registry"
  _registry_send "$1" "$2" "$origin$4" "$1-$2-$3-$4" ""
}

redirected() { [ -n "${_REGISTRY_LOCATIONS[$1]:-}" ]; } # <NNN>
gave_token() { [ -n "${_REGISTRY_TOKENS[$1]:-}" ]; }    # <NNN>
# age_of <NNN>: seconds since it was asked.
age_of() { echo $(($(date +%s) - $(jq -n --arg at "${_REGISTRY_AT[$1]}" '$at | fromdate'))); }

# follow sends no credential, as a client that leaves the host doesn't. A host
# that isn't expected is noted and not asked.
follow() { # <GET|HEAD> <NNN>
  redirected "$2" || _refuse "exchange $2 redirected nowhere"
  local url=${_REGISTRY_LOCATIONS[$2]} host
  if ! _registry_host "$url"; then
    host=${url#*://}
    host=${host%%[/?#]*}
    [[ $host =~ ^[A-Za-z0-9.:-]+$ ]] || host="one that isn't a plain name"
    note "$2's redirect wasn't followed: its host isn't expected ($host)"
    return 1
  fi
  ACCEPT='*/*' TOKEN_OF='' _registry_send anon "$1" "$url" "anon-$1-follow-$2" signed
}

_registry_host() { # <url>: may it be asked?
  [ -z "$CONTAINER" ] || [[ $1 != "$CONTAINER"/* ]] || return 0
  [ -z "$NPM" ] || [[ $1 != "$NPM"/* ]] || return 0
  [ -n "$DOWNLOADS" ] && [[ $1 =~ $DOWNLOADS ]]
}

_registry_send() { # <persona> <method> <url> <label> <signed, or nothing>
  local url=$3 said= token= accept=null asks=false signed=false
  [[ $- != *x* ]] || _refuse "a trace (set -x) would print the tokens"
  case $1 in anon | invalid) ;; *) _refuse "a registry is asked as anon or invalid, not $1" ;; esac
  case $2 in GET | HEAD) ;; *) _refuse "$2 isn't a read" ;; esac
  [[ $url != *[[:space:][:cntrl:]]* ]] && _registry_host "$url" || _refuse "that host isn't a registry's"
  [ "$REGISTRY_SENT" -lt "$REGISTRY_MAX" ] || _refuse "$REGISTRY_SENT requests are sent, and $REGISTRY_MAX is the most"
  if [ "$1" = invalid ]; then
    [ -z "${TOKEN_OF:-}" ] || _refuse "invalid has a token of its own"
    token=ghp_000000000000000000000000000000000000 said="Bearer <an invalid token>"
  elif [ -n "${TOKEN_OF:-}" ]; then
    token=${_REGISTRY_TOKENS[$TOKEN_OF]:-} said="Bearer <the token of $TOKEN_OF>"
    [ -n "$token" ] || _refuse "exchange $TOKEN_OF gave no token"
    [[ $url == "$CONTAINER"/* ]] || _refuse "a container registry's token is for it alone"
  fi
  [[ $url != "$CONTAINER"/token\?* ]] || asks=true
  [ -z "$5" ] || signed=true
  local args=(-H "User-Agent: $USER_AGENT")
  if [ -n "${ACCEPT:-}" ]; then
    args+=(-H "Accept: $ACCEPT")
    accept=$(jq -n --arg a "$ACCEPT" '$a')
  else
    args+=(-H "Accept:") # or curl sends its own
  fi
  if [ "$2" = HEAD ]; then args+=(-I); else args+=(--max-filesize "$REGISTRY_MAX_BYTES"); fi

  [ "$REGISTRY_SENT" = 0 ] || sleep "$REGISTRY_PAUSE"
  REGISTRY_SENT=$((REGISTRY_SENT + 1))
  _next "$4"
  CAPTURE_N=$(printf '%03d' "$CAPTURE_SEQ")
  CAPTURE_LAST=$CAPTURE_TMP/$CAPTURE_N.body
  CAPTURE_SHA256=
  local at raw doc meta escaped rc=0
  at=$(date -u +%FT%TZ)
  escaped=${url//\\/\\\\}
  escaped=${escaped//\"/\\\"}
  raw=$({
    printf 'url = "%s"\n' "$escaped"
    [ -z "$token" ] || printf 'header = "Authorization: Bearer %s"\n' "$token"
  } | curl -q -s -i -K - --globoff --path-as-is --suppress-connect-headers --proto "=${url%%:*}" --max-redirs 0 \
    --connect-timeout 15 --max-time 60 "${args[@]}" 2>/dev/null | base64 | tr -d '\n') || rc=$?
  if [ "$rc" != 0 ]; then
    # 63 is an answer larger than REGISTRY_MAX_BYTES.
    CAPTURE_STATUS=000
    echo null >"$CAPTURE_LAST"
    jq -n --arg text "no answer kept to $4: curl's exit $rc" --arg at "$at" '{kind: "note", text: $text, captured_at: $at}' >"$CAPTURE_FILE"
    echo "$CAPTURE_N 000 $4 (curl's exit $rc)" >&2
    [ "$rc" = 63 ] || _REGISTRY_FAILED=$((_REGISTRY_FAILED + 1))
    [ "$_REGISTRY_FAILED" -lt 2 ] || {
      echo "two requests had no answer: stopping" >&2
      exit 1
    }
    return 0
  fi
  meta=$(jq -n --arg persona "$1" --arg method "$2" --arg at "$at" --arg ua "$USER_AGENT" --arg said "$said" --arg n "$CAPTURE_N" \
    --argjson accept "$accept" --argjson asks "$asks" --argjson signed "$signed" \
    '{persona: $persona, method: $method, at: $at, user_agent: $ua, accept: $accept, number: $n, asks_token: $asks, signed: $signed,
      authorization: (if $said == "" then null else $said end)}')
  doc=$(_registry_jq '{meta: $meta, url: $url, raw: $raw, secrets: ($secrets | fromjson)} | exchange' -nc --argjson meta "$meta" \
    --rawfile url <(printf '%s' "$url") --rawfile raw <(printf '%s' "$raw") --rawfile secrets <(printf '%s' "$_REGISTRY_SECRETS")) || {
    echo "the answer $CAPTURE_N couldn't be read, so it isn't saved: stopping" >&2
    exit 1
  }
  _REGISTRY_SECRETS=$(_of "$doc" -c .secrets) || exit 1 # an "if" around the caller turns set -e off
  _REGISTRY_TOKENS[$CAPTURE_N]=$(_of "$doc" -r '.token // empty')
  _REGISTRY_AT[$CAPTURE_N]=$at
  local location
  location=$(_of "$doc" -r '.location // empty')
  [[ $location != /* || $location == //* ]] || location=$(printf '%s' "$url" | sed -E 's|^(https?://[^/]*).*|\1|')$location
  _REGISTRY_LOCATIONS[$CAPTURE_N]=$location
  CAPTURE_STATUS=$(_of "$doc" .status)
  [ "$2" = HEAD ] || CAPTURE_SHA256=$(printf '%s' "$raw" | base64 -d | tail -c "+$(($(_of "$doc" .head_bytes) + 1))" | openssl dgst -sha256 -r | cut -d' ' -f1)
  # What has the digest it goes by was fixed when it was pushed, so no address in
  # it is the caller's. The hash is the one made here, of the exact bytes.
  local saved pushed
  pushed=$(_of "$doc" --arg digest "sha256:$CAPTURE_SHA256" '.digests | any(. == $digest)') || exit 1
  saved=$(_of "$doc" .saved | jq --argjson pushed "$pushed" -f "$_CAPTURE_LIB/redact.jq") || exit 1
  _registry_clean "$saved"
  printf '%s\n' "$saved" >"$CAPTURE_FILE"
  jq .response.body "$CAPTURE_FILE" >"$CAPTURE_LAST"
  echo "$CAPTURE_N $CAPTURE_STATUS $4" >&2
  [ -z "${CAPTURE_TWIN:-}" ] || [ "$CAPTURE_STATUS" != 501 ] || echo "DRY RUN: the twin answers 501 in $CAPTURE_FILE" >&2
  if [ "$CAPTURE_STATUS" = 429 ] || { [ "$CAPTURE_STATUS" -ge 400 ] &&
    jq -e '(.response.headers | any(.[0] == "retry-after")) or (.response.body | tostring | test("TOOMANYREQUESTS|rate limit"; "i"))' "$CAPTURE_FILE" >/dev/null; }; then
    echo "a limit at $CAPTURE_FILE after $REGISTRY_SENT requests: stopping" >&2
    exit 4
  fi
}

_of() { printf '%s' "$1" | jq "${@:2}"; } # <json> [jq args...] <filter>

# _registry_clean <text>: stop unless none of the secrets so far is in it.
_registry_clean() {
  [ "$_REGISTRY_SECRETS" != '[]' ] || return 0
  local rc=0
  grep -qF -f <(printf '%s' "$_REGISTRY_SECRETS" | jq -r '.[]') <(printf '%s\n' "$1") || rc=$?
  [ "$rc" = 1 ] || { # 0 is found, and more is a search that failed
    echo "a token or a signature is still in what $CAPTURE_N would save, so it isn't saved: stopping" >&2
    exit 1
  }
}

_registry_note() { # <text>
  _registry_clean "$1"
  note "$1"
  echo "    $1" >&2
}

token_says() { # <NNN> [earlier NNN]
  local url
  url=$(jq -r .request.url "$CAPTURE_DIR/$1"-*.json)
  url=${url#*scope=repository:}
  _registry_note "the token of $1: $(_registry_jq '{token: $t, earlier: (if $e == "" then null else $e end), repository: $r, now: ($at | fromdate)} | describe_token' -nr \
    --arg r "${url%:pull}" --arg at "${_REGISTRY_AT[$1]}" \
    --rawfile t <(printf '%s' "${_REGISTRY_TOKENS[$1]}") --rawfile e <(printf '%s' "${2:+${_REGISTRY_TOKENS[$2]}}"))"
}

location_says() { # <NNN>
  _registry_note "$1 redirected: $(_registry_jq '{location: $l, now: ($at | fromdate)} | describe_location' -nr --arg at "${_REGISTRY_AT[$1]}" \
    --rawfile l <(printf '%s' "${_REGISTRY_LOCATIONS[$1]}"))"
}
