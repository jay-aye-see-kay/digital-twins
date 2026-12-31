# 425: Workflow runs start faster, in less code

Depends on: 424

Branch: `follow-ups`.

## Goal

What starts a workflow run is worked out once, and a run's state is a column.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- `status` and `conclusion` of `workflow_attempts`.
- The `github` context once for each plan.
- A job's report reads nothing twice, `schedulesDue` asks once, `gateRuns` reads only the runs that can matter.
- No errors from triggers that can only be faults.
- One type for a planned job.
- The merge queues are asked for once after a write, if ties keep their order.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [x] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [x] `mise run verify` passes on `follow-ups`.

## Outcome

**What starts a workflow run is faster than v0.0.10's by hand and by one job's rule, and a run of many jobs by a rule still isn't.** 717 lines of Go out and 453 in; tests 24 out and 150 in; no answer changed.

In ms over HTTP, the least of four runs each in turn at a load of 5, processor time in brackets. "Before" is after card 424, whose push takes most of what is gained on v0.0.10.

|                                        | v0.0.10    | before     | now       |
| -------------------------------------- | ---------- | ---------- | --------- |
| A push that starts a run, with its job | 4.8 (6.1)  | 3.4 (3.9)  | 3.3 (3.8) |
| The same, its job by a rule            | 4.6 (5.9)  | 3.9 (4.8)  | 3.5 (4.4) |
| The same, 6 jobs by a rule             | 5.1 (7.0)  | 8.9 (11.1) | 7.3 (8.8) |
| A dispatch; with its job by a rule     | 1.5, 1.2   | 1.4, 2.1   | 1.3, 1.9  |
| A day of 72 scheduled runs             | 49 (73)    | 110 (148)  | 101 (130) |
| 400 runs listed; by a status           | 15.7, 10.8 | 7.2, 10.7  | 6.7, 1.1  |

Told to the state alone: a pull request of 200 jobs by a rule 2.1 s, now 1.2, one of 10 jobs 19 ms and 16, and a status beside 200 jobs that passed 0.81 ms and 0.46. (3.4 ms, which the review named for v0.0.10, was measured on another load.)

### What changed

- **`status` and `conclusion` of `workflow_attempts`**, kept by the `run_steps` system, where five reads worked them out of the plan and the jobs. A list by status is a condition of SQL.
- **A planned job is one column of JSON**, where it had 17, as only its key, its environment's name and its group are asked for in SQL. With `inJSON` for what a column has so, 336 lines out and 113 in, with the point above.
- **One type for a planned job**: `prdomain.PlannedJob` is `workflowplan.Job`, and so are a group and an environment.
- **The jobs of a run that isn't over are kept** until its row of `running` has another version, which the triggers raise that raised `changed`, and one more for a deployment that is deleted. A report read them four times.
- **The `github` context** is made once for a plan, which takes a third of the time.
- **A rule's start** isn't checked before the engine checks it, as nothing refuses it.
- **The gate** leaves out the jobs that passed and that nobody requires.
- **What a write triggers** has no error, as each was a fault.
- **After every write** three statements less are run where nothing is over, due or owed: a label takes 8% less.

### What shows that nothing changed

- **51,000 random requests** to the binary from before and to this one gave the same status, headers and body, with every webhook's body at the end of each of 70 worlds: runs, attempts, jobs, logs, dispatches, re-runs, cancels, runner rules, reports by hand, environments, groups, schedules, pull requests under required checks, auto-merge, and runs that couldn't be started.
- `TestRunsBesideAModel` holds the kept state of every attempt against its model, after each step of 800 random runs, and every `prdomain` test that reads a suite holds the latest against its jobs.
- New: `TestKeptJobsAreTheRows`, `TestGatesLeaveOutWhatCannotMatter`, `TestMissingRunBesideALaterOne`, and two steps of `TestMergeStateFromChecks`. I took away each condition of the gate's query and each trigger of `running` on jobs, deployments and groups, one at a time: each fails a test but those of a group that something comes into or leaves, which were there before, and where the job's own row changes in the same write.

### Dropped, and why

- **The merge queues asked for once.** Of what is due at one second a landing comes first, then a rule's report, then the end of a group's time. One question for the first and the last can't let the second between.
- **`statedb.Found` for reports**: the check would hand on a suite and a status, 1% of a report, for a type more.
- **All schedules due in one query**, in place of an `OFFSET`: `next_due` would read every schedule there is. `schedulesDue` asks whether there is one, and stops.

### For later cards

- **A rule's reports** are what is slower than v0.0.10, 0.36 ms a write for 0.25. No one thing is a tenth of it: some 50 statements a write.
- **429**: modernc reads the names and types of a query's columns each time it runs, 5 to 8% of a write.
- **What is kept and does change** has a version now, by triggers ([state](../../docs/state.md#what-is-kept-in-memory)).
