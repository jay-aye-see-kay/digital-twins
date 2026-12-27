# 369: The runner, while a job runs

Depends on: 366

## Goal

A run that is cancelled while `github-runner` has its job stops as GitHub's runner stops one, and a job that runs reads with its steps.

## Context

[The runner](../../docs/actions-runner.md) noticed a cancel between steps only, finished the step that ran, and had its report refused. The page on cancelling says what a runner does: it asks each unfinished step's `if` again, and interrupts what has to stop.

## In scope

- The twin says that a job's runner was asked to stop it (`stopping`, in the job as it is handed).
- The runner hears of it without polling, interrupts the step, runs the steps on `always()` and `cancelled()`, and ends the job `cancelled`.
- A report as each step starts.

## Out of scope

- The other workflow commands (backlog).

## Done when

- [x] A cancelled run's running step is interrupted, its clean-up steps run, and the run ends `cancelled`.
- [x] A running step on `always()` goes on to its end.
- [x] The steps are in the API as each starts.

## Outcome

`github-runner` stops a job as the page on cancelling says a runner does ([the rule](../../docs/actions-runner.md#a-job-that-is-stopped), `internal/jobrunner/halt.go`), and tells the steps as each starts.

- **GitHub's half**: the job as it is handed has `stopping`, that its runner was asked to stop it. Nothing else of the twin's changed.
- **The runner** waits for the twin's word while a job runs, with no polling. The step that runs has its `if` asked again: it goes on if that holds, else `SIGINT`, `SIGTERM` after 7.5 seconds and a kill after 10, as documented. Steps on `always()` and `cancelled()` run, and the job ends `cancelled`.
- **A report as each step starts**: a job that runs reads with its steps. It costs an event a step.
- **Found**: a process that inherits an ignored `SIGINT`, as one started from a shell's background job does, isn't stopped by it, and takes the 7.5 seconds. The test then takes that long. The command catches the signal itself, so its steps have the default.
- **Remembered**, and labelled so: the line a cancelled step's log ends with.
- **Backlog**: `runner-live-steps.md` is done and gone; `runner-commands-left.md` has the workflow commands that are left.
- The agreement suite selects what it did.
