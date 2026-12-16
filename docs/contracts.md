# Offline workflow contracts

> Execute a small, source-linked set of consumer workflows without GitHub access.

Run `mise run contracts` in the dev shell. `cmd/contracts/main.go` is the explicit registry: each entry names its scenario, exact Go test or subtest, GitHub documentation and limitations. All entries are required. The report's denominator is **registered examples only**, not API coverage, a fidelity score, or a claim that the workflows have passed against GitHub.

The runner invokes `go test -json -count=1` on selected parent tests in `internal/server`, with `GOPROXY=off` and `GOSUMDB=off`. It requires an explicit pass for each registered test/subtest, detects skipped or failed descendants and skipped parents, and reports missing cases. It exits nonzero for any missing, skipped or failed case, a failed test process, invalid JSON, or an empty registry. On failure it prints test output and stderr for diagnosis. Dependencies and the Go toolchain must already be installed locally. Tests use local HTTP servers; no live service or credentials are needed.

The ingestion examples cover user and installation viewers, pagination, checkpoint ties and refreshing children. Under-change pagination is **believed**, not a live capture: capture a multi-page `UPDATED_AT` traversal with an intervening edit before claiming live evidence. The lifecycle example exercises retitle, close and reopen across REST and GraphQL; sync checks a 100/101 page boundary and selected nested review data. Download examples check private content and archives through local redirects for two origin configurations, a twin-specific routing guarantee rather than GitHub redirect-host fidelity. Sources and case-specific boundaries are printed in the report.

To add a case, add an offline test with meaningful assertions, then register its exact name, scenario, authoritative source and honest limitations. Register important subtests individually: merely registering their parent cannot detect a deleted child. Test the report logic with `go test ./cmd/contracts`. This report is independent of `mise run fidelity` and its real-GitHub recordings; passing one does not imply passing the other.
