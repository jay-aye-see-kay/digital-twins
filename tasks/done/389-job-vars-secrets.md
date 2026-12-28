# 389: A job's variables and secrets

Depends on: 365, 366, 379, 380, 381

## Goal

A job that the runner runs has its repository's configuration variables and secrets, as a job on GitHub has: `vars`, `secrets`, and a secret hidden in its log.

## Context

[Variables and secrets](../../docs/actions-config.md#what-a-job-has) are stored now, and say what a repository's workflows have. [The hand-off](../../docs/actions.md#handing-a-job-to-a-runner) gave neither, so the runner refused every `vars.X` and every secret but `GITHUB_TOKEN`.

## In scope

- The hand-off's `vars` and `secrets`, none of the second for a fork's pull request, one that nobody can read by name.
- The runner: both contexts, an unset one empty, secrets masked.
- A test that failed once under load: a step that started before the runner had heard of a cancel.

## Out of scope

- Environments' secrets and variables. The limits on how many a job has.

## Done when

- [x] A step reads a variable and a secret, an unset one is empty, and a sealed one fails the step by name.
- [x] A secret isn't in the log.

## Outcome

[The hand-off](../../docs/actions.md#handing-a-job-to-a-runner) has `vars`, as the run was planned with them, and `secrets`, as they are when the job is handed, none for a fork's pull request, and a sealed one among `unknown`. `github-runner` gives a step both contexts, an unset one empty as documented, hides the secrets in the logs, and fails by name a step that reads a secret nobody can read.

- **The race** in `TestRunnerStopsACancelledJob`: a step could start before the runner had heard of a cancel, and was then stopped where the test wanted it skipped. The runner now asks the twin as each step starts, beside what it hears meanwhile.
- **Not tested**: that a fork's pull request has no secrets; the rule is one line on what the job's token already asks.
- The agreement suite selects what it did.
