# Shared fixture and read helpers for card 147. Source after lib.sh.
O=$CAPTURE_ORG
REPO=sandbox-a
R=/repos/$O/$REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
CHECKS_QUERY=$(<"$here/checks.graphql")
READER_APP=${READER_APP:-1}
VERSIONS=(2022-11-28 2026-03-10)
CTX=cap/build
PR=0

j() { jq -nc "$@"; }

checks_fields_init() {
  QUERIES=$(cd "$here/../.." && go run ./cmd/scope queries 5)
  [ -n "$QUERIES" ]
}

checks_fields() { # <sha> <pr number> [qualified base ref]
  local q p vars inputs
  inputs=$(j --arg o "$O" --arg n "$REPO" --arg sha "$1" --argjson num "$2" \
    --arg ref "${3:-refs/heads/main}" --arg ctx "$CTX" '{o:$o,n:$n,sha:$sha,num:$num,ref:$ref,ctx:$ctx}')
  while IFS= read -r q; do
    vars=$(jq -c --argjson inputs "$inputs" '.Vars // [] | map({key:.,value:$inputs[.]}) | from_entries' <<<"$q")
    for p in $(jq -r '.Personas[]' <<<"$q"); do
      [ "$p" != reader-app ] || [ "$READER_APP" = 1 ] || continue
      # Do not gate on GraphQL success: partial data, null and errors are observations.
      gql "$p" "$(jq -r .Query <<<"$q")" "$vars"
    done
  done <<<"$QUERIES"
}

checks_snapshot() { # <persona> <sha> [pr number]
  gql "$1" "$CHECKS_QUERY" "$(j --arg o "$O" --arg n "$REPO" --arg sha "$2" --arg ctx "$CTX" \
    --argjson num "${3:-0}" '{o:$o,n:$n,sha:$sha,ctx:$ctx,num:$num,hasPull:($num != 0)}')"
}

checks_empty_or_ref() { # <persona> <sha or URL-encoded ref>, caller supplies API_VERSION
  local p=$1 commit="$R/commits/$2"
  rest "$p" GET "$commit/statuses?per_page=1"
  rest "$p" GET "$commit/status?per_page=1"
  rest "$p" GET "$commit/check-runs?per_page=1"
  rest "$p" GET "$commit/check-suites?per_page=1"
}

checks_actions_rest_attempt() { # <API version>
  local API_VERSION=$1 p ids run_id app representative latest="$R/commits/$SHA/check-runs?filter=latest&per_page=100"
  rest alpha GET "$R/check-suites/$SUITE"
  expect 200
  app=$(last -er '.app.id')
  rest alpha GET "$latest"
  expect 200
  # Prefer a run that actually has annotations, not whichever job finishes first.
  representative=$(last -er --argjson app "$app" '
    [.check_runs[] | select(.app.id == $app)]
    | (first(.[] | select((.output.annotations_count // 0) > 0)) // first(.[] | select(.name == "fail")) // first(.[])).id // empty')
  for p in alpha bravo charlie anon reader-app; do
    [ "$p" != reader-app ] || [ "$READER_APP" = 1 ] || continue
    checks_empty_or_ref "$p" "$SHA"
    if [ "$p" != alpha ]; then
      rest "$p" GET "$latest"
      rest "$p" GET "$R/check-suites/$SUITE"
      rest "$p" GET "$R/check-runs/$representative"
      rest "$p" GET "$R/check-runs/$representative/annotations"
    fi
    rest "$p" GET "$R/check-suites/$SUITE/check-runs"
  done
  rest alpha GET "$R/commits/$SHA/check-suites?app_id=$app&check_name=fail"
  rest alpha GET "$R/commits/$SHA/check-runs?app_id=$app&check_name=fail&status=completed"
  rest alpha GET "$R/commits/$SHA/check-runs?filter=latest&per_page=1&page=2"
  rest alpha GET "$R/commits/$SHA/check-runs?filter=all&per_page=100"
  expect 200
  ids=$(last -er --argjson app "$app" '.check_runs[] | select(.app.id == $app) | .id')
  for run_id in $ids; do
    rest alpha GET "$R/check-runs/$run_id"
    rest alpha GET "$R/check-runs/$run_id/annotations"
  done
}

checks_branch() { # create an isolated branch from main; install cleanup after creation
  rest alpha GET "$R/git/ref/heads/main"
  expect 200
  rest alpha POST "$R/git/refs" "$(j --arg r "refs/heads/$BRANCH" --arg s "$(last -er '.object.sha')" '{ref:$r,sha:$s}')"
  expect 201
  trap checks_cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
}

checks_new_pull() { # <path> <contents>, only writes to the isolated branch
  local contents
  contents=$(printf '%s\n' "$2" | base64 | tr -d '\n')
  rest alpha PUT "$R/contents/$1" "$(j --arg b "$BRANCH" --arg c "$contents" '{message:"Checks capture fixture",branch:$b,content:$c}')"
  expect 201
  SHA=$(last -er '.commit.sha')
  rest alpha POST "$R/pulls" "$(j --arg b "$BRANCH" '{title:"Checks capture fixture",head:$b,base:"main"}')"
  expect 201
  PR=$(last -er '.number')
  if [ "$(last -er '.head.sha')" != "$SHA" ]; then
    echo "unexpected head for PR #$PR; stopping" >&2
    exit 1
  fi
  echo "fixture: $O/$REPO #$PR ($BRANCH, $SHA)" >&2
}

checks_cleanup() {
  local rc=$?
  trap '' INT TERM
  trap - EXIT
  # Stop-on-rate-limit in lib.sh uses exit; don't let it skip the second undo.
  # Keep write pacing; each cleanup action runs in a subshell with its own
  # capture sequence. Advance the parent sequence after each one.
  set +e
  if [ "$PR" != 0 ]; then
    (set -e; rest alpha PATCH "$R/pulls/$PR" '{"state":"closed"}'; expect 200)
    if [ "$?" != 0 ]; then
      echo "check cleanup: close $O/$REPO #$PR manually" >&2
      rc=1
    fi
    CAPTURE_SEQ=$((CAPTURE_SEQ + 1))
    _CAPTURE_LAST_WRITE=$(date +%s)
  fi
  (set -e; rest alpha DELETE "$R/git/refs/heads/$BRANCH"; expect 204)
  if [ "$?" != 0 ]; then
    echo "check cleanup: delete $BRANCH from $O/$REPO manually" >&2
    rc=1
  fi
  echo "$CAPTURE_WRITES writes before cleanup (plus branch deletion and, if opened, PR closure)" >&2
  _capture_cleanup
  exit "$rc"
}

checks_refusal() { # <persona> <method> <path> <body>
  rest "$@"
  if [[ $CAPTURE_STATUS == 2* ]]; then
    echo "unexpected write success at $CAPTURE_FILE; review before continuing" >&2
    exit 1
  fi
}
