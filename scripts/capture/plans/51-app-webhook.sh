#!/usr/bin/env bash
# An App's webhook: what its configuration takes, and what is redelivered.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "An App's webhook: its configuration"
needs writer-app-jwt CAPTURE_HOOK_URL
wants "the writer App is for captures alone: its webhook's URL and secret are replaced, and the secret it had can't be read back"
touches "/app/hook/"
budget 40 16
creates nothing
leaves "the App's webhook pointing at CAPTURE_HOOK_URL, as JSON, with a throwaway secret"
start
config() { ask writer-app-jwt PATCH /app/hook/config "$1"; }

step a "W15" "the configuration: nothing changed, a type, an insecure_ssl and a URL there aren't, an empty secret, and the mask as the secret"
ask writer-app-jwt GET /app/hook/config
must 200 || exit 0
undo writer-app-jwt PATCH /app/hook/config "$(j --arg u "$CAPTURE_HOOK_URL" '{url: $u, content_type: "json", insecure_ssl: "0", secret: "a-throwaway-secret"}')"
config '{}'
config '{"content_type": "xml"}'
config '{"insecure_ssl": "2"}'
config '{"url": "nowhere"}'
config '{"url": "http://localhost/hook"}'
config '{"secret": ""}'
config '{"secret": "********"}'
ask writer-app-jwt GET /app/hook/config

step b "W16" "the events of the App and its installation, with a webhook"
ask writer-app-jwt GET /app
ask writer-app-jwt GET /app/installations

step c "W9 W10" "the URL changed: is there a ping, and can what was sent before be sent again?"
ask writer-app-jwt GET "/app/hook/deliveries?per_page=5"
OLD=$(last -r '.[0].id // empty' 2>/dev/null || true)
config "$(j --arg u "$CAPTURE_HOOK_URL/moved" '{url: $u}')"
[ -z "$OLD" ] || ask writer-app-jwt POST "/app/hook/deliveries/$OLD/attempts"
settle
ask writer-app-jwt GET "/app/hook/deliveries?per_page=5"

step d "W10 W39" "a delivery over 3 days old, read and sent again: put the ID of one kept from an earlier plan in OLD_DELIVERY"
if [ -n "${OLD_DELIVERY:-}" ]; then
  ask writer-app-jwt GET "/app/hook/deliveries/$OLD_DELIVERY"
  ask writer-app-jwt POST "/app/hook/deliveries/$OLD_DELIVERY/attempts"
else
  note "left out: OLD_DELIVERY isn't set"
fi
