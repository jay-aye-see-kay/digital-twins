# 367: Artifacts between jobs

Depends on: 366, 368

## Goal

A job that builds leaves an artifact, and the job that needs it downloads it, with the workflow written as for GitHub: `actions/upload-artifact` and `actions/download-artifact`.

## Context

A release workflow often builds in one job and releases in another. GitHub's two actions speak to a service of its own that [no page describes](../../docs/actions.md#artifacts), so they can't run against the twin, even from a mirror. [The runner](../../docs/actions-runner.md) has a stand-in for `actions/checkout` already.

## In scope

- The twin tells a job's runner what its run's jobs left: `GET /_twin/actions/artifacts?job=`.
- The runner's own upload and download, by the actions' own inputs, and by name what they don't do.

## Out of scope

- The actions' service itself. Artifacts of another run or repository.

## Done when

- [x] A job's artifact is downloaded by the job that needs it, by name, all of them, and by pattern.
- [x] What was left is in GitHub's API as any artifact.
- [x] An input that isn't done, a name that is taken and an artifact that isn't there fail their step by name.

## Outcome

A workflow that uploads an artifact in one job and downloads it in the next runs as written for GitHub ([the rule](../../docs/actions-runner.md#artifacts-between-jobs)).

- **GitHub's half**: `GET /_twin/actions/artifacts?job=<ID>` tells a job's runner what its run's jobs left, each with a link to its archive that needs no credential, as GitHub tells a runner in its own protocol. So a job needs no `actions: read` to download, as on GitHub. The upload was there (`POST`, card 345).
- **The runner's own** upload and download, in place of `actions/upload-artifact` and `actions/download-artifact`, whose service no page describes. They take the actions' own inputs, read in their repositories at the commits the doc names, and refuse by name `overwrite`, `archive: false`, a path that excludes, `artifact-ids`, `skip-decompress` and another run or repository.
- **Decided** (twin, in the doc): two more stand-ins beside the checkout's. Unlike that one, the real actions couldn't run from a mirror. It is the owner's second decision, wider now.
- **Believed**: that a pattern that matches a folder has all in it, as `@actions/glob` does by default (remembered); the lines of the log are the actions' own, remembered.
- **Not done**: the archive's permissions and times, which the action drops too; `compression-level`, which changes no byte that is read.
- This card took the number kept for the release example, which still waits for release assets and will need another.
- The agreement suite selects what it did: no served operation or field changed.
