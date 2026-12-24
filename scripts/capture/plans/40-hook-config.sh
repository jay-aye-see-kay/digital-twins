#!/usr/bin/env bash
# A repository's own webhook: what is refused, how it is changed, and what the
# deliveries API says of one that never got through.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "A repository's webhook and its deliveries API"
needs owner author outsider reader-app CAPTURE_HOOK_URL
wants "the reader App has no permission on webhooks"
wants "CAPTURE_HOOK_ANSWERS is set, for step g alone"
budget 100 48
creates "up to 15 webhooks of the repository"
start
make() { # <the whole body, but for the URL that $url stands for>
  ask owner POST "$R/hooks" "$(jq -nc --arg url "$CAPTURE_HOOK_URL" "$1")"
  [ "$CAPTURE_STATUS" != 201 ] || undo owner DELETE "$R/hooks/$(last -r .id)"
}
change() { ask owner PATCH "$R/hooks/$HOOK" "$1"; }

step a "W92" "refused, or taken: no URL, another name, an empty secret, settings and events there aren't, one twice, all beside one"
make '{name: "web", config: {content_type: "json"}}'
make '{name: "email", config: {url: $url}}'
make '{config: {url: ($url + "/a"), secret: ""}}'
make '{config: {url: ($url + "/b"), insecure_ssl: "2"}}'
make '{config: {url: ($url + "/c"), content_type: "xml"}}'
make '{config: {url: ($url + "/d")}, events: []}'
make '{config: {url: ($url + "/e")}, events: ["nothing"]}'
make '{config: {url: ($url + "/f")}, events: ["push", "push"]}'
make '{config: {url: ($url + "/g")}, events: ["*", "push"]}'

step b "W91 W95 W92" "one made, and another with its config and an event; one that is inactive from the start, pinged"
hook push issues || exit 0
MADE=$HOOK
make '{name: "web", events: ["push"], config: {url: $url, content_type: "json"}}'
make '{active: false, config: {url: ($url + "/idle")}}'
IDLE=$(last -r '.id // empty')
[ -z "$IDLE" ] || ask owner POST "$R/hooks/$IDLE/pings"
settle
[ -z "$IDLE" ] || ask owner GET "$R/hooks/$IDLE/deliveries"
ask owner GET "$R/hooks/$MADE"

step c "W93" "a secret, then a PATCH without a config, with half of one, with events and add_events, and with nothing"
HOOK=$MADE
change '{"config": {"url": "'"$CAPTURE_HOOK_URL"'", "content_type": "json", "secret": "a-throwaway-secret"}}'
change '{"events": ["push"]}'
change '{"config": {"url": "'"$CAPTURE_HOOK_URL"'"}}'
change '{"events": ["push"], "add_events": ["issues"]}'
change '{"add_events": ["label"], "remove_events": ["label"]}'
change '{}'

step d "W97" "a writer, a stranger and an App without the permission: 403 or 404"
for role in author outsider reader-app; do
  ask $role GET "$R/hooks"
  ask $role GET "$R/hooks/$MADE"
  ask $role POST "$R/hooks/$MADE/pings"
done

step e "W3 W38 W39 W40" "the deliveries of an address that refuses: pages each way, a cursor nobody gave, a status there isn't, one whole, one again, and one there isn't"
for _ in 1 2; do ask owner POST "$R/hooks/$MADE/pings"; done
settle
D=$R/hooks/$MADE/deliveries
ask owner GET "$D?per_page=1"
NEXT=$(jq -r '.response.headers[] | select(.[0] == "link") | .[1]' "$CAPTURE_FILE" | sed -nE 's/.*cursor=([^&>]*).*rel="next".*/\1/p')
if [ -n "$NEXT" ]; then ask owner GET "$D?per_page=1&cursor=$NEXT"; fi
ask owner GET "$D?cursor=v1_1"
ask owner GET "$D?status=neither"
ask owner GET "$D?status=failure"
ONE=$(last -r '.[0].id // empty' 2>/dev/null || true)
if [ -n "$ONE" ]; then
  ask owner GET "$D/$ONE"
  ask owner POST "$D/$ONE/attempts"
  settle
  ask owner GET "$D"
fi
ask owner GET "$D/1"
ask owner POST "$D/1/attempts"

step f "W9 W10" "the URL changed, then off and on again: is there a ping, and can what was sent before be sent again?"
change '{"config": {"url": "'"$CAPTURE_HOOK_URL"'/moved", "content_type": "json"}}'
[ -z "$ONE" ] || ask owner POST "$D/$ONE/attempts"
change '{"active": false}'
[ -z "$ONE" ] || ask owner POST "$D/$ONE/attempts"
change '{"active": true}'
settle
ask owner GET "$D"

step g "W4 W20" "an address that redirects, fails, hangs and hangs up"
if [ -n "${CAPTURE_HOOK_ANSWERS:-}" ]; then
  for how in 200 302 500 hang drop; do
    change "$(j --arg u "$CAPTURE_HOOK_ANSWERS/$how" '{config: {url: $u, content_type: "json"}}')"
    ask owner POST "$R/hooks/$MADE/pings"
    settle 15
  done
  heard
else
  note "left out: CAPTURE_HOOK_ANSWERS isn't set"
fi
