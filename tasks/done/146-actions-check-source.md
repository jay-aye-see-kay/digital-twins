# 146: GitHub Actions as a check source

Depends on: 142

## Goal

A story or a harness can say what GitHub Actions did on a commit, and the twin shows it as GitHub does: a check suite by the built-in `github-actions` App with a `WorkflowRun` and `Workflow`, its jobs as check runs with steps, so gh's `pr checks` shows workflow names and events, and the test org's Actions runs (card 147) can be replayed.

## Context

The writer App can't be installed in the test org, so Actions is the only way to record real check runs ([checks domain](../../docs/domain-checks.md#causes), [test org](../../docs/test-org.md)). The twin doesn't run workflows; Actions' API (`actions/*`) is a later milestone. This card makes `CheckSuite.workflowRun` non-null where it should be.

## In scope

- The built-in `github-actions` App (ID 15368, believed), present in every world; `check_suite_created` with a workflow (path, name), event and run number and attempt, accepted from the seed and `/_twin/events` only; check run steps.
- GraphQL `WorkflowRun`'s and `Workflow`'s milestone 5 fields (`runNumber`, `runAttempt`, `event`, `displayTitle`, `checkSuite`, `workflow`, `name`, `state`, URLs); the rest of both types stays not implemented. REST check runs and suites show the App and the run's `details_url` and `html_url` shapes.
- Story builder: `w.Repo("acme/api").Workflow(".github/workflows/ci.yml", "CI").Run(sha, "pull_request").Job("build").Succeeds()`; a CI workflow in the base world, and the lab world's chapter for card 147's runs.

## Done when

- [x] Workflow test `TestConsumerSeesActionsChecks` (gh `pr checks` shows the workflow's name and event for each job; REST lists the Actions suite with `app.slug` `github-actions`), registered in `cmd/contracts`.
- [x] Docs: domain-checks.md, `docs/checks.md`, base-world.md; milestones row 5.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained.

## Outcome

GitHub Actions is a check source. The built-in `github-actions` App (ID 15368, owner `github`) is in every world without a registration event; no token can be issued for it and it can't be installed, so its events come from the seed and `/_twin/events` only. An Actions `check_suite_created` carries a `workflow_run` (path, name, event, run number, attempt, display title), and a job is a `check_run_created` naming its run's suite, with steps. GraphQL serves `CheckSuite.workflowRun`, `WorkflowRun` and `Workflow` (their milestone 5 fields, `node(id:)` for `WFR_` and `W_`), and `CheckRun.steps`; a job's URLs and REST `html_url` and `details_url` are its page under its run. The story builder is `w.Repo(..).Workflow(path, name).Run(sha, event).Job(name).Steps(..).Succeeds()`; the base world's CI workflow ran on `acme/api#11`'s head for push and pull_request (#3 and `main` are untouched). All of it is believed ([checks](../../docs/checks.md#github-actions-card-146)).

Refused by name rather than guessed: re-runs (attempt above 1) and rerequesting an Actions suite or job (C12), a workflow rename, Actions' `waiting`, `requested` and `pending` statuses and `startup_failure`. The App's client ID and logo colour aren't known: REST leaves `client_id` out, GraphQL refuses `App.clientId` and `logoBackgroundColor` for it alone (two App resolvers, so gqlgen regenerated). The lab world's Actions chapter is left to card 147's recordings: no lab run has been observed.

The App's many permissions exposed a determinism bug: ogen encodes `additionalProperties` maps in random order. `gen/sortmaps` now runs after ogen and sorts them (`docs/rest-codegen.md`); the ogen output was regenerated offline and matches.

**Integration with card 144.** `TestConsumerSeesActionsChecks/gh-pr-checks` requires gh's whole query to succeed, including `isRequired(pullRequestId:)`, and checks the workflow and event per job. `TestGhCLI` runs the pinned `gh pr checks 11` and checks both `push` and `pull_request` jobs' metadata. The base world's #11 has Actions jobs but no statuses or required rule; `TestConsumerRunsGhPrChecks` adds an App-bound rule and checks that `--required` selects only the build jobs.

**Agreement.** The checks shard now selects `acme/api@rework-routes` and `acme/api#11` in addition to its existing subjects. It compares both Actions suites by ref and by ID, the four jobs by suite and by ID, and the head's rollup via both the commit and the PR. Suite IDs come from the Actions creation events, keyed to the triggering commit so suite reads do not depend on the branch staying put. `TestActionsCheckSelection` guards those selections and checks that the REST inputs are populated. This changes which subjects the suite selects; sampling and trace-skip rules are unchanged. Steps and `CheckSuite.workflowRun` remain GraphQL-only in `gqlUnmatched` (REST's Actions API is a later milestone).

Full verification and fidelity replay passed. The lab Actions chapter awaits the live observations in card 147.
