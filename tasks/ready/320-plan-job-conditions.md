# 320: A plan holds any condition a job can have

Depends on: 313, 314

## Goal

A run's plan can say every `if:` that [the planner](../../docs/actions.md#conditions-a-plan-has-no-word-for) works out, and a runner's report the outputs those read, so that a common workflow isn't refused when pushes start runs.

## Context

[The note](../backlog/plan-conditions.md), which goes with the card, and what card [314](../done/314-workflow-expressions-matrix.md) proposed: `if` in a planned job, for what the five words of `when` can't say, and `outputs` in the report that ends a job. `workflowplan.Condition.Holds` is there and tested. The event isn't released yet, so its shape may change cleanly.

## In scope

- The two fields, their checks before anything is recorded, a column for each, and the story builder's words. The one place that says when a job runs asks the condition too, in a first attempt, under a stop, and in a re-run, where a copied job brings its result and outputs.
- `needs.x.result` for each result there is, a matrix and `continue-on-error` among them, by the page or labelled believed (A41); outputs' limits by the page.
- What a job's `if` may read that nobody has told: refused by name at the report that would settle it, before it is recorded.

## Out of scope

- Starting runs. Matrices from outputs. Step conditions.

## Done when

- [ ] Every condition 314 lists as common plans and plays out rightly in a table: `!failure() && !cancelled()`, `always() && needs.x.result == 'success'`, `needs.x.outputs.y == 'true'`, and mixtures.
- [ ] Random plans with conditions agree with an independent telling, across stops and re-runs.
- [ ] A saved log loads to the same bytes, and a plan without the new fields saves as before.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
