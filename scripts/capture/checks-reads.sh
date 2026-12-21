#!/usr/bin/env bash
# Card 147 A: check/status reads of an existing commit with nothing reported.
# READ_SHA overrides main if it has activity; READ_PR anchors separate PR
# field queries (the PR need not point at the empty commit).
set -euo pipefail
here=$(dirname "$0")
READ_PR=${READ_PR:-10}
[[ $READ_PR =~ ^[1-9][0-9]*$ ]]
valid_read_sha() {
  [[ $1 =~ ^[0-9a-f]{40}$ ]] || { echo 'READ_SHA must be a full lowercase commit SHA' >&2; exit 2; }
}
if [ "${READ_SHA+x}" = x ]; then valid_read_sha "$READ_SHA"; fi

. "$here/lib.sh"
. "$here/checks-lib.sh"
checks_fields_init
capture_start "$RUN-checks-reads"
if [ -z "${READ_SHA:-}" ]; then
  rest alpha GET "$R/git/ref/heads/main"
  expect 200
  READ_SHA=$(last -er '.object.sha')
  valid_read_sha "$READ_SHA"
fi
note "verify an empty fixture on $READ_SHA"
for suffix in statuses check-runs check-suites; do
  rest alpha GET "$R/commits/$READ_SHA/$suffix"
  expect 200
  if ! last -e 'if type == "array" then length == 0 else .total_count == 0 end' >/dev/null; then
    echo "commit has $suffix; choose an existing empty commit with READ_SHA" >&2
    exit 1
  fi
done

personas=(alpha bravo charlie anon)
if [ "$READER_APP" = 1 ]; then personas+=(reader-app); fi
for version in "${VERSIONS[@]}"; do
  note "empty status and check reads ($version); public and private visibility"
  for p in "${personas[@]}"; do
    API_VERSION=$version checks_empty_or_ref "$p" "$READ_SHA"
  done
  for p in charlie anon; do
    for suffix in status statuses check-runs check-suites; do
      API_VERSION=$version rest "$p" GET "/repos/$O/private-sandbox/commits/main/$suffix"
    done
  done
done
note 'empty commit on GraphQL; then fields of each milestone 5 read type'
for p in "${personas[@]}"; do
  checks_snapshot "$p" "$READ_SHA"
done
checks_fields "$READ_SHA" "$READ_PR"
