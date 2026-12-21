# 141: Check suites over REST, rerequests and preferences

Depends on: 140

## Goal

Check suites are entities of their own: read for a ref or by ID, created explicitly, rerequested, and made on a push for each App whose preference asks for them; a suite's status and conclusion are derived from its runs. The `checks/suites` operations and `checks/rerequest-run`, reads and writes together.

## Context

[Checks domain: derived state](../../docs/domain-checks.md#derived-state) and its causes table. A push making a queued suite per App with `checks:write` is a system in the push's tick (from `commits_pushed`, merges and contents writes), never a stored effect. Card 140 made suites implicitly.

## In scope

- Events `check_suite_created`, `check_suite_rerequested`, `check_run_rerequested`, `check_suite_preferences_set` (admin); the push system; a suite's status and conclusion by the documented precedence (believed, open question C1), and a rerequest's reset to `queued`.
- REST `checks/get-suite`, `checks/list-suites-for-ref` (`app_id`, `check_name`), `checks/create-suite`, `checks/rerequest-suite`, `checks/rerequest-run`, `checks/set-suites-preferences`, both versions; a suite's `head_branch`, `before`, `after`, `head_commit`, `latest_check_runs_count`, `pull_requests`, `rerequestable`, `runs_rerequestable` (constants only where a documented constant is true for every suite the model can make; otherwise left out, [REST organisation](../../docs/rest-organisation.md#how-a-body-is-made)).
- Who may rerequest (the App, a user with write: believed, C4 for what a second suite does).

## Out of scope

GraphQL (142, 143); Actions suites (146).

## Done when

- [x] Workflow test `TestConsumerSeesSuiteOnPush` (a push to a pull request's head makes a queued suite for `acme-ci`; its runs complete it with the most severe conclusion; a rerequest resets it; preferences off makes none on the next push), registered in `cmd/contracts`.
- [x] Docs updated (`docs/checks.md`, domain-checks.md, pull-request-events.md if the push system lives in `prdomain`); milestones row 5.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained.

## Outcome

Both REST versions serve suite detail, listing, creation, suite and run rerequests and auto-trigger preferences. Pushes, merges and Contents writes queue eligible Apps' suites in the same tick, without recording effects. Direct Git Data ref moves and reverts are not push triggers in this model. The latest attempt per name contributes to the suite's conclusion; rerequesting queues the suite without rewriting the runs. The trigger set, precedence and rerequest rules remain believed. The two rerequestability flags are omitted, not inferred.

`TestConsumerSeesSuiteOnPush` exercises a Contents push through disabling automatic suites. Agreement adds suite reads and write/read-back cases in both versions and checks that the four events don't bump the PR. No change to sampling or skip rules.

`mise run verify` passed. Offline `mise run fidelity` reported zero unexplained differences. Milestone 5 has 15 of 15 REST operations, 16 of 177 GraphQL fields and 0 of 5 mutations implemented; no milestone scenarios or recordings yet.
