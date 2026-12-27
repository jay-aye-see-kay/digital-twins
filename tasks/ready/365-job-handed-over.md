# 365: A job as a runner is handed it

Depends on: 364

## Goal

Whoever plays a runner gets a job's workflow file and its contexts from the twin, as GitHub hands them to a runner, with what the twin doesn't know named.

## Context

[Who runs a job's steps](../../docs/actions-runner.md) decided on a runner beside the twin. GitHub works out `github`, `needs`, `matrix`, `strategy` and `inputs` and sends them with the job; the twin worked them out to plan the run and kept none. A runner that worked them out again would be a second copy of GitHub's rules.

## In scope

- The domain keeps what it knew of each run that it started.
- `GET /_twin/actions/job?job=<ID>`, a read.
- `workflowplan`: a value told as JSON with what isn't known listed, read back; and a scope for a step's expressions and its `if`.
- A tag pushed with git, as the test: `on: push: tags:`, and `github.ref`, `ref_name` and `ref_type` of a tag.

## Out of scope

- The runner (366). Releases, and `on: release`.

## Done when

- [x] A pushed tag's jobs are handed with the contexts of a tag, a job that needs another with its result and outputs.
- [x] What isn't known is refused by name when an expression reads it.
- [x] A told run's job is refused by name, and a saved log hands the same.

## Outcome

`GET /_twin/actions/job?job=<ID>` hands a job as GitHub hands one to a runner: its workflow file, and `github`, `inputs`, `needs`, `matrix` and `strategy`, with a JSON pointer for each place the twin doesn't know. The rule and its labels are in [Actions](../../docs/actions.md#handing-a-job-to-a-runner).

- **The domain keeps what it knew of a run that it started** (`actions_handoff.go`): the context it planned with, the file's text and the commit. It is no event: a saved log works it out again as it loads, which the test holds.
- **`workflowplan`** tells a value with what isn't known named (`Told`, `Retold`), and works out a step's expressions and its `if` (`Scope`), so a runner has GitHub's expressions without a second copy of them.
- **Tags were built already**: the test pushes `v1.2.0` with git, and `on: push: tags:`, `github.ref`, `ref_name` and `ref_type` are as documented. A branch's push starts nothing of a workflow for tags alone.
- **Decided** (twin, in the doc): the contexts are GitHub's own, so `server_url` is `https://github.com` and a runner puts in the twin's address; a matrix's values are texts; a told run's job is a 422 by name, as the control plane has no 501.
- **Found**: `github.event` lacks the members that the twin's payloads don't have, so the file at `GITHUB_EVENT_PATH` is short of GitHub's. A script that reads a missing member gets nothing, and can't be refused: noted in the doc.
- The agreement suite selects what it did: no served field or operation changed.
