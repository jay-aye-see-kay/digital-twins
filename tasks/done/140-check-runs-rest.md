# 140: Check runs over REST

Depends on: 139

## Goal

A GitHub App can create, update and read check runs on the twin over REST, with their output and annotations, and a consumer can list a commit's check runs: the `checks/runs` operations, reads and writes together.

## Context

[Checks domain](../../docs/domain-checks.md): only an App with `checks:write` may write a check run; a user's token is refused. The base world's only App, `acme-reader`, has read permissions ([base world](../../docs/base-world.md)), so this card adds a CI App to it (`acme-ci`, installed on `acme`'s repositories with `checks:write` and `statuses:write`, its key derived as `acme-reader`'s is, a fixed installation token) through card 081's App events ([server: Apps](../../docs/server.md)).

## In scope

- Events `check_run_created` and `check_run_updated`, with the implicit suite (one per App per head SHA, made by the first run), statuses and conclusions validated (a conclusion completes the run; `completed` needs one), output with at most 50 annotations a request, appended on update; only the App that made a run updates it. Story builder: `w.Repo("acme/api").App("acme-ci").CheckRun(sha, "build").Starts().Completes("failure", output)`.
- REST `checks/create`, `checks/update`, `checks/get`, `checks/list-for-ref` (`check_name`, `status`, `filter=latest|all`, `app_id`), `checks/list-for-suite` and `checks/list-annotations`, both versions; a check run's `app`, `check_suite { id }`, `pull_requests` and URLs; the refusals: a user's token (403 `You must authenticate via a GitHub App.`), an App without `checks:write`, another App's run.
- The stale rule: a run not completed 14 days after it was made reads `completed` and `stale`, at read time on the simulated clock.
- The 1000-runs-per-name limit refused by name (`ErrUnmodelled`) rather than modelled, until captured.
- Agreement entities for check runs over REST only for now (GraphQL is card 142).

## Out of scope

Suite operations, rerequests and preferences (141); GraphQL (142, 143); Actions as the App (146).

## Done when

- [x] Workflow test `TestConsumerReadsAppCheckRuns` (the CI App queues, starts and completes two runs with annotations on a pull request's head; a consumer lists them for the ref and reads the annotations; alice's token is refused), registered in `cmd/contracts`.
- [x] Docs: `docs/checks.md` and domain-checks.md updated; base-world.md for `acme-ci`; milestones row 5.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained.

## Outcome

The base world's `acme-ci` installation reports check runs through both REST versions. Creation and updates share the event log with the story builder. The first run establishes the suite; the projection derives staleness from simulated time. The two consumer workflows cover reading runs and their appended annotations, refusing user writes, and reconciling a named App check across head changes without duplicating unchanged results.

Agreement adds a checks shard with REST-only entities, both-version comparisons, write/read-back cases and a checks-only clock advance. Existing sampling, canary and trace-skip rules are unchanged. The bump suite checks that neither event changes its pull request's `updatedAt`.

`mise run verify` passed. Offline `mise run fidelity` reported zero unexplained differences; milestone 5 has 9 of 15 REST operations, 16 of 177 GraphQL fields and no mutations implemented. No check scenarios are recorded: the new behaviour remains believed, not verified against GitHub. See [checks](../../docs/checks.md) and [the domain model](../../docs/domain-checks.md) for assumptions and refusals.
