# 310: Reading workflow files

Depends on: 305

## Goal and scope

A strict reader of `name`, `run-name`, `on` and `jobs`, pure, with a reason for whatever it can't take. The list of workflows from the default branch, `deleted`, a new name, `WorkflowRun.file`. Starts nothing.

## Context

Card 9 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A corpus of real workflows, written for the test after public examples, reads or gives a reason.
- [x] Nothing in a file is ignored without being on the list of what only a runner reads.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built**

- `workflowfile.Read` in `internal/github/workflowfile`: a file's text to its triggers, permissions, concurrency and jobs, or every reason it can't be read, each by name, with its place, its line and whose it is. [Reading a workflow file](../../docs/actions.md#reading-a-workflow-file) has what becomes of each attribute, the reasons and YAML.
- [Which workflows there are](../../docs/actions.md#which-workflows-there-are): the list has the files of the default branch that never ran, `deleted` ones, and each one's name from its file. A run may be told with another name than the last. `WorkflowRun.file` over GraphQL, but for its `id` (A17).
- Nothing starts a run.

**Tests**

- A corpus of 12 workflows after the starter workflows and the pages' examples, with what each reads as, and the same with its aliases written out. A key nobody knows, put in every map of the corpus in turn, is refused where it stands or shows. Every attribute of the list shows or is named as kept; both of the doc's tables are held against the code; a refusal for every reason; aliases that explode; a fuzz test, run once for 90 s with nothing found.
- **Once, by hand**: the 108 whole workflows on the 45 pages that were read. 102 are read. The other six are fragments: a step of comments alone, a job without steps, `jobs: ...`. They aren't copied here.
- Files that come, change, are renamed, go and come back, a new default branch, a fork, and 2,501 files in one push. The contract is `TestConsumerKeepsWorkflows`.

**The brief had one thing wrong.** That a refused file makes a run named by the file's path was to be in the public evidence, and isn't: none of its 721 runs is named by its path. The run of `astral-sh/ruff` that failed without a job is called `Release`, lasted three hours and names 19 workflows it calls, so its file was read. The path as the name of a refused file's workflow is therefore believed (A30). The same evidence shows something nobody had noted: two runs of one workflow have a `name` each, probably their `run-name` (A32).

**Decisions**, in the design doc

- **A refusal is GitHub's only where a page says that it refuses the thing, or that it can't be**, as 303 had it. So an unknown key, a key twice and a need of no job are the twin's, though GitHub surely refuses them.
- **YAML is read by 1.2's core schema, and not refused where 1.1 differs**, unlike Buildkite's reader. The pages link to 1.2, and workflows are full of `on`, `3.9` and dates. `3.10` in a matrix is 3.1. Only a text that such a number would change is refused (`name: 1.10`).
- **A tick notes blobs and reads none.** The name is read when asked for, a function of the path and the blob, about 0.1 ms, once a request. So no file can break an event.
- **A name that can't be told is refused**, and with it the workflow and any page of the list that has it. That happens only for a file with a `name:` that the twin alone refuses.
- **Nothing is shared with Buildkite's reader.** What is the same is the walk over the library's nodes, some 60 lines; what a plain value is, merges, keys and the reasons differ.
- **A run keeps the name it was told**, and a job's `workflow_name` with it.

**Assertions changed**

- `prdomain/actions_test.go`: a run with a new name for its workflow is taken, where it was refused.
- `rest/actions_test.go`: a file that never ran is a 200, where it was a 501, and `deleted_at` is left out for another reason.
- `rest/actions_lists_test.go`: `TestActionsWorkflows` expects the list where it expected its refusal, in the order of IDs: `release.yml` was there before CI ran.

**For later cards**

- **Expressions (card 10)**: nothing looks inside `${{ }}` yet, an unclosed one or a context that isn't allowed there included. `RunsOn.Labels`, a matrix's `Expr`, `IncludeExpr`, `ExcludeExpr` and a variable's `Expr` may each stand for several. A number's `Text` is already as GitHub writes it. `Job.MatrixName` is for `PlannedJob.MatrixName`; without a `name:` it is the job's ID. The 256 jobs of a matrix are yours to count, and two jobs of one name are still refused by a plan (A10).
- **Starting runs (card 11)**: a plan has to answer for every field of `Job` and `Trigger`, or refuse it: the reader takes `environment`, `concurrency`, `max-parallel` and called workflows without a word. `Types` is nil for an event's defaults. A file over 500 KB starts nothing. What GitHub shows for a file it refuses is A30. A `run-name` probably goes into a run's `name` over REST as well as its title (A32). The event's `name` is the workflow's, which a job's `workflow_name` needs, so it would have to say that the title is a `run-name`. A pull request that a job's token opens does start runs, which wait for approval (documented). `workflow_tips` is not for it: it is only what the projection saw last.
- **Schedules (card 13)**: `Cron` is checked for five fields of what the page allows, names of months and days in any case; the zone isn't checked.
- **Disabling workflows (309)**: `workflowObj`, `workflowModel` and `prproj.Workflow.DeletedAt` decide the state: say there which wins. A workflow now has a row without a run, so one can be disabled before it ever ran, and `Idle` (a fork's) is where `disabled_fork` would go.
- **A push of workflow files changes no event and no other ID.** A workflow's own ID comes from the push that brought its file, so it is lower than its first run's.

**Least sure of**: whether a deleted workflow is still listed (A31), and what GitHub shows of a file it refuses (A30). [The capture](../backlog/capture-actions.md) has a step for both, and for A17 and A32 to A34.

`docs/releases/v0.0.9.md` is unchanged: every log and seed that loaded still loads. **The agreement suite** selects, samples and skips as before; one REST-only column was added for `deleted_at`, and workflows and runs are read by other statements, so the traces differ. No mutants were run.

**Network.** 45 ordinary pages of `docs.github.com`, one of them of the REST API. No API, account or token.

`mise run verify` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed.
