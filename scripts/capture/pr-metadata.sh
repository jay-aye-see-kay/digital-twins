#!/usr/bin/env bash
# One read of a standing pull request; no setup or cleanup writes (card 116).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"
# A real capture requires an explicit per-invocation opt-in.
if [ -z "${CAPTURE_TWIN:-}" ] && [ "${CAPTURE_PR_METADATA:-}" != YES ]; then
  echo 'Refusing live capture: set CAPTURE_PR_METADATA=YES explicitly' >&2
  exit 1
fi
capture_start "$(date -u +%Y%m%dT%H%M%SZ)-pr-metadata"
note "existing review-extras pull request: metadata at capture time"
gql alpha "$(<"$here/pr-metadata.graphql")" \
  '{"owner":"ghtwin-lab","repo":"sandbox-a","number":10}'
expect 200
# HTTP 200 alone does not mean GraphQL succeeded. Preserve failed exchanges too.
last -e '(.errors // [] | length == 0) and
  (.data.repository.pullRequest.number == 10) and
  (.data.repository.pullRequest.reviews.nodes | length > 0) and
  ([.data.repository.pullRequest.reviews.nodes[].comments.nodes[]] | length > 0)' >/dev/null
printf 'captured into %s\n' "$CAPTURE_DIR"
