#!/usr/bin/env bash
# An installation suspended, and changed on the website: what the App may
# still do, and what it hears.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "An App's installation, suspended and changed"
needs owner writer-app writer-app-jwt reader-app-jwt
wants "the writer App is for captures alone, installed on this organisation only, on all its repositories"
wants "somebody at the website as the organisation's owner, for the steps by hand"
touches "/app/(installations|hook)/"
budget 96 18
creates "a branch"
leaves "the installation as it was, once the steps by hand are taken back"
start
ask writer-app-jwt GET /app/installations
must 200
I=$(last -r --arg o "$O" '.[] | select(.account.login == $o) | .id')
suspend() { ask writer-app-jwt PUT "/app/installations/$I/suspended"; }
resume() { ask writer-app-jwt DELETE "/app/installations/$I/suspended"; }

# shellcheck disable=SC2034
PLAN_EXPECT_SUSPENDED=1 PLAN_EXPECT_401=1 # the answers this plan is after
step a "W161" "lifting a suspension there isn't"
ask writer-app GET "$R"
ask writer-app-jwt GET /app
resume

step b "W160 W161 W165 W167" "suspended by the App: twice, its token over each API and git, a new token, and how the installation reads"
undo writer-app-jwt DELETE "/app/installations/$I/suspended"
suspend
must 204 || exit 0
suspend
ask writer-app GET "$R"
askq writer-app 'query Me { rateLimit { limit } }'
ask writer-app-jwt POST "/app/installations/$I/access_tokens"
ask writer-app-jwt GET "/app/installations/$I"
ask writer-app-jwt GET /app/installations
ask writer-app-jwt GET /app

step c "W164 W166" "meanwhile: a delivery sent again, and a branch made: is there a suite for the App?"
ask writer-app-jwt GET "/app/hook/deliveries?per_page=5"
if pick '.[0].id'; then ask writer-app-jwt POST "/app/hook/deliveries/$PICK/attempts"; fi
branch owner suspended
put_file owner "$BRANCH" "$TAG/suspended.txt" suspended
[ -z "$SHA" ] || ask owner GET "$R/commits/$SHA/check-suites"

step d "W162 W165 W167" "lifted: the token made before, the times, and what the App was told"
resume
ask writer-app GET "$R"
ask writer-app-jwt GET "/app/installations/$I"
app_heard installation

step e "W162 W163" "suspended by the organisation: may the App lift it? And what is told of a change meanwhile"
if by_hand "W162 W163" "suspend the App's installation in the organisation's settings"; then
  resume
  ask writer-app-jwt GET "/app/installations/$I"
  by_hand "W163" "give the installation selected repositories, then all of them again, and lift the suspension" || true
  app_heard installation installation_repositories
fi
unset PLAN_EXPECT_SUSPENDED PLAN_EXPECT_401

step f "W17 W18 W150" "a permission taken from the App and accepted; then every repository selected one by one, and all again"
if by_hand "W17" "take one permission away in the App's settings, and give it back afterwards"; then app_heard installation; fi
if by_hand "W18 W150" "select every repository but one, change a team's access to that one, then choose all again"; then app_heard installation installation_repositories team; fi
