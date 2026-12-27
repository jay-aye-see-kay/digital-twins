#!/usr/bin/env bash
# The checks a release must pass (docs/releasing.md): generated code up to date,
# lint and format, the whole test suite (not check's -short), the fidelity
# replay among them. Run by `mise run release` before tagging, and by the release workflow
# before building. Report only: it changes nothing but generated files, and fails
# if regenerating changed any.
set -euo pipefail
cd "$(dirname "$0")/../.."

export TWIN_GH_REQUIRED=1
# No git identity or settings of the machine's own, as on the workflow's runner:
# a test that commits without naming who fails here too, not only there.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.useConfigOnly GIT_CONFIG_VALUE_0=true

mise run gen
if [ -n "$(git status --porcelain)" ]; then
  echo "release gate: the working tree differs after mise run gen (stale generated code?):" >&2
  git status --short >&2
  git --no-pager diff --stat >&2
  exit 1
fi

# shellcheck disable=SC2046 # word splitting of the package list is intended
golangci-lint run $(scripts/lint-packages.sh)
golangci-lint fmt --diff
oxfmt --check --disable-nested-config
# Every test, with the fidelity replay's report: TestReplay fails on what
# `mise run fidelity` fails on, so the replay isn't made a second time.
# -fresh: a release rests on no result of an earlier run.
scripts/test.sh -fresh
