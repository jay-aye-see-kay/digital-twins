# GitHub Actions fixture orchestration, not a capture of the checks API.
# Source after lib.sh. Never write these responses to CAPTURE_DIR: Actions
# scheduling, job discovery and reruns are outside the replay's scope.
actions_driver() { # <method> <path>; result is ACTIONS_RESPONSE
  if [ -n "${CAPTURE_TWIN:-}" ]; then
    echo 'Actions driver is disabled in loopback dry runs' >&2
    return 1
  fi
  local method=$1 path=$2 headers=(-H 'Accept: application/vnd.github+json')
  if [ -n "$API_VERSION" ]; then headers+=(-H "X-GitHub-Api-Version: $API_VERSION"); fi
  _load alpha
  _pace_write "$method" "$API$path"
  ACTIONS_RESPONSE=$(GH_TOKEN="${_TOKENS[alpha]}" gh api --hostname github.com --method "$method" "${headers[@]}" "$path")
}

actions_run_id() { # exact workflow, head and event; a listing may contain null paths
  jq -r --arg sha "$SHA" --arg path "$WORKFLOW" '
    first(.workflow_runs[] | select(.head_sha == $sha and .event == "pull_request"
      and ((.path // "") | split("@")[0]) == $path) | .id) // empty' <<<"$ACTIONS_RESPONSE"
}
