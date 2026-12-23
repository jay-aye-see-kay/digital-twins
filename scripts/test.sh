#!/usr/bin/env bash
# Every test, at the settings that cost least (docs/tools-and-shipping.md#how-the-checks-run):
# each test binary on 2 cores (-cpu 2), 4 packages at a time. Arguments go to
# `go test` (-short, for check). The fidelity package, the slowest, runs beside
# them on 4 cores, and verbosely, so the one replay of the recordings also
# prints its report.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

log=$(mktemp)
trap 'rm -f "$log"' EXIT
go test -v -cpu 4 -timeout 30m "$@" ./internal/fidelity >"$log" 2>&1 &
replay=$!

# shellcheck disable=SC2046 # word splitting of the package list is intended
go test -cpu 2 -p 4 -timeout 30m "$@" $(go list ./... | grep -v '/internal/fidelity$')
rest=$?

wait "$replay"
fidelity=$?
if [ "$fidelity" -ne 0 ]; then
  grep -v -E '^(=== (RUN|PAUSE|CONT|NAME)|--- PASS|PASS$)' "$log"
else
  # The report TestReplay logs: what `mise run fidelity` prints.
  awk '/^=== RUN   TestReplay$/ { on = 1; next } /^--- (PASS|SKIP): TestReplay / { on = 0 } on' "$log"
  tail -n 1 "$log"
fi
[ "$rest" -eq 0 ] && [ "$fidelity" -eq 0 ]
