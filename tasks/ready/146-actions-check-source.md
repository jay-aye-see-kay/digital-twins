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

- [ ] Workflow test `TestConsumerSeesActionsChecks` (gh `pr checks` shows the workflow's name and event for each job; REST lists the Actions suite with `app.slug` `github-actions`), registered in `cmd/contracts`.
- [ ] Docs: domain-checks.md, `docs/checks.md`, base-world.md; milestones row 5.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained.
