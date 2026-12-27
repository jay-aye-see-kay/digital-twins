# Workflow commands the runner leaves

`github-runner` writes `::group::`, `::error::` and their like as a log has them, and leaves the rest of [GitHub's workflow commands](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-commands) in the log as they are:

- `::add-mask::`, which would hide a value from then on.
- `::stop-commands::` and its end.
- Annotations: an `::error file=…,line=…::` is a line of the log, and no annotation of the job's check run.
- `GITHUB_STEP_SUMMARY`, which is written and which nothing reads: GitHub shows it on the run's page, and no API has it.
- `ACTIONS_STEP_DEBUG`, by a secret or a re-run with debug logging: a `::debug::` is always left out.
