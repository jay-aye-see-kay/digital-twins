# shellcheck shell=bash disable=SC2034,SC1007
# What every capture plan stands on: a plan says who it needs, what it costs
# and what it makes, and this holds it to that. Sourced by the plans next to
# it, after which a plan is (docs/capture-plans.md has the rules):
#
#   plan <reads|creates> <title>    # what it is; its name is the file's
#   needs <role|App>...             # who it needs, from the configuration
#   wants <text>                    # a precondition a person checks
#   budget <requests> <writes>      # the most it sends, its undoing included
#   creates <text>; leaves <text>   # what it makes, and what is there after
#   touches <regexp>                # a path it may write to outside the repository
#   start                           # checks all that and opens the capture
#   step <label> <questions> <cause>  # a step, and the open questions it settles
#
# and then, for each exchange, saved as lib.sh saves it:
#
#   ask <role> <method> <path> [body]   # one request, counted and paced
#   askq <role> <query> [variables]     # one GraphQL request
#   must <status>... || return 0        # what the rest of a step stands on
#   pick <jq filter>                    # sets PICK from the last answer
#   undo <role> <method> <path> [body]  # what takes back what was just made
#   by_hand <questions> <text>          # what no API does
#
# Nothing here reaches GitHub unless PLAN_GO names the plan and CAPTURE_CONFIG
# an account. A plan stops at the first answer that looks like a limit or a
# flag, and then sends nothing more, its undoing neither: that is kept for
# undo.sh, to run when the account is clear.
_PLAN_LIB=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
PLAN_NAME=$(basename "$0" .sh)
_PLAN_CONFIG=${CAPTURE_CONFIG:-} # as given: a plan has no default account
. "$_PLAN_LIB/../lib.sh"
PLAN_ROLES=()
PLAN_WANTS=()
PLAN_TOUCHES=()
PLAN_CREATES=nothing
PLAN_LEAVES=nothing
declare -A _PLAN_HEARD=() # the deliveries `heard` has read
PLAN_READ_GAP=${PLAN_READ_GAP:-3}    # seconds between any two requests
PLAN_WRITE_GAP=${PLAN_WRITE_GAP:-30} # seconds between any two writes
[ "$PLAN_READ_GAP" -ge 3 ] && [ "$PLAN_WRITE_GAP" -ge 30 ] || {
  echo "a plan is never faster than 3 s a request and 30 s a write" >&2
  exit 2
}

plan() { PLAN_KIND=$1 PLAN_TITLE=$2; }
needs() { PLAN_ROLES+=("$@"); }
wants() { PLAN_WANTS+=("$1"); }
budget() { PLAN_REQUESTS=$1 PLAN_WRITES=$2; }
creates() { PLAN_CREATES=$1; }
leaves() { PLAN_LEAVES=$1; }
touches() { PLAN_TOUCHES+=("$1"); }

# _describe: the plan as `list.sh` and a run print it, in one JSON object.
_describe() {
  jq -nc --arg name "$PLAN_NAME" --arg kind "$PLAN_KIND" --arg title "$PLAN_TITLE" \
    --argjson requests "$PLAN_REQUESTS" --argjson writes "$PLAN_WRITES" \
    --argjson read_gap "$PLAN_READ_GAP" --argjson write_gap "$PLAN_WRITE_GAP" \
    --arg roles "${PLAN_ROLES[*]}" --arg creates "$PLAN_CREATES" --arg leaves "$PLAN_LEAVES" \
    '{name: $name, kind: $kind, title: $title, roles: ($roles | split(" ")), requests: $requests, writes: $writes,
      minutes: ((($requests - $writes) * $read_gap + $writes * $write_gap) / 60 | ceil),
      creates: $creates, leaves: $leaves, wants: $ARGS.positional}' \
    --args ${PLAN_WANTS[@]+"${PLAN_WANTS[@]}"}
}

