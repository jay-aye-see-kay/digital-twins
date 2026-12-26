#!/usr/bin/env bash
# The packages golangci-lint analyses: all but the generated servers, gqlgen's
# (internal/github/graphql/exec and model) and ogen's (internal/github/rest/oas
# and internal/buildkite/rest/oas).
# Their issues are dropped as generated code anyway, and analysing them takes
# minutes each time they are regenerated (docs/tools-and-shipping.md#how-the-checks-run).
set -euo pipefail
go list ./... |
  grep -v -E '/internal/(github/(graphql/(exec|model)|rest/oas)|buildkite/rest/oas)$' |
  sed 's|^github.com/jay-aye-see-kay/digital-twins|.|'
