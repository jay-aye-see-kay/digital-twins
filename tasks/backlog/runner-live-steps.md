# The runner, while a job runs

`github-runner` reports a job twice, as it starts and as it ends ([what differs](../../docs/actions-runner.md#what-it-doesnt-do)). GitHub's shows each step as it starts, with its log so far.

- A report as each step starts and ends, so a job in progress reads with its steps (the twin takes early logs already).
- A cancel, or the job's time, stops the step that runs: the runner hears of it by the log (`workflow_run_cancel_requested`), kills the process, runs the steps on `always()` and reports within GitHub's 5 minutes.
- `::add-mask::`, `::stop-commands::`, `GITHUB_STEP_SUMMARY` somewhere it can be read.
