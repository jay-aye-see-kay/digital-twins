# 320: A plan holds any condition a job can have

Depends on: 313, 314

## Goal

A run's plan can say every `if:` that [the planner](../../docs/actions.md#conditions-a-plan-has-no-word-for) works out, and a runner's report the outputs those read, so that a common workflow isn't refused when pushes start runs.

## Context

The backlog's note on plan conditions, which went with the card and is gone, and what card [314](../done/314-workflow-expressions-matrix.md) proposed: `if` in a planned job, for what the five words of `when` can't say, and `outputs` in the report that ends a job. `workflowplan.Condition.Holds` is there and tested. The event isn't released yet, so its shape may change cleanly.

## In scope

- The two fields, their checks before anything is recorded, a column for each, and the story builder's words. The one place that says when a job runs asks the condition too, in a first attempt, under a stop, and in a re-run, where a copied job brings its result and outputs.
- `needs.x.result` for each result there is, a matrix and `continue-on-error` among them, by the page or labelled believed (A41); outputs' limits by the page.
- What a job's `if` may read that nobody has told: refused by name at the report that would settle it, before it is recorded.

## Out of scope

- Starting runs. Matrices from outputs. Step conditions.

## Done when

- [x] Every condition 314 lists as common plans and plays out rightly in a table: `!failure() && !cancelled()`, `always() && needs.x.result == 'success'`, `needs.x.outputs.y == 'true'`, and mixtures.
- [x] Random plans with conditions agree with an independent telling, across stops and re-runs.
- [x] A saved log loads to the same bytes, and a plan without the new fields saves as before.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `if` in a planned job, `outputs` in the report that ends one (`check_run_updated`), a column for each, and `JobRef.Outputs` in the story builder; `If` is a field of `PlansJobs`. The rules and how sure each is: [conditions](../../docs/actions.md#conditions-a-plan-has-no-word-for), [outputs](../../docs/actions.md#outputs-of-a-job) and [cancelling](../../docs/actions.md#cancelling). In code, [`actions_condition.go`](../../internal/eventlog/prdomain/actions_condition.go): the words of `when` and an `if` are asked in the same place, through `workflowplan.Condition`, so that a stop and a re-run have one rule for both. Contract: "Build only what a pull request changes".

**Tests.** `TestCommonConditions` plans 16 `if`s from a file and plays each through eight courses of a run. `TestRunsBesideAModel` gives half the keys of 800 random plans a random condition, told a second time in the test without reading an expression, across reports with and without outputs, cancels, waits and re-runs. 13 faults put into the code by hand are each caught by a test, three of them once a test was made sharper; a 14th showed a line that did nothing, which went. A saved log is loaded to the same bytes in both and in the tests of matrices, re-runs and the clock.

**Decisions**

- **An `if` in a plan is GitHub's own language, whole**: without a status function it is `success() && …`, as in a file. 314's planner dropped a known `always()` and left `needs.x.result == 'success'` to mean itself, so the same text would have meant one thing in a file and another in a seed. The planner now leaves `always() && …`.
- **A matrix's outputs are taken**, where the proposal refused them: the page says that they are combined, that the last job to set one has it, and that an empty one isn't set.
- **Outputs nobody told are refused at the report that ends their job**, if any `if` still to be asked could read them, however the other jobs end and if the run is cancelled, since no later report could tell. `{}` always gets past. So a harness may now and then have to say `{}` where it wouldn't have mattered.
- **An `if` that fails** (`fromJSON` of an empty output) is refused by name at the report or the re-run that would have it asked. If the clock or a stop brings it on, the job doesn't run (twin): the alternative was a clock that can't be moved.
- **In a run asked to stop**, whether a job is `skipped` or `cancelled` is asked as if each cancelled job had passed, with outputs nobody knows; one that hangs on those is `cancelled` (believed, A6).
- **A job on `cancelled()`** is queued once the run is asked to stop.
- **A job of a matrix run again alone** and skipped at once, which only `cancelled()` brings about, keeps its own name and doesn't stand for the matrix beside the copied ones. Random plans found it.
- **Outputs over the page's limits are refused by name**, as what GitHub does with them isn't said (A46).

**To the merge gate** a job whose `if` isn't settled doesn't exist, so a required check of its name is expected. A skipped one passes (documented): the contract's required job is one that runs, to fail, when something failed. A required job on `!failure() && !cancelled()` lets a failed build merge, on GitHub too.

**Assertions changed**

- `TestConditions`: six expected texts have `always() && ` in front.
- `TestHolds`: an `if` without a status function no longer holds after a failure, a skip or a stop, and that it reads another context is `Check`'s to say (`TestCheck`).
- `TestFilesPlansAreTaken` takes the files whose conditions it left out.
- `TestRunsBesideAModel` has a model of its own for conditions, and 800 plans in place of 400.

**For later cards**

- **Starting runs**: a `workflowplan.Job` is a `prdomain.PlannedJob` field by field, `If` too. `workflowplan.Condition.Check` is asked by the planner, so the domain refuses none of its conditions. An `if` over `vars` is still refused.
- **Runner rules and a real runner** have to say `outputs`, `{}` if there are none, or a report is refused where an `if` reads them.
- **Matrices from outputs**: the outputs are there (`planJobs.outputs`), in the domain alone. The plan would have to be expanded later than the request.
- **Reusable workflows**: "the last successful completing" one sets an output there, which differs from a matrix's.
- The projection keeps `outputs` as told and nothing reads them; `needs` of an expression elsewhere would.

**Nothing saved stops loading**, and no ID moved. **The agreement suite** selects, samples and skips as before. No mutants were run.

**Least sure**: which waiting jobs are cancelled and which skipped (A6); `success` for a failure under `continue-on-error` (A41); that the last of a matrix's jobs to end, and not to start, has an output.

**Network.** Ten ordinary pages of `docs.github.com`. No API, account or token.

`mise run verify` exit 0, with main and its cards 313, 316, 317 and 319 merged in. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed.
