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

- [x] Workflow test `TestConsumerReadsRollup` (a pull request whose head has statuses and an App's runs: the rollup's state and counts as gh reads them, through each state change), registered in `cmd/contracts`; the gh tests above pass.
- [x] Docs: `docs/checks.md`, server.md's gh table; milestones row 5.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained.

## Outcome

Commit and pull request rollups, combined contexts, counts, suite and run reads, annotations, filters, positional cursors and node lookup are implemented. `TestConsumerReadsRollup` checks both kinds of context through a retry. State is resolved only when selected; the [unsettled verdicts](../../docs/checks.md) and mixed reads for partially permitted Apps are refused explicitly. The review also tightened run rerequests: a superseded run or an unfinished suite cannot reset active work.

The real pinned gh passes default `pr view`, `--comments` and `--json statusCheckRollup`. gh also reads Projects separately; the empty PR connection is guarded by `TestNoProjectCause`, not support for Projects. The [differential](../../docs/server.md#gh-against-the-lab-github-and-the-twin) now compares view and no-checks cases directly. Only `pr status` still has a declaration; required checks on a populated PR remain card 144.

Agreement compares REST and GraphQL runs, suites and annotations, reads suite writes back through GraphQL and checks rollups against REST reports, including private, empty and missing PRs. Three new entities and the expanded comparisons increase the checks shard's cells and requests. Sampling and skip rules are unchanged. The main session ran the mutation gate once for cards 140–142: it passed. The exhaustive matrix grew to 588,444 cells; verify and check at seed 1 both caught 27 of 30 realistic and 2 of 3 adversarial mutants, unchanged ([scores](../../scripts/mutants/scores.txt)).

`TWIN_GH_REQUIRED=1 mise run verify` passed. Offline `mise run fidelity` reported zero unexplained differences. Milestone 5: 15 of 15 REST operations, 106 of 177 GraphQL fields and 0 of 5 mutations implemented. No new recordings: these checks rules remain believed, not observed.
