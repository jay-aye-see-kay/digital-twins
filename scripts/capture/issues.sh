#!/usr/bin/env bash
# Capture: pull requests read through REST's issues endpoints (card 026). The
# repository issue list when every issue is a pull request: its default
# (open only), states, sorts, directions, since, the filters (creator,
# assignee, mentioned, labels, milestone), pages and Link headers, bad
# parameters, each viewer, and both API versions. Then issues/get as each
# viewer and for a missing number.
#
# Reads only, as alpha, bravo, charlie and anonymous, on sandbox-a (eight
# closed pull requests), sandbox-b and private-sandbox. See
# docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

REPO=$CAPTURE_ORG/$CAPTURE_REPO
RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-issues"

list() { # <persona> <query> [status...]
  rest "$1" GET "/repos/$REPO/issues$2"
  shift 2
  [ $# -gt 0 ] || set -- 200
  expect "$@"
}

# follow <persona> <rel>: GET the last response's Link of that rel.
follow() {
  local url
  url=$(jq -r --arg rel "$2" '.response.headers[] | select(.[0] == "link") | .[1] | split(", ")[] | select(endswith("rel=\"" + $rel + "\"")) | capture("^<(?<u>.+)>; rel=").u' "$CAPTURE_FILE")
  [ -n "$url" ] || {
    echo "no $2 link in $CAPTURE_FILE" >&2
    exit 1
  }
  # The link's path and query: its origin is the API's, which a dry run's
  # saved exchange has redacted to "<client ip>" (the twin's is an IP address).
  rest "$1" GET "/${url#*://*/}"
  expect 200
}

note "setup: the repository, for its ID in Link headers"
rest alpha GET "/repos/$REPO"
expect 200

note "list: states"
list alpha ""
list alpha "?state=open"
list alpha "?state=closed"
list alpha "?state=all"
list alpha "?state=bogus" 200 422

note "list: sorts and directions"
list alpha "?state=all&sort=created&direction=asc"
list alpha "?state=all&sort=updated&direction=asc"
list alpha "?state=all&sort=comments"
list alpha "?state=all&sort=comments&direction=asc"
list alpha "?state=all&sort=bogus" 200 422
list alpha "?state=all&direction=bogus" 200 422

note "list: since"
list alpha "?state=all&since=2026-11-29T04:02:14Z"
list alpha "?state=all&since=2026-11-29T04:02:15Z&sort=created&direction=asc"
list alpha "?state=all&since=bogus" 200 422

note "list: filters"
list alpha "?state=all&creator=ghtwin-alpha"
list alpha "?state=all&creator=ghtwin-bravo"
list alpha "?state=all&creator=no-such-user-ghtwin" 200 404 422
list alpha "?state=all&assignee=none"
list alpha "?state=all&assignee=*"
list alpha "?state=all&assignee=ghtwin-bravo"
list alpha "?state=all&mentioned=ghtwin-bravo"
list alpha "?state=all&labels=bug"
list alpha "?state=all&milestone=none"
list alpha "?state=all&milestone=*"
list alpha "?state=all&milestone=1" 200 404 422

note "list: pages"
list alpha "?state=all&per_page=3"
list alpha "?state=all&per_page=3&page=2"
list alpha "?state=all&per_page=3&page=3"
list alpha "?state=all&per_page=3&page=4"
list alpha "?state=all&per_page=101"
list alpha "?state=all&per_page=0"
list alpha "?state=all&sort=updated&per_page=3"
list alpha "?state=all&sort=comments&per_page=3"
list alpha "?state=all&sort=created&direction=asc&per_page=3"

note "list: following the cursors"
list alpha "?state=all&per_page=3"
follow alpha next
follow alpha next
follow alpha prev

note "list: viewers"
list bravo "?state=all&per_page=3"
list charlie "?state=all&per_page=3"
list anon "?state=all&per_page=3"
rest charlie GET "/repos/ghtwin-lab/private-sandbox/issues?state=all"
expect 200 404
rest anon GET "/repos/ghtwin-lab/private-sandbox/issues?state=all"
expect 200 404
rest alpha GET "/repos/ghtwin-lab/private-sandbox/issues?state=all"
expect 200 404
rest alpha GET "/repos/ghtwin-lab/sandbox-b/issues?state=all"
expect 200

note "list: the newer API version"
API_VERSION=2026-03-10 list alpha "?state=all&per_page=3"

note "get"
for n in 1 3 6 7 8; do
  rest alpha GET "/repos/$REPO/issues/$n"
  expect 200
done
rest bravo GET "/repos/$REPO/issues/6"
expect 200
rest charlie GET "/repos/$REPO/issues/6"
expect 200
rest anon GET "/repos/$REPO/issues/6"
expect 200
API_VERSION=2026-03-10 rest alpha GET "/repos/$REPO/issues/6"
expect 200
rest alpha GET "/repos/$REPO/issues/9999"
expect 404
rest alpha GET "/repos/$REPO/issues/0"
expect 404
rest anon GET "/repos/ghtwin-lab/private-sandbox/issues/1"
expect 404
