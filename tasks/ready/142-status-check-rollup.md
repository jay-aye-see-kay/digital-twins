# 142: The status check rollup over GraphQL

Depends on: 141

## Goal

gh's default `gh pr view`, `--comments` and `--json statusCheckRollup` work against the twin: `Commit.statusCheckRollup`, `PullRequest.statusCheckRollup`, the contexts (`StatusContext`, `CheckRun`), the counts by state, `Commit.checkSuites`, and the read fields of `CheckRun`, `CheckSuite`, `CheckAnnotation` and `CheckStep`.

## Context

[Checks domain: derived state](../../docs/domain-checks.md#derived-state) for the rollup's contexts and state, and the consumers it lists. gh's queries are in [server: pointing gh at the twin](../../docs/server.md) (`cmd/github-twin/gh_test.go`'s `checksField` cases). `CheckSuite.workflowRun` is null for every suite until card 146 (correct: no suite is Actions'); `isRequired` is card 144's and stays not implemented here.

## In scope

- The rollup and its state, contexts (latest status per context, latest run per name per suite), `checkRunCount`, `checkRunCountsByState`, `statusContextCount`, `statusContextCountsByState`, positional cursors; `Status.combinedContexts`.
- `CheckRun`, `CheckSuite` (`app`, `branch`, `checkRuns` with `filterBy`, `commit`, `creator`, `matchingPullRequests`, `repository`, `status`, `conclusion`), `CheckAnnotation` with its position and span, `CheckStep` (empty for an App's run); node IDs (`CR_`, `CS_`, `SC_`, believed) and `node(id:)`.
- Agreement: REST and GraphQL agree about runs, suites and statuses ([api agreement](../../docs/api-agreement.md)).
- gh: move `pr view` (default and `--comments`) and `--json statusCheckRollup` from not implemented to works in `gh_test.go`; update `declaredGhDiffs` where the differential now agrees.

## Out of scope

Mutations (143), `isRequired` and gh `pr checks` (144), workflow runs (146).

## Done when

- [ ] Workflow test `TestConsumerReadsRollup` (a pull request whose head has statuses and an App's runs: the rollup's state and counts as gh reads them, through each state change), registered in `cmd/contracts`; the gh tests above pass.
- [ ] Docs: `docs/checks.md`, server.md's gh table; milestones row 5.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained.
