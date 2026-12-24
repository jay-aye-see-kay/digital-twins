#!/usr/bin/env bash
# What the organisation's owner and an App read of rulesets, the queue and the
# App's webhook, changing nothing.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan reads "Rulesets, a plan's limit and an App's webhook, as an owner and an App"
needs owner reader-app reader-app-jwt CAPTURE_PRIVATE_REPO CAPTURE_RULESET_REPO CAPTURE_QUEUE_REPO
wants "the organisation is on the Free plan, so its private repository can have no ruleset"
wants "the reader App has Metadata: read and not Administration, and no webhook if there is a choice"
budget 24 0
start
P=/repos/$O/$CAPTURE_PRIVATE_REPO

step a "R13" "an App with Metadata: read alone reads rulesets"
ask reader-app GET "$R/rulesets"
ask reader-app GET "$R/rules/branches/main"
ask reader-app GET "/repos/$CAPTURE_RULESET_REPO/rulesets"

step b "R90" "a private repository whose plan has no rulesets, over both APIs"
ask owner GET "$P/rulesets"
askq owner 'query Private($o: String!, $n: String!) { repository(owner: $o, name: $n) { rulesets(first: 5) { totalCount nodes { id } } ruleset(databaseId: 1) { id } } }' \
  "$(j --arg o "$O" --arg n "$CAPTURE_PRIVATE_REPO" '{o: $o, n: $n}')"

step c "Q63" "an App without Merge queues: read asks GraphQL for a queue"
askq reader-app 'query AppQueue($o: String!, $n: String!, $b: String!) { repository(owner: $o, name: $n) { mergeQueue(branch: $b) { id entries(first: 3) { totalCount } } } }' \
  "$(j --arg o "${CAPTURE_QUEUE_REPO%/*}" --arg n "${CAPTURE_QUEUE_REPO#*/}" --arg b "${CAPTURE_QUEUE_BRANCH:-main}" '{o: $o, n: $n, b: $b}')"

step d "W15 W16" "the App, its installation and its webhook's configuration, with a webhook or without"
ask reader-app-jwt GET /app
ask reader-app-jwt GET /app/installations
ask reader-app-jwt GET /app/hook/config

step e "W38" "its deliveries: none, a cursor nobody gave, a status there isn't"
ask reader-app-jwt GET "/app/hook/deliveries?per_page=1"
ask reader-app-jwt GET "/app/hook/deliveries?cursor=v1_1"
ask reader-app-jwt GET "/app/hook/deliveries?status=neither"
ask reader-app-jwt GET /app/hook/deliveries/1
