# 368: Actions fetched from the twin

Depends on: 366

## Goal

A step that uses an action runs it for real: fetched as GitHub's runner fetches it, from the workspace or from a repository of the twin's, and run by its `action.yml`.

## Context

[`github-runner`](../../docs/actions-runner.md#uses) refused every action but `actions/checkout`, for which it has a stand-in. Release workflows use actions: a twin whose world has a copy of one should run it.

## In scope

- `./path` and `owner/repo[/path]@ref`, by the repository's tarball over the API.
- `composite`: inputs, its own steps and outputs, `github.action_path`.
- `node20` and `node24`: `main` and `post`, `INPUT_…`, `STATE_…`.
- The rest refused by name.

## Out of scope

- `pre`, images, a mirror of an action as a story of the base world.

## Done when

- [x] A composite action by its path, and a JavaScript one by its repository, run with inputs, outputs and a post step.
- [x] An action by an image, and one that the twin hasn't got, fail their step by name.

## Outcome

`github-runner` fetches and runs actions ([the rule](../../docs/actions-runner.md#uses), `internal/jobrunner/actions.go`): `./path` from the workspace, `owner/repo[/path]@ref` as the repository's tarball over GitHub's own API; `composite`, and `node20` and `node24` with `main` and `post`.

- **What is public is fetched with no credential**, else with the job's token: GitHub's runner has a credential of its own, so a job with `permissions: {}` can still use a public action. Found by the test, whose job has none.
- **The stand-in for `actions/checkout` is now only for a twin without that repository.**
- **A dry run, and no evidence**: the real `actions/checkout` (its `action.yml` and `dist` at `f548e57e`, pushed to a public `actions/checkout` of a twin with the tag `v6`) ran unchanged, `main` and `post`, and checked the repository out through the proxy with the job's token. Nothing of it is in the suite: a test may not fetch it.
- **Decided** (twin, in the doc): the machine's `node` runs an action whatever version it names; composite actions ten deep at most; `pre` is refused by name, as it runs before a job's steps, which nothing here does.
- **Found, not fixed**: the twin answers 501 by name for the tarball of a ref that isn't there, so an action at a ref that its repository hasn't got fails the step with that, and not with the advice to push a copy.
- **A `::debug::` line is now left out of a log**, as on GitHub without `ACTIONS_STEP_DEBUG` (documented). 366 wrote it as `##[debug]`.
- **Backlog**: `runner-fetched-actions.md` is rewritten to what is left: `pre`, a story that mirrors an action, node by version.
- The agreement suite selects what it did.