start() {
  if [ "$PLAN_KIND" = reads ] && [ "$PLAN_WRITES" != 0 ]; then
    echo "$PLAN_NAME says it only reads, and that it writes $PLAN_WRITES times" >&2
    exit 2
  fi
  if [ -n "${PLAN_DESCRIBE:-}" ]; then
    _describe
    exit 0
  fi
  if [ -z "${CAPTURE_TWIN:-}" ]; then
    [ -n "$_PLAN_CONFIG" ] && [ "${PLAN_GO:-}" = "$PLAN_NAME" ] || {
      _describe | jq . >&2
      echo "this would call GitHub. To run it: CAPTURE_CONFIG=<a configuration> PLAN_GO=$PLAN_NAME $0" >&2
      echo "to try it on a twin: scripts/capture/plans/dry-run.sh $PLAN_NAME" >&2
      exit 2
    }
  fi
  local role missing=()
  for role in "${PLAN_ROLES[@]}"; do
    case $role in
    anon) ;;
    *-app | *-app-jwt) [ -n "$(_config APP "${role%%-*}")" ] || missing+=("$role (CAPTURE_APP_${role%%-*})") ;;
    *_URL | *_REPO | *_REPO_B) [ -n "${!role:-}" ] || missing+=("$role") ;;
    *) [ -n "$(_config LOGIN "$role")" ] || missing+=("$role (CAPTURE_LOGIN_$role)") ;;
    esac
  done
  [ ${#missing[@]} = 0 ] || {
    echo "$PLAN_NAME needs what $CAPTURE_CONFIG hasn't: ${missing[*]}" >&2
    exit 2
  }
  # In place of lib.sh's, whose _send calls it before each exchange.
  _pace_write() { _plan_pace "$@"; }
  export CAPTURE_REDACT_EMAILS=1
  O=$CAPTURE_ORG
  R=/repos/$O/$CAPTURE_REPO
  RUN=$(date -u +%Y%m%dT%H%M%SZ)
  TAG=cap-$(printf '%s' "$RUN" | tr 'A-Z' 'a-z')
  PLAN_SENT=0 PLAN_WROTE=0 PLAN_HALTED= PLAN_UNDOING= PLAN_SKIPPED=0 PLAN_REFUSED=0
  _PLAN_LAST=0 _PLAN_LAST_WRITE=0
  _PLAN_UNDO=()
  capture_start "$RUN-plan-$PLAN_NAME"
  PLAN_UNDO_DIR=${CAPTURE_UNDO_DIR:-$_PLAN_LIB/../../../.capture-undo}
  trap _plan_end EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  echo "== $PLAN_NAME: at most $PLAN_REQUESTS requests, $PLAN_WRITES of them writes" >&2
}

step() { # <label> <questions> <cause>
  PLAN_STEP=$1
  note "step $1 (${2:-no question}): $3"
  echo "-- $1 [$2] $3" >&2
}

# by_hand <questions> <what a person does> [actor, type, payload]: waits for
# them. A dry run leaves it out, unless it is told the event that a twin is
# given instead.
by_hand() {
  note "by hand (${1:-no question}): $2"
  echo "-- by hand [$1] $2" >&2
  if [ -n "${CAPTURE_TWIN:-}" ]; then
    [ $# = 5 ] || return 1
    j --arg a "$3" --arg t "$4" --argjson p "$5" '{actor: $a, type: $t, payload: $p}' |
      curl -sS --fail-with-body -o "$CAPTURE_TMP/by_hand" --data-binary @- "$CAPTURE_TWIN/_twin/events" && return 0
    cat "$CAPTURE_TMP/by_hand" >&2
    exit 1
  fi
  local reply
  read -r -p "   done? (y, or n to leave it out) " reply </dev/tty
  [ "$reply" = y ]
}

# _is_write <method> <url> [body]
_is_write() {
  case $1 in GET | HEAD) return 1 ;; esac
  [[ $2 != */graphql ]] || [[ ${3:-} == '{"query":"mutation'* ]]
}

