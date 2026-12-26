# 313: Re-running a workflow run

Depends on: 308

## Goal and scope

The three re-run operations, attempts and their two reads, `filter=all`, rerequests of an Actions suite or job.

What public repositories showed ([A1 and A3](../../docs/public-ci.md#actions)) corrects the design: a re-run keeps its run ID and its check suite, and the jobs that aren't run again are copied into the new attempt with new IDs, keeping their times and runner. The page's limits: 50 re-runs, within 30 days, none while the workflow is disabled. `gh run rerun` works.

## Context

Card 7 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] Re-running the failed jobs of a run queues them and what needs them.
- [x] Required checks wait again and then pass.
- [x] The first attempt still reads as it was.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `re-run-workflow`, `re-run-workflow-failed-jobs`, `re-run-job-for-workflow-run`, `get-workflow-run-attempt` and `list-jobs-for-workflow-run-attempt` in both versions, `filter=all`, and the rerequest of an Actions suite over both APIs. A request is one event, `workflow_run_rerequested` (`failed` or `job`); the new attempt's jobs, copies too (`check_run_created` with `copy_of`), are the twin's own. The rules and how sure each is: [re-running](../../docs/actions.md#re-running). `gh run rerun` works, alone and with `--failed` and `--job`, and `gh run view --attempt`. Contracts: "Retry a run's flaky jobs", "Merge once a re-run passes", and gh's row.

**Compared with the evidence**, field by field (`TestActionsRerunsMatchPublic`): a run in its second attempt, its first asked for as one, the jobs run again, 41 copies, and which fields differ between the attempts and between a copy and its job. Two things nobody had noted:

- **A copy of a job on GitHub's own runners has a null `runner_group_id`**, both of two, where the job has 0. `public-ci.md` had put the two nulls among first attempts.
- **A finished Actions suite says `rerequestable: true` and `runs_rerequestable: false`.** So a person's rerequest of a suite is a re-run of all its jobs, and that of a job's check run is refused by name, not made a re-run as A4 had it: the page lists a 403 and a 422 for it.

**Decisions**

- **A re-run sends no `workflow_run` `requested`**: "The requested activity type does not occur when a workflow is re-run". The brief could be read as wanting it once an attempt; the page wins. `in_progress` and `completed` are sent once an attempt, by who asked for it.
- **A copied job is announced by neither `workflow_job` nor `check_run`**: both are withheld by name (believed, A35, new).
- **"Failed" takes in cancelled and timed-out jobs**: inferred, as a matrix that failed fast could never pass otherwise.
- **`fail-fast` looks at the attempt's own failures**, so a job of a matrix can be run again alone beside one that failed.
- **`enable_debug_logging: true` is refused by name**, false is taken. Only a log would show it.
- **Refusals are 403s**: `gh` prints "cannot be rerun" for one. Their words are believed (A16). A job of an earlier attempt is refused by name.
- **An attempt has its own 35 days** (believed). The 30 days, and the two weeks after which a run can be deleted, count from the first request.
- **A replaced check run is marked (`check_runs.superseded`) as the request is applied**, or as its copy is made. So a check that will run again is missing at once, and one that is copied is never missing between two events.

**Tests of the plan.** `TestRunsBesideAModel` plays 400 random plans with reports, cancels, waits and re-runs beside a second model written from the doc. Five faults put into `actions_plan.go` by hand: it caught three, one was code that did nothing and went, and one only shows between two events, where `TestPlanStatus` now has it. `TestRerunsAgree` plays random runs in the domain, the projection and the webhooks' rules after every event.

**Nothing saved stops loading, and no ID moved**, so `v0.0.9.md` has no new entry.

**Assertions changed**

- `TestActionsRerequest`: an Actions suite's `check_suite_rerequested` is `ErrInvalid`, as it is told as a re-run, where it was `ErrCheckUnmodelled`. A job's is as before.
- `TestPlan`'s player and `TestPlanMatrixCancelledUnexpanded` say that a job stands for its matrix (`SuiteRun.Unexpanded`), which a re-run of one job made impossible to tell from the places alone.
- `publicBodies` gives the attempts asked for as one apart, without rewriting their `jobs_url`; the comparisons of first attempts are as strict as they were.

**For later cards**

- **Logs** (317): `enable_debug_logging` can be taken once a log shows it (`service.rerun`). A log belongs to a check run, so a copy needs its job's: `check_runs.copy_of`. An attempt's `logs_url` is `…/attempts/{n}/logs`.
- **Runs from files**: a re-run uses the first attempt's plan, so nothing is read again. An expression over `github.run_attempt` would need it planned again.
- **Approving a fork's run**: public runs were approved as a second attempt, whose first has no job.
- **Concurrency**: a re-run may have to join its group.
- `WorkflowRunJobs` takes a `JobFilter`, `Job.Attempt` is the job's own, and `Job.Run` is in the latest attempt.
- [What to capture](../backlog/capture-actions.md) has a step on re-runs.

**The agreement suite**: nothing it selects, samples or skips changed. The two reads of an attempt have no GraphQL side and are listed as unmatched with their test; one write test and two bump cases are new. No mutants were run.

**Least sure**: that cancelled jobs count as failed ones; what a required check reads before its job is queued again; that a copied job is announced to nobody.

**After review**

- **An older run's success could merge a pull request** while the newest was run again, as the gate read every suite on a commit. Only the newest run of each workflow counts now, by GitHub's page, in the domain and the projection ([the rule](../../docs/actions.md#re-running), A36, `GateReport.Older`, `TestNewestRunGate`, `TestNewestRunInQueue`, `TestRerunDoesNotMergeOnAnOlderRun`). A `workflow_run_requested` changes the gate by itself, before its jobs come. So `v0.0.9.md` does have an entry: a log whose merge rested on an older run is refused.
- **Two assertions changed with it**: in `TestWorkflowRunStates` a second run of the workflow leaves the merge state `BLOCKED` until its own check passes, and `TestDeletedRunFreesAMerge` has the newest run fail.
- **A re-run of 256 jobs takes as long the 50th time as the first**: two partial indexes, over the check runs no later attempt has replaced.
- The same page says that checks of a run for another event than a push, a pull request's or a deployment's meet no required check: [backlog](../backlog/required-check-events.md).
