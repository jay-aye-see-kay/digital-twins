# Offline workflow contracts

> Execute a small, source-linked set of consumer workflows without GitHub access.

Run `mise run contracts` in the dev shell. `cmd/contracts/contracts.txt` is the explicit registry, a table: each row names its scenario, exact Go test or subtest, GitHub documentation (Buildkite's or npm's, for [its](buildkite.md#what-is-built) or [its twin](npm.md#what-is-built)) and limitations. All rows are required. The report's denominator is **registered examples only**, not API coverage, a fidelity score, or a claim that the workflows have passed against GitHub.

The runner invokes `go test -json -count=1` on selected parent tests in `internal/server`, `cmd/github-twin`, the package registries and the servers and commands of Buildkite's and npm's twins, with `GOPROXY=off` and `GOSUMDB=off`. It requires an explicit pass for each registered test/subtest, detects skipped or failed descendants and skipped parents, and reports missing cases. It exits nonzero for any missing, skipped or failed case, a failed test process, invalid JSON, or an empty registry. On failure it prints test output and stderr for diagnosis. Dependencies, the Go toolchain and the pinned `gh` must already be installed locally. Tests use local HTTP servers; no live service or credentials are needed.

The ingestion examples cover user and installation viewers, pagination, checkpoint ties and refreshing children. Under-change pagination is **believed**, not a live capture: capture a multi-page `UPDATED_AT` traversal with an intervening edit before claiming live evidence. The lifecycle example exercises retitle, close and reopen across REST and GraphQL; sync checks a 100/101 page boundary and selected nested review data. Download examples check private content and archives through local redirects for two origin configurations, a twin-specific routing guarantee rather than GitHub redirect-host fidelity. Sources and case-specific boundaries are printed in the report.

The [required-check merge gate](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-status-checks-before-merging) polls REST's combined status and App check runs on the pull request head. It reads merge states over both APIs, checks that attempts to merge with a pending or failed required signal leave the base unchanged, and merges only after CI passes on the up-to-date head. Check-driven merge states and refusals are **believed**, not captured; [C7](domain-checks.md#open-questions) tracks verification. It does not exercise admin bypass, auto-merge or a merge queue.

The App writers' example, [a review gate](app-writers.md#a-review-gate), is one workflow registered step by step (`TestAppReviewGate/...`), then each thing it is refused (`TestAppReviewGateRefusals/...`). Its steps share a world, so a step that fails is `fail` and those after it `missing`. An installation token writing any of it is **believed**: nothing is captured.

The [reviewer App](webhooks.md#a-worked-example) is another, registered the same way (`TestReviewerApp/...`): `examples/reviewer`, a program of its own that hears of everything by its webhook. The test plays the people, and scripts what goes wrong.

[Rulesets](rulesets.md) have two, registered the same way: an App that reviews and merges under two of them (`TestAppUnderRulesets/...`), and a branch moved from its protection rule to one (`TestMoveFromProtectionToARuleset/...`). Each row says what the twin refused by name on the way.

The [merge queue](merge-queue.md#a-worked-example) has one, registered the same way (`TestAppsRunAMergeQueue/...`): a CI and a merge bot, two Apps that take five pull requests through it.

[The runner beside the twin](actions-runner.md#the-runner) has its own, each a pushed tag whose jobs `github-runner` really runs (`TestJobIsHandedToARunner`, `TestRunnerRunsTheSteps`, `TestRunnerUsesActions`, `TestRunnerStopsACancelledJob`, `TestRunnerPassesArtifacts`): they start processes, on the machine the tests run on, and are skipped where it lacks `bash`, `curl`, `jq`, `tar` or `node`. A release by a tag is three more: [the worked example](actions-runner.md#a-worked-example) with the real commands and `gh` (`cmd/github-twin:TestTagPushReleases`, `TestREADMERelease`), and a job that releases over REST with what a release then starts (`TestReleasesAndWorkflows`).

## Adding an example

Add an offline test with meaningful assertions, then one line to `cmd/contracts/contracts.txt`, at the end of its group (a comment heads each group, and the report is in the order of the rows):

    name | test | source | limitations

    Rerequest a review | TestConsumerRerequestsReview | https://docs.github.com/en/rest/pulls/review-requests | A user who reviewed and isn't asked; not teams, a non-writer or a user already asked.
    App beside a twin on a wall clock | cmd/github-twin:TestConsumerReviewsOnAWallClock | https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks | The real command calls an App by itself. Believed, no capture.

| Cell | What |
| --- | --- |
| name | The scenario, as the report prints it |
| test | The exact test or subtest, `TestName` or `TestName/subtest`, in `internal/server`; in another package, `dir:TestName` |
| source | The authoritative page, a link written out in full |
| limitations | What it doesn't cover, and what is believed, not captured |

- Cells are plain text, with no quotes and no `|`; none is empty. A source or a limit several rows share is written out in each.
- Register important subtests individually: merely registering their parent cannot detect a deleted child.
- The table merges as the union of both sides' lines (`.gitattributes`), so two cards that each add a row don't conflict. A row one card edited beside the other's change is there in both versions: `mise run verify` first drops the older, the one the merge base has to the letter (`go run ./cmd/contracts merged`), while the merge is in progress or is `HEAD`, and only where that leaves the name once with the same test. Two edits of one row, and a row both added, are there twice, and the loader refuses them, with a name or a test listed twice, a row without four cells, a test that isn't a test's name and a source that isn't a link, each by file and line. `go test ./cmd/contracts` also refuses a row whose test function doesn't exist, and a row written as Go.
- A row that was a Go literal, `{"name", "test", source, "limits" + believed}`, is the same four values without the quotes, with each constant and concatenation written out and `\"` as `"`.

Test the report logic and the table with `go test ./cmd/contracts`. This report is independent of `mise run fidelity` and its real-GitHub recordings; passing one does not imply passing the other.
