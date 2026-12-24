#!/usr/bin/env bash
# Capture: search beyond what org-users recorded (card 071). The twin's
# answers to these are believed from GitHub's docs: the qualifiers, ranges
# and dates, the sorts and their tie-break, pagination and its Link, the
# 1,000-result cap, the 422s for a query GitHub refuses, a scope the viewer
# can't see, and the text-match media type; and whether search lags a
# write (a star, then the stars: qualifier at once and 10 s later). Reads
# only, but for one star by alpha on sandbox-a, taken back at the end.
# Search's budget is 30 a minute for a user and 10 anonymously, so the
# script waits between batches. See docs/raw-captures.md.
set -euo pipefail
here=$(dirname "$0")
. "$here/lib.sh"

RUN=$(date -u +%Y%m%dT%H%M%SZ)
capture_start "$RUN-search"
O=$CAPTURE_ORG
trap 'rest alpha DELETE "/user/starred/$O/sandbox-a" || true; _capture_cleanup' EXIT

repos() { rest "$1" GET "/search/repositories?q=$2"; }
users() { rest "$1" GET "/search/users?q=$2"; }

note "repositories: qualifiers, as admin"
for q in "org:$O+fork:true" "org:$O+fork:only" "org:$O+is:private" "org:$O+is:public" \
  "org:$O+archived:false" "org:$O+stars:>=0" "org:$O+stars:0..1" "org:$O+size:>100" \
  "org:$O+created:>2026-11-28" "org:$O+created:2026-11-28" "org:$O+pushed:<2026-12-01" \
  "org:$O+topics:0" "org:$O+in:name+sandbox" "org:$O+in:description+collaborator" \
  "org:$O+-in:name+sandbox" "org:$O+-is:private" "user:ghtwin-admin" "repo:$O/sandbox-a" \
  "repo:$O/sandbox-a+repo:$O/sandbox-b" "org:$O+user:ghtwin-admin" "org:$O+sand" "org:$O+%22sandbox-a%22"; do
  repos admin "$q"
done
sleep 61

note "repositories: sorts, pages and the cap, as admin"
for s in stars forks updated help-wanted-issues bogus; do
  rest admin GET "/search/repositories?q=org:$O&sort=$s"
  rest admin GET "/search/repositories?q=org:$O&sort=$s&order=asc"
done
rest admin GET "/search/repositories?q=org:$O&order=asc"
rest admin GET "/search/repositories?q=org:$O&per_page=1&page=2"
rest admin GET "/search/repositories?q=org:$O&per_page=100&page=10"
rest admin GET "/search/repositories?q=org:$O&per_page=100&page=11"
rest admin GET "/search/repositories?q=org:$O&page=34"
rest admin GET "/search/repositories?q=org:$O&page=35"
rest admin GET "/search/repositories?q=stars:>1000000&per_page=1&page=1001"
sleep 61

note "repositories: what GitHub refuses, as admin and anonymously"
repos admin "org:nobody-ghtwin-404"
repos admin "user:nobody-ghtwin-404"
repos admin "repo:$O/nobody-ghtwin-404"
repos anon "repo:$O/private-sandbox"
repos anon "org:$O+is:private"
repos admin "org:$O+language:shell"
repos admin "org:$O+license:mit"
repos admin "org:$O+bogus:1"
repos admin "org:$O+stars:lots"
repos admin "org:$O+created:yesterday"
repos admin "sandbox+AND+org:$O"
repos admin "sandbox+NOT+org:$O"
repos admin "$(printf 'a%.0s' $(seq 1 257))"
rest admin GET "/search/repositories?q="
ACCEPT=application/vnd.github.text-match+json rest admin GET "/search/repositories?q=org:$O+sandbox"
sleep 61

note "users: qualifiers and sorts, as alpha"
for q in "ghtwin+type:user" "ghtwin+type:org" "ghtwin+in:name" "ghtwin+in:email" "ghtwin+repos:>0" \
  "ghtwin+followers:0" "ghtwin+created:>=2026-11-28" "ghtwin+-type:org" "ghtwin-al" "ghtwin+language:shell" \
  "fullname:ghtwin" "ghtwin+location:nowhere"; do
  users alpha "$q"
done
for s in followers repositories joined bogus; do
  rest alpha GET "/search/users?q=ghtwin&sort=$s"
  rest alpha GET "/search/users?q=ghtwin&sort=$s&order=asc"
done
rest alpha GET "/search/users?q=ghtwin&per_page=1&page=2"
rest alpha GET "/search/users"
sleep 61

note "lag: alpha stars sandbox-a, then searches stars:>=1 at once and later"
rest alpha PUT "/user/starred/$O/sandbox-a"
repos alpha "org:$O+stars:>=1"
sleep 5
repos alpha "org:$O+stars:>=1"
sleep 30
repos alpha "org:$O+stars:>=1"
rest alpha DELETE "/user/starred/$O/sandbox-a"
repos alpha "org:$O+stars:>=1"
sleep 30
repos alpha "org:$O+stars:>=1"
trap _capture_cleanup EXIT
