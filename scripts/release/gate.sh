#!/usr/bin/env bash
# The checks a release must pass (docs/releasing.md): generated code up to date,
# lint and format, the whole test suite (not check's -short), and the fidelity
# replay. Run by `mise run release` before tagging, and by the release workflow
# before building. Report only: it changes nothing but generated files, and fails
# if regenerating changed any.
set -euo pipefail
cd "$(dirname "$0")/../.."

export TWIN_GH_REQUIRED=1

mise run gen
if [ -n "$(git status --porcelain)" ]; then
  echo "release gate: the working tree differs after mise run gen (stale generated code?):" >&2
  git status --short >&2
  git --no-pager diff --stat >&2
  exit 1
fi

# shellcheck disable=SC2046 # word splitting of the package list is intended
golangci-lint run $(go list ./... | grep -v -E '/internal/github/graphql/(exec|model)$' | sed 's|^github.com/jay-aye-see-kay/digital-twins|.|')
golangci-lint fmt --diff
oxfmt --check --disable-nested-config
# The full fidelity package can exceed Go's default 10-minute timeout on CI.
go test -timeout 30m ./...
mise run fidelity
