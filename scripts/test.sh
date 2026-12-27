#!/usr/bin/env bash
# Every test that this code hasn't passed yet, in this checkout or another
# (docs/tools-and-shipping.md#tests-that-passed-arent-run-again), at the settings
# that cost least (docs/tools-and-shipping.md#how-the-checks-run). What the replay of
# the recordings reports is printed too, from the run that passed.
#
#   scripts/test.sh [-short] [-fresh] [-why] [packages]
#
# -fresh runs them all, whatever has passed (or SUITE_FRESH=1, for a mise task);
# -why says what would run, and runs nothing.
set -euo pipefail
cd "$(dirname "$0")/.."
# A missing gh, npm or git fails here, and isn't skipped, however this is called: it is in
# the key, so one that skipped would have results of its own (TWIN_GH_REQUIRED= skips).
export TWIN_GH_REQUIRED="${TWIN_GH_REQUIRED-1}"
exec go run ./scripts/suite "$@"