# _spend <requests> <writes>: count them before they are sent, or stop. What
# is left over always covers undoing what was made so far.
_spend() {
  local owed=${#_PLAN_UNDO[@]}
  [ -z "$PLAN_UNDOING" ] || owed=0
  if [ $((PLAN_SENT + $1 + owed)) -gt "$PLAN_REQUESTS" ] || [ $((PLAN_WROTE + $2 + owed * ($2 > 0))) -gt "$PLAN_WRITES" ]; then
    echo "OVER BUDGET at step ${PLAN_STEP:-0}: $PLAN_SENT requests and $PLAN_WROTE writes sent, $owed to undo, of $PLAN_REQUESTS and $PLAN_WRITES" >&2
    exit 3
  fi
  PLAN_SENT=$((PLAN_SENT + $1)) PLAN_WROTE=$((PLAN_WROTE + $2))
  [ -z "${CAPTURE_TWIN:-}" ] || return 0
  local now wait
  now=$(date +%s)
  wait=$((_PLAN_LAST + PLAN_READ_GAP - now))
  [ "$2" = 0 ] || [ $((_PLAN_LAST_WRITE + PLAN_WRITE_GAP - now)) -le "$wait" ] || wait=$((_PLAN_LAST_WRITE + PLAN_WRITE_GAP - now))
  [ "$wait" -le 0 ] || sleep "$wait"
  _PLAN_LAST=$(date +%s)
  [ "$2" = 0 ] || _PLAN_LAST_WRITE=$_PLAN_LAST
}

_plan_pace() {
  if _is_write "$@"; then _spend 1 1; else _spend 1 0; fi
}

_halt() { # <why>
  PLAN_HALTED=$1
  echo "STOPPED at step ${PLAN_STEP:-0}: $1. Nothing more is sent. Leave the account alone for a day, look at its profile while logged out, then undo" >&2
  exit 4
}

# _watch <role>: stop on an answer that looks like a limit or a flag, and
# before an account's hourly limit runs low for whatever else it does.
_watch() {
  local why
  why=$(jq -r --arg suspended "${PLAN_EXPECT_SUSPENDED:-}" '
    .response as $r
    | ($r.headers | map({(.[0]): .[1]}) | add // {}) as $h
    | (if ($r.body | type) == "object" then (($r.body.message // "" | tostring) + " " + ([$r.body.errors[]? | objects | (.type // "", .message // "")] | map(tostring) | join(" "))) else "" end) as $say
    | (if $suspended != "" then "rate limit|RATE_LIMITED|abuse|spam|flagged" else "rate limit|RATE_LIMITED|abuse|spam|flagged|suspended" end) as $bad
    | if $r.status == 429 or ($r.status >= 400 and $h["retry-after"]) then "a limit (\($r.status) \($say))"
      elif ($r.status >= 400 or ($r.body | type == "object" and has("errors"))) and ($say | test($bad; "i")) then "\($r.status) \($say)"
      elif ($h["x-ratelimit-remaining"] // null) and (($h["x-ratelimit-remaining"] | tonumber) * 10 < ($h["x-ratelimit-limit"] | tonumber)) then "under a tenth of the hourly limit is left (\($h["x-ratelimit-remaining"]))"
      else empty end' "$CAPTURE_FILE")
  [ -z "$why" ] || _halt "$1: $why"
  if [ "$CAPTURE_STATUS" = 401 ] && [ -z "${PLAN_EXPECT_401:-}" ] && [ "$1" != anon ]; then
    _halt "$1's credential is refused"
  fi
  if [ "$CAPTURE_STATUS" -ge 400 ] || last -e 'type == "object" and has("errors")' >/dev/null 2>&1; then
    local say
    say=$(last -r 'if type == "object" then (.message // "") + " " + (if (.errors | type) == "array" then [.errors[] | if type == "object" then (.message // .code // "" | tostring) else tostring end] | join("; ") else (.errors // "" | tostring) end) else tostring end' 2>/dev/null | tr '\n' ' ' | cut -c1-200)
    echo "   $CAPTURE_STATUS $1 ${PLAN_ASKED:-}: $say" >&2
    if [ "$CAPTURE_STATUS" = 501 ] || last -e '[.errors[]? | objects | select(.type == "NOT_IMPLEMENTED" or .extensions.code == "NOT_IMPLEMENTED")] | length > 0' >/dev/null 2>&1; then PLAN_REFUSED=$((PLAN_REFUSED + 1)); fi
  fi
}

_role_check() { # <role>: the plan said it needs them
  local r
  for r in anon "${PLAN_ROLES[@]}"; do [ "$r" != "$1" ] || return 0; done
  echo "$PLAN_NAME doesn't say it needs $1" >&2
  exit 2
}

# _load_once <role>: an App's token is made and revoked by requests of their own.
_load_once() {
  _role_check "$1"
  case $1 in *-app) [ -n "${_TOKENS[$1]:-}" ] || _spend 2 0 ;; esac
  _load "$1"
}

ask() { # <role> <method> <path> [body]
  local t ok=
  if _is_write "$2" "$3" && [ -z "$PLAN_UNDOING" ]; then
    [ "$PLAN_KIND" = creates ] || { echo "$PLAN_NAME only reads, and would $2 $3" >&2; exit 2; }
    [[ $3 == "$R"/* ]] && ok=1
    for t in ${PLAN_TOUCHES[@]+"${PLAN_TOUCHES[@]}"}; do [[ $3 =~ ^$t ]] && ok=1; done
    [ -n "$ok" ] || { echo "$PLAN_NAME doesn't say it touches $3" >&2; exit 2; }
  fi
  _load_once "$1"
  PLAN_ASKED="$2 $3"
  rest "$@"
  _watch "$1"
  # What is deleted already needs no undoing.
  if [ "$2" = DELETE ] && [ -z "$PLAN_UNDOING" ] && [[ $CAPTURE_STATUS == 2* ]]; then
    local i
    for i in "${!_PLAN_UNDO[@]}"; do
      [ "$(jq -r '.[1] + " " + .[2]' <<<"${_PLAN_UNDO[$i]}")" != "$2 $3" ] || unset "_PLAN_UNDO[$i]"
    done
    _PLAN_UNDO=(${_PLAN_UNDO[@]+"${_PLAN_UNDO[@]}"})
  fi
}

askq() { # <role> <query> [variables]
  if [[ $2 == mutation* ]] && [ "$PLAN_KIND" != creates ]; then
    echo "$PLAN_NAME only reads, and would send a mutation" >&2
    exit 2
  fi
  _load_once "$1"
  PLAN_ASKED="graphql ${2:0:60}"
  gql "$@"
  _watch "$1"
}

must() { # <status>...
  local s
  for s in "$@"; do [ "$CAPTURE_STATUS" != "$s" ] || return 0; done
  if [ -n "${CAPTURE_TWIN:-}" ] && [ "$CAPTURE_STATUS" = 501 ]; then
    PLAN_SKIPPED=$((PLAN_SKIPPED + 1))
    echo "   (the twin refuses this by name: the rest of the step is left out)" >&2
    return 1
  fi
  echo "unexpected status $CAPTURE_STATUS (wanted $*) at step ${PLAN_STEP:-0}, in $CAPTURE_FILE" >&2
  exit 1
}

pick() { # <jq args and filter>: PICK is the value, or empty
  PICK=$(last -r "$@" 2>/dev/null) || PICK=
  [ "$PICK" != null ] || PICK=
  [ -n "$PICK" ]
}

j() { jq -nc "$@"; }

# undo <role> <method> <path> [body]: last in, first out, when the plan ends.
undo() {
  _PLAN_UNDO+=("$(j '$ARGS.positional' --args "$@")")
}

# _undo_all: what's left in _PLAN_UNDO afterwards couldn't be undone.
_undo_all() {
  local left=() i entry args
  PLAN_UNDOING=1
  [ ${#_PLAN_UNDO[@]} = 0 ] || note "teardown"
  for ((i = ${#_PLAN_UNDO[@]} - 1; i >= 0; i--)); do
    entry=${_PLAN_UNDO[$i]}
    mapfile -t args < <(jq -r '.[]' <<<"$entry")
    ask "${args[@]}"
    case $CAPTURE_STATUS in
    2* | 404 | 410) ;;
    422) [ "${args[1]}" = DELETE ] || [[ ${args[2]} == */pulls/* ]] || left+=("$entry") ;; # a ref that is gone, a pull request that merged
    501) # the twin's own limit, which dry-run.sh doesn't blame on the plan
      if [ -n "${CAPTURE_TWIN:-}" ]; then echo "${args[2]}" >>"$PLAN_UNDO_DIR/not-implemented"; else left+=("$entry"); fi ;;
    *) left+=("$entry") ;;
    esac
    unset "_PLAN_UNDO[$i]"
  done
  _PLAN_UNDO=(${left[@]+"${left[@]}"})
}

_plan_end() {
  local rc=$? file
  trap '' INT TERM
  trap - EXIT
  set +e
  if [ -z "$PLAN_HALTED" ]; then
    # In a subshell, so that a stop while undoing still ends here: it says on
    # its last line how far it got.
    file=$CAPTURE_TMP/undone
    (trap '_undo_state >"$file"' EXIT; _undo_all)
    [ $? = 0 ] || rc=1
    { read -r PLAN_SENT; read -r PLAN_WROTE; read -r PLAN_REFUSED; mapfile -t _PLAN_UNDO; } <"$file"
  fi
  if [ ${#_PLAN_UNDO[@]} != 0 ]; then
    mkdir -p "$PLAN_UNDO_DIR"
    file=$PLAN_UNDO_DIR/$RUN-$PLAN_NAME.jsonl
    printf '%s\n' "${_PLAN_UNDO[@]}" >"$file"
    echo "left behind (${#_PLAN_UNDO[@]}): when the account is clear, scripts/capture/plans/undo.sh $file" >&2
    rc=${rc/#0/1}
  fi
  if [ -z "$PLAN_HALTED" ]; then _capture_cleanup; else rm -rf "${CAPTURE_TMP:-}" "${_CAPTURE_GH_HOME:-}"; fi
  echo "$PLAN_NAME: $PLAN_SENT of $PLAN_REQUESTS requests, $PLAN_WROTE of $PLAN_WRITES writes, $PLAN_REFUSED not implemented, $PLAN_SKIPPED steps cut short" >&2
  if [ -n "${PLAN_SUMMARY:-}" ]; then
    j --arg n "$PLAN_NAME" --argjson s "$PLAN_SENT" --argjson w "$PLAN_WROTE" --argjson x "$PLAN_REFUSED" --argjson c "$PLAN_SKIPPED" \
      '{name: $n, requests: $s, writes: $w, not_implemented: $x, cut_short: $c}' >>"$PLAN_SUMMARY"
  fi
  exit "$rc"
}

_undo_state() {
  printf '%s\n' "$PLAN_SENT" "$PLAN_WROTE" "$PLAN_REFUSED"
  [ ${#_PLAN_UNDO[@]} = 0 ] || printf '%s\n' "${_PLAN_UNDO[@]}"
}

# Fixtures. Each makes one thing whose name starts with $TAG, says how to undo
# it, and fails the step (|| return 0) where the twin refuses it.

main_tip() { # sets BASE_SHA, once
  [ -n "${BASE_SHA:-}" ] || {
    ask "${1:-owner}" GET "$R/git/ref/heads/main"
    must 200 || return 1
    BASE_SHA=$(last -r .object.sha)
  }
}

branch() { # <role> <name after TAG> [sha]: sets BRANCH
  BRANCH=$TAG-$2
  [ -n "${3:-}" ] || main_tip "$1" || return 1
  ask "$1" POST "$R/git/refs" "$(j --arg r "refs/heads/$BRANCH" --arg s "${3:-$BASE_SHA}" '{ref: $r, sha: $s}')"
  must 201 || return 1
  undo owner DELETE "$R/git/refs/heads/$BRANCH"
}

put_file() { # <role> <branch> <path> <text> [message]: sets SHA, unless it is refused
  ask "$1" PUT "$R/contents/$3" "$(j --arg b "$2" --arg c "$(printf '%s\n' "$4" | base64 | tr -d '\n')" --arg m "${5:-Capture $3}" '{message: $m, branch: $b, content: $c}')"
  pick .commit.sha && SHA=$PICK || SHA=
}

open_pull() { # <role> <name after TAG> <base branch> [body]: a branch with one file, and its pull request: PR, SHA, BRANCH
  branch "$1" "$2" || return 1
  put_file "$1" "$BRANCH" "$TAG/$2.txt" "$2"
  must 201 || return 1
  ask "$1" POST "$R/pulls" "$(j --arg t "Capture $2" --arg h "$BRANCH" --arg b "$3" --arg d "${4:-Opened by a capture.}" '{title: $t, head: $h, base: $b, body: $d}')"
  must 201 || return 1
  PR=$(last -r .number)
  PR_ID=$(last -r .node_id)
  undo "$1" PATCH "$R/pulls/$PR" '{"state":"closed"}'
}

ruleset() { # <name after TAG> <branch name or pattern> <rules> [bypass actors] [enforcement] [branch|tag]: sets RULESET
  local kind=${6:-branch} prefix=refs/heads/
  [ "$kind" = branch ] || prefix=refs/tags/
  ask owner POST "$R/rulesets" "$(j --arg n "$TAG-$1" --arg ref "$prefix$2" --argjson rules "$3" --argjson bypass "${4:-[]}" --arg e "${5:-active}" --arg k "$kind" \
    '{name: $n, target: $k, enforcement: $e, conditions: {ref_name: {include: [$ref], exclude: []}}, rules: $rules, bypass_actors: $bypass}')"
  must 201 || return 1
  RULESET=$(last -r .id)
  undo owner DELETE "$R/rulesets/$RULESET"
}

post_status() { # <role> <sha> <state> [context]
  ask "$1" POST "$R/statuses/$2" "$(j --arg s "$3" --arg c "${4:-cap/test}" '{state: $s, context: $c}')"
}

hook() { # <event>...: a webhook of the repository's own, whose deliveries `heard` reads: sets HOOK
  ask owner POST "$R/hooks" "$(j --arg u "$CAPTURE_HOOK_URL" '{name: "web", active: true, events: $ARGS.positional, config: {url: $u, content_type: "json"}}' --args "$@")"
  must 201 || return 1
  HOOK=$(last -r .id)
  undo owner DELETE "$R/hooks/$HOOK"
}

settle() { # let what was just caused be sent: GitHub's is not said to take any time in particular
  if [ -n "${CAPTURE_TWIN:-}" ]; then
    curl -sS -o /dev/null -d '{"settled":true,"timeout":20}' "$CAPTURE_TWIN/_twin/webhooks/wait"
  else
    sleep "${1:-20}"
  fi
}

# heard: read each delivery of $HOOK since the last time, oldest first,
# whole. Costs one request and one a delivery. app_heard reads those of the
# writer App's webhook of the events named, or of all.
heard() { _heard "$R/hooks/$HOOK/deliveries" owner "$@"; }
app_heard() { _heard /app/hook/deliveries writer-app-jwt "$@"; }
_heard() { # <path> <role> [event]...
  local path=$1 role=$2 ids id
  shift 2
  settle
  ask "$role" GET "$path?per_page=50"
  [ "$CAPTURE_STATUS" = 200 ] || return 0
  ids=$(last -r --arg only "$*" 'reverse | .[] | select($only == "" or (.event | IN($only | split(" ")[]))) | .id')
  for id in $ids; do
    [ -z "${_PLAN_HEARD[$id]:-}" ] || continue
    _PLAN_HEARD[$id]=1
    ask "$role" GET "$path/$id"
  done
}

# git_as <role> <directory> <git args>: git over HTTPS, saved as a note with
# its output. A push counts as a write and three requests, anything else that
# reaches the remote as three requests. The token reaches git in its
# environment, never on its command line.
git_as() {
  local role=$1 dir=$2 out rc host=https://github.com auth
  shift 2
  [ -z "${CAPTURE_TWIN:-}" ] || host=$CAPTURE_TWIN
  _load_once "$role"
  case $1 in
  push) _spend 3 1 ;;
  clone | fetch | ls-remote) _spend 3 0 ;;
  esac
  auth=$(printf 'x-access-token:%s' "${_TOKENS[$role]}" | base64 | tr -d '\n')
  rc=0
  out=$(cd "$dir" && GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null GIT_TERMINAL_PROMPT=0 \
    GIT_AUTHOR_NAME="Capture" GIT_AUTHOR_EMAIL="capture@example.com" GIT_COMMITTER_NAME="Capture" GIT_COMMITTER_EMAIL="capture@example.com" \
    GIT_CONFIG_COUNT=2 GIT_CONFIG_KEY_0=http.extraHeader GIT_CONFIG_VALUE_0="Authorization: Basic $auth" \
    GIT_CONFIG_KEY_1=url."$host/".insteadOf GIT_CONFIG_VALUE_1=remote: \
    git "$@" 2>&1) || rc=$?
  note "git as $role: git $1 (exit $rc)"
  jq --arg cmd "git $*" --arg role "$role" --argjson rc "$rc" --arg out "$out" \
    '. + {command: $cmd, persona: $role, exit: $rc, output: $out}' "$CAPTURE_FILE" | jq -f "$_CAPTURE_LIB/redact.jq" >"$CAPTURE_FILE.tmp"
  mv "$CAPTURE_FILE.tmp" "$CAPTURE_FILE"
  GIT_OUT=$out GIT_RC=$rc
  [ "$rc" = 0 ] || printf '%s\n' "$out" | sed 's/^/   git: /' >&2
  if grep -qiE 'rate limit|abuse|flagged|suspended|(error|HTTP)[: ]+429' <<<"$out"; then _halt "$role: git: $out"; fi
}

clone() { # <role>: the repository, without history, in $WORKTREE
  WORKTREE=$CAPTURE_TMP/clone
  git_as "$1" "$CAPTURE_TMP" clone -q --depth 1 "remote:$O/$CAPTURE_REPO.git" clone
  [ "$GIT_RC" = 0 ]
}

# Rules, as a ruleset takes them.
pull_rule() { # <approvals> [parameters to add]
  j --argjson n "$1" --argjson more "${2:-{\}}" '{type: "pull_request", parameters: ({required_approving_review_count: $n, dismiss_stale_reviews_on_push: false,
    require_code_owner_review: false, require_last_push_approval: false, required_review_thread_resolution: false} + $more)}'
}
checks_rule() { # <strict> <context>...
  j --argjson s "$1" '{type: "required_status_checks", parameters: {strict_required_status_checks_policy: $s, required_status_checks: [$ARGS.positional[] | {context: .}]}}' --args "${@:2}"
}
queue_rule() { # [parameters to change]
  j --argjson more "${1:-{\}}" '{type: "merge_queue", parameters: ({check_response_timeout_minutes: 5, grouping_strategy: "ALLGREEN", max_entries_to_build: 5, max_entries_to_merge: 5,
    merge_method: "MERGE", min_entries_to_merge: 1, min_entries_to_merge_wait_minutes: 1} + $more)}'
}
rules() { jq -sc . <<<"$*"; } # <rule>...: a list of them

merge_pull() { # <role> <number> [body]
  ask "$1" PUT "$R/pulls/$2/merge" "${3:-{\}}"
}
MERGE_PULL='mutation Merge($id: ID!) { mergePullRequest(input: {pullRequestId: $id}) { pullRequest { state merged } } }'
PULL_STATE='query State($o: String!, $n: String!, $pr: Int!) { repository(owner: $o, name: $n) { pullRequest(number: $pr) {
  state mergeable mergeStateStatus reviewDecision viewerCanMergeAsAdmin viewerCanEnableAutoMerge } } }'
pull_state() { # <role> <number>: as both APIs say it
  ask "$1" GET "$R/pulls/$2"
  askq "$1" "$PULL_STATE" "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --argjson pr "$2" '{o: $o, n: $n, pr: $pr}')"
}

# A merge queue on a base of its own, whose one required check, cap/test, is a
# commit status that the plan posts, so that no workflow runs.
queue_base() { # <name after TAG> [parameters to change]: sets BASE, QUEUE_RULESET
  branch owner "$1" || return 1
  BASE=$BRANCH
  ruleset "$1" "$BASE" "$(rules "$(queue_rule "${2:-}")" "$(checks_rule false cap/test)")" || return 1
  QUEUE_RULESET=$RULESET
}
queued_pull() { # <name after TAG> [body]: a pull request into BASE whose own check passes, ready to enqueue
  open_pull author "$1" "$BASE" "${2:-}" || return 1
  post_status author "$SHA" success
}
ENQUEUE='mutation Enqueue($i: EnqueuePullRequestInput!) { enqueuePullRequest(input: $i) { mergeQueueEntry { id position state jump enqueuer { login } } } }'
DEQUEUE='mutation Dequeue($i: DequeuePullRequestInput!) { dequeuePullRequest(input: $i) { mergeQueueEntry { id position state headCommit { oid } } } }'
enqueue() { askq "$1" "$ENQUEUE" "$(j --arg id "$2" --argjson more "${3:-{\}}" '{i: ({pullRequestId: $id} + $more)}')"; } # <role> <node ID> [more]
dequeue() { askq "$1" "$DEQUEUE" "$(j --arg id "$2" '{i: {id: $id}}')"; } # <role> <node ID>
QUEUE='query Queue($o: String!, $n: String!, $b: String!) { repository(owner: $o, name: $n) { mergeQueue(branch: $b) { id entries(first: 10) { totalCount nodes {
  id position state jump enqueuedAt enqueuer { __typename login } headCommit { oid } baseCommit { oid } pullRequest { number mergeStateStatus } } } } } }'
queue() { # what the queue has, and its groups' branches
  askq author "$QUEUE" "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --arg b "$BASE" '{o: $o, n: $n, b: $b}')"
  ask author GET "$R/git/matching-refs/heads/gh-readonly-queue/$BASE/"
}
group() { # <number>: sets GROUP to its group's commit, from what `queue` read last
  GROUP=
  if pick --arg p "/pr-$1-" '[.[] | select(.ref | contains($p))][0].object.sha'; then GROUP=$PICK; fi
}
report() { # <number> <state>: the check of that one's group
  group "$1"
  [ -z "$GROUP" ] || post_status author "$GROUP" "$2"
}
QUEUE_EVENTS='query QueueEvents($o: String!, $n: String!, $pr: Int!) { repository(owner: $o, name: $n) { pullRequest(number: $pr) { state mergeStateStatus isInMergeQueue mergedBy { __typename login } autoMergeRequest { enabledAt }
  timelineItems(last: 20, itemTypes: [ADDED_TO_MERGE_QUEUE_EVENT, REMOVED_FROM_MERGE_QUEUE_EVENT, MERGED_EVENT, CLOSED_EVENT, AUTO_MERGE_ENABLED_EVENT, AUTO_MERGE_DISABLED_EVENT]) { nodes { __typename
    ... on AddedToMergeQueueEvent { createdAt actor { __typename login } enqueuer { login } }
    ... on RemovedFromMergeQueueEvent { createdAt reason actor { __typename login } enqueuer { login } beforeCommit { oid } }
    ... on MergedEvent { createdAt actor { __typename login } }
    ... on ClosedEvent { createdAt actor { __typename login } }
    ... on AutoMergeEnabledEvent { createdAt actor { __typename login } }
    ... on AutoMergeDisabledEvent { createdAt reason reasonCode actor { __typename login } } } } } } }'
queue_events() { # <number>...
  local n
  for n in "$@"; do askq author "$QUEUE_EVENTS" "$(j --arg o "$O" --arg n "$CAPTURE_REPO" --argjson pr "$n" '{o: $o, n: $n, pr: $pr}')"; done
}
