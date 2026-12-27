# 343: Actions' jobs run by rules

Depends on: 311, 317, 332, 338

## Goal

A harness says once how jobs end ("`test` passes in 90 seconds, fails one time in ten with this log, leaves this report"), and a push, a dispatch or a re-run then has its whole run by itself, on the twin's clock, as on Buildkite's twin.

## Context

The rules and their engine are cards [311](../done/311-script-runner-rules.md) and [327](../done/327-buildkite-runner-rules.md); Actions' reports are cards 304, 317, 325, 331. Without this a consumer must play the runner for every job. What earlier Outcomes left: `Wake` asks `Check` first; outcomes of several events are counted as they are applied; a rule reports `outputs` (`{}` when none) where a later `if` reads them; a report that would be refused fails its job with the reason in the log.

## In scope

- `POST /_twin/runners` and the seed's form for GitHub's twin, in the same shape as Buildkite's where they mean the same: match by repository, workflow (path or name), job (id, name, matrix values), event, branch, labels of `runs-on`, attempt; an outcome with a conclusion, times to start and to run, steps with theirs, log, outputs, annotations, artifacts, a check's summary; shares and sequences ("fails twice, then passes"); order and default.
- Jobs waiting (`needs`, a group, `max-parallel`), stopped while running (a cancel, `if: always()` steps, the five minutes), out of time, re-run (attempt), of an expression matrix.
- What can't be ended by a rule, such as an unmodelled job, is said by name.

## Out of scope

- Running a step's script. Rules by GraphQL or REST: this is the harness's.

## Done when

- [ ] A push to a pull request with tests in a matrix, a flaky job and a deploy that needs them runs to the end with nothing else asked; `gh run watch` ends; the merge gate, webhooks, logs and artifacts are as if a runner had reported.
- [ ] A month of pushes with rules, in a seed and by HTTP, gives the same runs for the same seed and clock, and its saved log loads to the same bytes, with the rules or without.
- [ ] Rules against jobs played by hand: a random comparison on the same events.
- [ ] The docs say what a rule may say, once, for both twins, with what differs.
- [ ] The design doc says what was built, and `docs/releases/v0.0.9.md` what a saved log no longer loads.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
