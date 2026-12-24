#!/usr/bin/env bash
# What a webhook is told of a ruleset's edits. The webhook is the repository's
# own, so no App is needed.
set -euo pipefail
. "$(dirname "$0")/plan-lib.sh"
plan creates "The webhook of a ruleset"
needs owner CAPTURE_HOOK_URL
budget 40 15
creates "a webhook of the repository and a disabled ruleset about a branch that isn't there"
start
edit() { ask owner PUT "$R/rulesets/$RULESET" "$1"; }

step made "" "a webhook, and a ruleset made and read"
hook repository_ruleset || exit 0
ruleset told "$TAG-none" "$(rules "$(pull_rule 1)" '{"type": "deletion"}')" '' disabled || exit 0

step a "R70 R71" "a rule changed, one added, one taken away, and the condition: one edit each"
edit "{\"rules\": [$(pull_rule 2), {\"type\": \"deletion\"}]}"
edit "{\"rules\": [$(pull_rule 2), {\"type\": \"deletion\"}, {\"type\": \"creation\"}]}"
edit "{\"rules\": [$(pull_rule 2), {\"type\": \"creation\"}]}"
edit "$(j --arg a "refs/heads/$TAG-none" --arg b "refs/heads/$TAG-nor" '{conditions: {ref_name: {include: [$a, $b], exclude: []}}}')"
edit "$(j --arg n "$TAG-renamed" '{name: $n}')"

step b "R19 W90" "the bypass actors alone, then nothing at all; and is a repository's own webhook told who gets past?"
edit '{"bypass_actors": [{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always"}]}'
edit "$(j --arg n "$TAG-renamed" '{name: $n}')"
heard
