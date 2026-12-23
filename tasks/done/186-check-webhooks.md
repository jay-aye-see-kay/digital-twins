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

- [x] A workflow test: a push owes `requested` to each App with write; the App's run goes in progress and completes; a person rerequests the run, then the suite, then presses an action; another App with read sees only what it may.
- [x] A fork's push gives an empty `pull_requests` and a null `head_branch`.
- [x] The run and suite equal REST's at that moment, but for the listed fields.
- [x] The sending test is registered in `cmd/contracts/main.go` (once 183 is in).
- [x] Their rows in `docs/webhooks.md`; the "webhooks" notes in [domain-checks](../../docs/domain-checks.md) and [checks](../../docs/checks.md) point here, and the new event is in the first's causes.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 183, 184, 185, 188 or 189.

## Outcome

An App is told of check runs (`created`, `completed`, `rerequested`, `requested_action`) and check suites (`requested`, `completed`, `rerequested`). Everything is believed: no delivery is recorded. How it works is in [webhooks](../../docs/webhooks.md#events).

**Built**

- `internal/webhook/family_check_run.go` and `family_check_suite.go`, on `prproj/read_check_state.go`: a run's and a suite's status for no viewer, the suites an event made, and the Apps a push would have made one for.
- `internal/github/rest/payload_check.go`, from the functions that build REST's run and suite.
- `check_run_action_requested` in `prdomain`, `Offers` and `RequestAction` in the story builder.
- The validator: a line of `omitted.txt` can name every member of one object (`app.permissions.*`).
- Tests: a head's checks step by step, as three Apps are told of them, each object compared with the installation's `GET` (a contract); GitHub's CI tutorial driven by the webhook alone (a contract); a fork's head; what is withheld; who may press a button, and which.

**Withheld, by name**: `completed` of a run created complete (W6); `requested` of a suite its App made itself (W13); `completed` again, of a run or suite that was so already (W35); `requested` for a branch made or moved by the refs API, or by a revert, for which the twin makes no suite (W36).

**New open questions**, all in the [capture idea](../backlog/capture-app-webhooks.md): W34 (which moment a `rerequested` is of), W35, W36, W37 (an absent `external_id`).

**Decisions**

- **Against this card's wording, a run's `actions` are not projected.** The domain keeps them in its own index, where the new event is checked against them. No API or payload reads them back, so a column would have no reader.
- **`rerequested` is of the moment before the reset**: all four published samples have the suite `completed`, with its conclusion. So it equals the `GET` just before, not just after (W34).
- **A run and suite are REST's but for**: the run's `check_suite`, whole where REST has its ID; an absent `external_id`, an empty string where REST has null (W37); the suite's `repository`, left out. Added: nothing else. The schemas' fields left out, each with its reason in `omitted.txt`: `enterprise`; the run's `deployment`; the `repository` in a run's suite; the suite's `rerequestable` and `runs_rerequestable`; its head commit's authors' `date` and `username`; its App's owner's `name`, `email` and `deleted`; the permissions its App doesn't ask for.
- An App can't press a button, nor can anyone on a run its App hasn't completed.

**A fork's head**: the push itself asks the base repository's Apps for no suite, as the checks API doesn't see it. The empty `pull_requests` and null `head_branch` are tested on a run an App makes there.

**Tests changed**: the validator's test data has an object whose members are all optional. `hookPayload`, a test helper, reads more members. The `updatedAt` rules' cases and the projection tests' story have the new event, as each must have every type. No existing expectation changed.

**Agreement suite**: nothing it selects, samples or skips changed, but for the new event's case in its bump rules.

**For card 187**

- An event's `check_run` and `check_suite` deliveries come after `push` and `pull_request` in the fixed order.
- `prdomain.PushOf` says which events are pushes to the checks API. It leaves out the refs API and reverts, which move branches too and owe a `push`.

**For card 192**

- Create the run in progress, then complete it: one created complete leaves a `completed` withheld, and so does a second conclusion.
- The App hears of its own runs, and of every other App's: compare `check_run.app.id`.
- `check_suite` `requested` comes at a push, maybe before there is a pull request (`pull_requests` is empty), and never for a fork's head. `pull_request` `opened` and `synchronize` cover both.
- A button is pressed with `check_run_action_requested`, by a user with write, through `/_twin/events`. The App can't push a fix over the contents API: that is a 501.
