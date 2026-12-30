#!/usr/bin/env bash
# Serve the base world and print the settings that point gh at the twin
# (docs/server.md "Pointing gh at the twin", card 041). Paste the exports into
# another shell; they send HTTPS to a closed port, so that shell can't reach
# GitHub by accident.
#
#   mise run gh-twin [port]
set -euo pipefail
cd "$(dirname "$0")/.."
PORT=${1:-8090}
cat <<EXPORTS
# gh against the twin on 127.0.0.1:$PORT, as alice (base world: docs/base-world.md):
unset GITHUB_TOKEN GH_ENTERPRISE_TOKEN GITHUB_ENTERPRISE_TOKEN
export GH_HOST=github.localhost GH_TOKEN=fake-token-alice GH_CONFIG_DIR="\$(mktemp -d)" \\
  HTTP_PROXY=http://127.0.0.1:$PORT http_proxy=http://127.0.0.1:$PORT \\
  HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 \\
  GH_NO_UPDATE_NOTIFIER=1 GH_PROMPT_DISABLED=1
# Always: gh auth status --hostname github.localhost

EXPORTS
exec go run ./cmd/github-twin --addr "127.0.0.1:$PORT" --seed-file internal/world/base.jsonl
