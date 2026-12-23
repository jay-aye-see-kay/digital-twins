# 186: `check_run` and `check_suite` webhooks

Depends on: 182

## Goal

An App is told to check a new head, to run a check again, and that someone pressed one of its buttons.

## Context

[Who gets a delivery](../../docs/webhooks.md#who-gets-a-delivery) and [events](../../docs/webhooks.md#events). [Domain-checks](../../docs/domain-checks.md) has the model: a push makes a queued suite per App in the push's own tick, a suite's status is derived, and a run's `actions` are stored in its event and read by nothing.

## In scope

- `check_suite` `requested`, for each suite a push made, to that suite's App only; `completed`, when a run event takes the derived status to `completed`, to every App with Checks read; `rerequested`, to its App only. A suite made by the App itself is `withheld` (W13).
- `check_run` `created` and `completed`, to every App with Checks read (another App's runs too, as GitHub documents); `rerequested`, to its App only. A run created complete: `created` sent, `completed` `withheld` (W6).
- `requested_action`: a new event `check_run_action_requested` (repository, run, identifier) by a user with write, on a completed run that has that action. It goes in through the seed and `/_twin/events`, as GitHub has a button and no API. It changes no check state. The run's `actions` are projected for this.
- Automatic subscription for Checks write.

## Out of scope

`workflow_run` and `workflow_job`; reruns of GitHub Actions' own runs (refused today); a stale run (W14).

## Done when

- [ ] A workflow test: a push owes `requested` to each App with write; the App's run goes in progress and completes; a person rerequests the run, then the suite, then presses an action; another App with read sees only what it may.
- [ ] A fork's push gives an empty `pull_requests` and a null `head_branch`.
- [ ] The run and suite equal REST's at that moment, but for the listed fields.
- [ ] The sending test is registered in `cmd/contracts/main.go` (once 183 is in).
- [ ] Their rows in `docs/webhooks.md`; the "webhooks" notes in [domain-checks](../../docs/domain-checks.md) and [checks](../../docs/checks.md) point here, and the new event is in the first's causes.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 183, 184, 185, 188 or 189.
