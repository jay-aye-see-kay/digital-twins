# 380: The `vars` context in workflow expressions

Depends on: 379

## Goal

A workflow file that reads a configuration variable, as in `if: vars.DEPLOY == 'true'`, is planned as on GitHub, where until now it was refused as unknown.

## Context

[Planning a run](../../docs/actions.md#planning-a-run-from-a-file) keeps `vars` unknown "until there are variables". [Card 379](379-actions-configuration-variables.md) built them.

## In scope

- `vars` for a run that the twin starts: the repository's variables over its organisation's that it may read, and an empty text for one that isn't set.
- What the hand-off of a job to a runner has of them, proposed to the card that owns it.

## Out of scope

- An environment's variables, and `secrets` (381).

## Done when

- [x] A push starts a workflow whose job's `if` reads a variable, with the job run or skipped by its value, also for one that isn't set.
- [x] The docs say the rule and how sure it is.
- [x] `mise run verify` passes.

## Outcome

**Built.** A run that the twin starts is planned with `vars`: the repository's configuration variables over its organisation's that it may read (`orgdomain.Domain.ActionsVariables`), as they are when the run starts. `workflowplan.Vars` makes the context, with a new kind of map, `MapOr`, whose property that isn't there is an empty text and not null, as the page says of a variable that isn't set. `TestVarsInARun` plans a `run-name`, an `if` and a `runs-on` through each case. The rules and V9: [the `vars` context](../../docs/actions-config.md#the-vars-context).

**Assertions changed.** Five tests used `vars.X` as their example of a value the twin doesn't know, and now use `github.triggering_actor`, which still isn't known to a plan: in `prdomain` (`TestRunsNotStarted`, `TestNothingMergesPastAMissingRun`, `TestDispatchesOfGroupsUnknown`), `prproj`'s scope story and `server`'s dismissal test. None asserted anything about variables.

**A world that relied on `vars` being unknown** now starts those runs: a file whose outcome hung on a variable was listed as missing with `value-unknown`, and is planned with an empty text instead. That is GitHub's rule, and a saved log that has such a push replays as it was recorded, as a run that wasn't started then is no event.

**For the card that hands a job to a runner** (365, not mine): the plan's context that it keeps now has `Vars`, so the hand-off can give `vars` with one line. `docs/actions-runner.md` still says that `vars` isn't known; that doc is the runner's card's.

**Decided** (believed, V9): the variables are read once, as the run starts, and a re-run has the first attempt's plan.

**The agreement suite** selects, samples and skips as before.
