# 305: Lists of runs, jobs and workflows, and GraphQL

Depends on: 300

## Goal and scope

The four lists: runs of a repository and of a workflow with their filters, jobs of a run, workflows (an attempt's jobs are card 7's). `Workflow.runs`. The list of workflows is refused where a file that hasn't run would be missing from it.

## Context

Card 4 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] Every filter has a test.
- [x] `gh run list` and `gh run view` work against the base world. The agreement suite's selection changes: say so in the Outcome.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `actions/list-workflow-runs-for-repo`, `list-workflow-runs`, `list-jobs-for-workflow-run` and `list-repo-workflows` in both versions, and `Workflow.runs` over GraphQL. The rules and how sure each is: [the lists](../../docs/actions.md#the-lists). Each filter is in `TestActionsRunFilters`; `gh run list`, `gh run view` and `gh workflow list` run as every base-world viewer in `TestGhCLI`; the contract is `TestConsumerCollectsRuns`. Nothing a saved log or a seed of v0.0.8 has changes, so `v0.0.9.md` has no new entry.

**One operation more than the card's**: `actions/list-workflow-run-artifacts`, always empty for a run there is. gh 2.106's `gh run view <id>` asks it of every run and exits 1 on a 501, so the card's own condition can't be met without it. No event can say a run left an artifact, so none has one, and a run with none is ordinary on GitHub; logs, which every run has, stay a 501. It bends "never an empty list", so it is the main session's to overrule. The artifacts card has to replace it. The scope's rules have it in milestone 9.

**Compared with the public evidence** (23 lists of runs and jobs, `TestActionsListsMatchPublic`, `TestActionsPublicOrder`):

- The twin's own function makes each of the 12 `Link` headers to the letter.
- Runs are by `created_at`, newest first, and those of one second in no order of their IDs, which nobody had noted. The twin's tie, newest first, is its own.
- `total_count` stops at 2,500 in six filtered lists, and the last page's link with it. Two that count 1,486 and 1,163 link every page.
- Jobs are oldest first, by ID.
- One page of `status=queued` was two short, though more followed. The twin's pages are full.

**Decisions**

- **A filtered list has 1,000 runs** (the documentation), counts up to 2,500 (observed), and has empty pages between, where the links still lead (believed, A26: one request settles it).
- **A page with a run or job that can't be represented is refused**, with the cause and the ID. Leaving it out would be a gap nobody sees, and a null `head_repository` isn't in the description or in any of the 718 public runs. Only the page that has it is refused, and a filter or another page goes round it.
- `status` takes each of the description's 14 values. The five no run of the twin's can have give an empty list, which is true. A value the description lacks, an empty filter and a short SHA are refused by name.
- The runs of a workflow file that never ran are refused, as the workflow is.
- `created` is read by search's own parser, now `search.Dates` too.

**Cost.** Everything a page's runs, suites, jobs and steps need is read once for the page (`suitesOf`, `workflowRuns`, `WorkflowRunsPulls`, `PreloadCommits`), and the reads of one use the same functions. In `TestActionsRunsCounted` a page of 2 and one of 100 take the same number of distinct statements. Measured on this machine, over 1,000 runs of 5 jobs, a page of 100 (1 MB):

|                                                                   | Time  | Distinct statements |
| ----------------------------------------------------------------- | ----- | ------------------- |
| Commits and pull requests asked for run by run, 100 pull requests | 66 ms | 615                 |
| As built, 100 pull requests                                       | 41 ms | 217                 |
| As built, `exclude_pull_requests`                                 | 37 ms | 12                  |
| As built, `status=queued`, which works out all 1,000 states       | 54 ms | 220                 |

What is left is mostly writing the JSON. The suites and plans were batched in both rows.

**From card 304**: `rep_actions.go` and `service_actions.go` are its files byte for byte (`workflowRunObj` takes the pull requests), so the two merge.

**Assertions changed.** None of an answer. `TestActionsViewers` and `TestActionsCheckSelection` have more rows, and `docs/milestones-scope.md`'s counts moved by the one operation.

**For later cards**

- **Webhooks** (304): its `docs/actions.md` conflicts with this one in "What is built", and `suiteStates` still reads suite by suite.
- **Re-runs**: the lists sort by `created_at`, which a re-run doesn't move (observed). `WorkflowRunJobs` lists every job of the suite, so `filter=latest` needs the attempt; `suiteRuns` takes the latest job of each place. `actor` is who triggered the first attempt.
- **Reading files**: `workflowFiles` has the default branch's files. A workflow whose file is gone reads `active` and should be `deleted`.
- **Cancelling, approvals and `startup_failure`** bring states that `runState` must then let through or already does.

**The agreement suite**: its selection grew by two entities, `workflow's runs` and `workflow run's jobs`, over every workflow and run of the base world, a missing one and one in a missing repository, in the `checks` shard. The repository's runs, its workflows and a run's artifacts have no GraphQL side and are listed as unmatched with their tests. It samples and skips by the same rules. Every check suite is now read by other statements, so the traces differ. No mutants were run.
