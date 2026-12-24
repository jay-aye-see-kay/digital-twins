#!/usr/bin/env bash
# Rulesets and an App: as who gets past, as who writes one, and as who is told.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "Rulesets and an App"
needs owner author writer-app writer-app-jwt reader-app
wants "the writer App has Administration, Checks, Contents, Pull requests: write, and its webhook is on, takes repository_ruleset and pull_request and points at an address that refuses"
wants "for R72, a second run with an App that has Administration: read"
budget 72 24
creates "2 branches, a pull request, 3 rulesets"
leaves "a closed pull request"
start
ask writer-app-jwt GET /app
must 200
APP_ID=$(last .id)
app_past() { j --argjson id "$APP_ID" --arg m "$1" '[{actor_id: $id, actor_type: "Integration", bypass_mode: $m}]'; }

step base "" "a base of its own, and a pull request into it"
branch owner app || exit 0
BASE=$BRANCH
open_pull author app-head "$BASE" || exit 0

step a "R40" "a listed role that the App has as much access as"
if ruleset role "$BASE" "[$(pull_rule 1)]" '[{"actor_id": 4, "actor_type": "RepositoryRole", "bypass_mode": "always"}]'; then
  ask writer-app GET "$R/rulesets/$RULESET"
  ask owner DELETE "$R/rulesets/$RULESET"
fi

step b "R162" "the pull request in a webhook to an App that is exempt, edited while it waits for an approval"
if ruleset exempt "$BASE" "[$(pull_rule 1)]" "$(app_past exempt)"; then
  ask author PATCH "$R/pulls/$PR" '{"title": "Capture app-head, edited"}'
  pull_state writer-app "$PR"
fi

step c "R42" "an App among who may dismiss, by its own ID and by its installation's"
ask writer-app-jwt GET /app/installations
INSTALLATION=$(last -r --arg o "$O" '.[] | select(.account.login == $o) | .id')
for id in "$APP_ID" "$INSTALLATION"; do
  ask owner PUT "$R/rulesets/${RULESET:-0}" "{\"rules\": [$(pull_rule 1 "{\"dismissal_restriction\": {\"enabled\": true, \"allowed_actors\": [{\"id\": $id, \"type\": \"IntegrationInstallation\"}]}}")]}"
done
ask owner GET "$R/rulesets/${RULESET:-0}"

step d "R60" "a ruleset the App makes and edits: who the versions say did it"
ask writer-app POST "$R/rulesets" "$(j --arg n "$TAG-apps" --arg r "refs/heads/$TAG-none" '{name: $n, enforcement: "disabled", conditions: {ref_name: {include: [$r], exclude: []}}, rules: [{type: "deletion"}]}')"
if must 201; then
  APPS=$(last -r .id)
  undo owner DELETE "$R/rulesets/$APPS"
  ask writer-app PUT "$R/rulesets/$APPS" '{"bypass_actors": [{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]}'
  ask owner GET "$R/rulesets/$APPS/history"
fi

step e "R72 R140" "what the App was told: who gets past, of a disabled one, and its events on a check suite"
app_heard
