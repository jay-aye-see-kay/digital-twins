# 300: A run, a job and a workflow over REST

Depends on: 296

## Goal and scope

`get-workflow-run`, `get-job-for-workflow-run` and `get-workflow`, by ID and by file name, in both versions, for each kind of viewer. Their bodies are what card 3 sends.

## Context

Card 2 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] Each validates against both descriptions.
- [x] A job's ID is its check run's.
- [x] A private repository's are a 404 to who can't see it and need `actions:read` of an App.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `actions/get-workflow-run`, `actions/get-job-for-workflow-run` and `actions/get-workflow` in both versions, the last by ID or file name. The bodies are `workflowRunObj`, `workflowJobObj` and `workflowObj` in [`rep_actions.go`](../../internal/github/rest/rep_actions.go), one function each, for the webhooks and the lists to call too. The rules and how sure each is: [a run, a job and a workflow](../../docs/actions.md#a-run-a-job-and-a-workflow). Agreement has three entities (`workflow run`, `workflow job`, `workflow`), and there is one contract, "Measure a workflow run and its jobs".

**Compared with the public evidence**, 721 runs and 397 jobs, state by state (`TestActionsBodiesMatchPublic`, `TestActionsIDsMatchPublic`). It found three things the design or the twin had wrong:

- **A run's node ID** is `WFR_` and [2, repository, ID], not [0, …], in all 721. `ids.NodeInRepo` now makes that, so GraphQL's `WorkflowRun.id` changed ([release notes](../../docs/releases/v0.0.9.md#a-workflow-runs-node-id-has-another-form)).
- **A run's `pull_requests`** are those that come from its repository, into any repository, by branch or commit. A run of `dev` lists 44 pull requests that take `dev` into forks. A check run's and a suite's rule (its own repository, by commit) is unchanged.
- **No run has `head_repository_id`**, which the description lists as optional. It isn't served.

The rest agreed. [What still differs, and why](../../docs/public-ci.md#beside-the-twins-bodies), is in `public-ci.md`, and the two differences the test meets are in its `publicDiffers`. No workflow is in the evidence, so its body is believed.

**Decisions**

- `head_repository` is worked out as the run is requested, from its branch, commit and event, and kept in `workflow_runs.head_repo_id`. Where pull requests of two repositories fit equally, or the fork is deleted or unseen, the run is a 501 by name.
- 501 by name too: a skipped matrix whose jobs have different labels (A21), a job gone stale (A14), a workflow asked for by its path, and a workflow file on the default branch that no run has named.
- A workflow's times are in the description's form (milliseconds, the reader's time zone), a run's and a job's in the observed one.
- An App needs `actions:read` on a public repository too, as every operation here asks its permission. GitHub's pages say otherwise ([backlog](../backlog/apps-public-reads.md)).
- `flag` reads a query parameter that is true or false; `repos/list-branches` uses it with the same answers.

**Assertions changed.** None of an answer. `coverage_check_test.go`: `CheckRun.steps` is compared now, so its line went, and 14 others say what compares them. `check_actions_selection_test.go` has three more rows.

**For later cards**

- **Webhooks**: call the three functions with `x.viewer`, with `withPulls` true. Each can refuse by name (above), which has to withhold a delivery and not fail the tick: a matrix over `runs-on` that is skipped is the likely one. The webhook schemas require `steps`, `run_attempt` and `head_repository`, and all are always there. A payload has GitHub's `workflow` beside the run: `workflowObj`, whose times are in the zone of `x.viewer`.
- **Lists**: `prproj.Reader.WorkflowJob` and `WorkflowRunPulls` make several queries each; a list of many jobs wants them batched. A filter by `head_sha` or `branch` has the suite's columns.
- **Re-runs**: `run_started_at`, `triggering_actor` and `previous_attempt_url` are written for the first attempt in `workflowRunObj`. A job's attempt is its run's, in `Job.Run`; a column on the check run replaces it there. Attempt 1 read as one has `jobs_url` ending `/attempts/1/jobs` (observed). The comparison skips attempts after the first.
- **Cancelling**: a job stopped before it had a runner is made then, and ends that second (observed).
- **Logs, artifacts, `cancel_url`, `rerun_url`**: the addresses are in a run's body and answer 501.
- The real body of the built-in App is in the evidence too ([backlog](../backlog/actions-app-body.md)).

**The agreement suite**: its selection grew by the three entities, over every run, job and workflow of the base world, a missing one and one in a missing repository, in the `checks` shard. It samples and skips by the same rules. No mutants were run.
