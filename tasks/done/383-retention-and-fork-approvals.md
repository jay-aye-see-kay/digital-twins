# 383: Retention of artifacts and logs, and who of a fork needs approval

Depends on: 382

## Goal

Two more of Actions' settings are read and set over REST and decide what they decide on GitHub: for how long artifacts and logs are kept, and which contributors' pull requests from forks wait for approval.

## Context

[Actions configuration](../../docs/actions-config.md). The twin has both rules with GitHub's defaults built in: [artifacts](../../docs/actions.md#artifacts) and [logs](../../docs/actions.md#logs) for 90 days, and [a first contribution from a fork](../../docs/actions.md#a-run-that-isnt-started) listed as `approval-needed`. No capture.

## In scope

- `GET` and `PUT` of `…/actions/permissions/artifact-and-log-retention` and `…/fork-pr-contributor-approval`, of a repository and of an organisation, in both versions.
- The effect of each on what the twin already models.

## Out of scope

- Approving a run; a private repository's fork settings; the retention of checks, runs and statuses, which the page announces for later.

## Done when

- [x] An artifact uploaded after the setting expires by it, and a log is gone by it.
- [x] With `all_external_contributors`, a fork's pull request by somebody who has contributed waits for approval too.
- [x] `mise run verify` passes.

## Outcome

**Built**, by the Actions-configuration agent, and finished by the releases agent from its unverified WIP (`c61ab152`): `GET` and `PUT` of `…/actions/permissions/artifact-and-log-retention` and `…/fork-pr-contributor-approval`, of a repository and of an organisation, in both versions. The rules and how sure each is: [Actions configuration](../../docs/actions-config.md). In code: `events_actions_settings.go` (`orgdomain`), `actions_settings.go` (`orgproj`), `service_actions_settings.go`.

**What each decides**: an artifact is kept for its repository's days, or its own `retention_days` if those are fewer; a log is gone after the days its repository keeps logs for now; and with `all_external_contributors` a fork's pull request waits for approval though its author has contributed.

**What was failing, and why**

- `TestArtifactsTold` (`prdomain`) and `TestArtifactControl` (`internal/server`) still asked that 91 `retention_days` be refused "from 1 to 90". The WIP had decided otherwise: more than the repository keeps is cut to that, as the upload action does with a warning (believed), and only more than 400, the most any repository can keep, is refused. The tests now say so: 91 is taken, 401 refused.
- `internal/github/joblog`'s tests built a `prproj.JobLog` without the new `Kept`, so every log read as expired. They give it `joblog.Retention`.

**Decision for Jack**: 91 days where the repository keeps 90 was a refusal by name until now, and is a silent cut. If the refusal was the wanted behaviour, it is one line in `checkArtifacts`.

**The agreement suite**: as the WIP left it: the eight operations listed or sent by a writes test, one bump case. No mutants were run.

**Checked**: `mise run verify` exits 0, fidelity 0 unexplained, no recording changed.
