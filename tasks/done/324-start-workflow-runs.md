# 324: Runs start from pushes and pull requests

Depends on: 308, 310, 314, 320

## Goal and scope

The follow-up that starts runs for `push`, `pull_request` and `merge_group`, with filters and `[skip ci]`. The harness's switch. `GET /_twin/actions` and the lists' refusal for a run that couldn't be made.

On by default, as on GitHub (the owner's decision): a pushed workflow that nobody reports on stays queued. The harness's switch is for a repository or the whole twin.

## Context

Card 11 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] Pushing a workflow to a pull request's head by git starts its runs with no other help, and card 5's runner finishes them.
- [x] A merge queue lands on a workflow's checks.
- [x] No existing story changes by accident.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** A push, a pull request and a merge group start the runs of the repository's workflow files by themselves, by default: the same `workflow_run_requested`, made by the twin right after the event, whatever that was. The rules, and how sure each is: [what a workflow file starts](../../docs/actions.md#what-a-workflow-file-starts). In code: `actions_starts.go`, `actions_triggers.go`, `actions_context.go` and `actions_triggers_unbuilt.go` in `prdomain`, and `filter.go` in `workflowfile`, which has the filters and the skip texts. Contracts: "Run a workflow that somebody pushes" and "Hear which workflow runs are missing".

**Tests.** The page's two tables of patterns and its examples; each filter, limit and skip form; a pull request step by step; forks; a queue; templates; the switch; every reason a run isn't started. `TestRunnerRunsAPushedWorkflow` is git, webhooks and card 317's runner, from the first push to a landing on the group's check, and its saved log loads to the same bytes. `TestASavedLogLoads`, 40 random steps in ten runs, now pushes to three repositories with workflow files, with auto-merge that deletes heads and two queues.

**Decisions**

- **A run is worked out as the event is applied, and offered as a follow-up** before any other: so its number and ID, which its expressions may read, are known. The deletion of a merged head comes after the runs its merge started, where nothing could come between before. A log saved before has no such runs, so none changes.
- **Whether GitHub starts a run is asked of refs, pull requests and queues before and after**, not of a list of event types, as the webhooks do it.
- **A run the twin can't start is no event and no guess.** It is derived with the rest of the domain, `GET /_twin/actions` shows it, and the lists of runs that would have it are refused by name, from the same place (`prproj.Reader.KnowNotStarted`). An event would have moved IDs, and frozen in saved logs what a later card will be able to start. Telling the run puts it in its place.
- **The commit's checks answer without the run, and say beside it that it is missing** ([after review](#after-review)).
- **A file GitHub refuses** is listed for each push that has it, whatever its `on:` says: GitHub shows something for it, a failed run without a job by what I know of gh, but no page says what (A30), and a run without a job isn't modelled. So a repository with a broken file has its unfiltered list of runs refused from that push on.
- **An event the twin starts nothing for yet** is listed when it happens and a file is for it (`event-unbuilt`). A schedule that comes due isn't seen.
- **A branch deleted starts nothing** (A47), though a sentence of the page can be read otherwise.
- **Concurrency at the top of a file**: the run starts if no other of its group goes on; else it is listed by name, with `cancel-in-progress` too. The group is in the event (`concurrency`), so that the next run finds it.
- **Forks**: off by default, as documented, and turned on by the switch. Into a public repository a first contribution waits for an approval, which is refused by name; into a private one, nothing.
- **The switch** is an event of the harness's, for the twin or a repository, whose own word holds. `no_workflow_runs` at a repository's making says the same without an event of its own, for logs of v0.0.8: it moves no ID, which an event put in would. The release notes have the `jq`, and a test runs it.
- **A told run that the twin has started** is refused, with its ID and the switch: a harness that told all its runs would have each twice.
- `vars`, `run_attempt`, `triggering_actor` and a pull request's `github.sha` aren't known to a file's expressions, and are refused where they decide.

**What moved.** No ID of the base world or of a story, as none commits a workflow file. In a seed that does, each event after the push is later by a run and its first jobs. `docs/releases/v0.0.9.md` has it first.

**Assertions changed**

- `workflow_files_test.go` (REST): its world has the switch off, as a workflow on a branch is now listed once its push has run. The expectations are as they were.
- `actions_test.go` (REST): `release.yml` has a job, as GitHub refuses it without one and the list of runs with it.
- `workflow_file_test.go` (GraphQL): the run it told is the one the commit starts.
- `workflowplan`: a group at the top of a file is planned, where it was refused; `plans.want` has two lines fewer.

**For later cards**

- **Job tokens** (325): agreed. The mark is the actor, `github-actions[bot]` (`causedByAJob`), asked for each trigger, so that a dispatch may pass. `planOf` is where a planned job's permissions go into the request.
- **Dispatches and the other events** (12, 13): a trigger is a `trigger` value: whose files, which commit, filters, title and context. `actions_triggers_unbuilt.go` has those that happen already: give one its commit and context, and take away `unknown`. A schedule belongs in `Wake`.
- **Concurrency** (14): `Plan.Concurrency` and `checkSuite.group` are there; whether to cancel or queue isn't in the event yet. `inGroup` is where it is refused.
- **Approvals**: `needsApproval` says who waits, and why.
- **Environments, called workflows, `max-parallel`, variables**: each makes files startable that are listed today. A saved log then has no such run after its push, and `Load` would put one in: the card has to say so, or the log be repaired as v0.0.8's.
- **The same holds for any correction of a rule here**: a log saved before it is refused, or gains a run.

**The agreement suite**: nothing it selects, samples or skips changed; one bump case is new. No mutants were run.

**Least sure**: a deleted branch (A47); what GitHub shows of a file it refuses, which now matters (A30); who triggers a merge group's run (A48); that a member needs no approval (A52).

**Network.** 15 ordinary pages of `docs.github.com`. No API, account or token.

`mise run verify` exit 0, `mise run contracts` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed.

### After review

- **A commit whose run couldn't be started read green.** Its checks are still answered as without the run, as refusing them for one labeler would make a pull request unreadable, but REST has `X-Twin-Missing-Runs` and GraphQL `extensions.twin` beside them ([a check that is missing](../../docs/checks.md#a-check-that-is-missing)). `prproj`'s readers of checks note it (`NoteMissing`), so that a new operation that goes through them says it too.
- **Nothing merges past it**: `prdomain.WithMissing` adds the checks the run would have by name to a commit's reports as expected, and has older runs of the workflow count no more. The names are `workflowplan.Names`', which plans as far as a name goes. The projection asks at the read, as its tick comes before the domain knows; so a webhook's payload of that very event doesn't have it.
- **Runs can be dismissed**, `workflow_runs_dismissed` by `POST /_twin/actions/dismiss`, and turning the switch off dismisses.
- `create` and `delete` keep to the limits of refs pushed at once, as `push` does.
- **A workflow file is read once**, by its text, and a commit's are remembered. A push of 150 files that all start took 0.6 s here for 3, and of 1,000, of which 500 start, 2.8 s for 26: what is left is the projection's ticks.
- **What isn't seen** has two more: a pull request merged by a push, and one whose head branch is deleted.
- **With card 325 merged**: a file's `permissions` go into the plan (`planOf`), reach the job's token, and what that pushes starts nothing (`TestPushedPermissionsReachTheToken`).
- **For the concurrency card**: `startFile` asks `inGroup` after planning; `Plan.Concurrency` has the group's name alone, so `cancel-in-progress` and `queue` are to be worked out there and put in the request beside it. A run that would be `pending` or cancel another is `unplanned-concurrency` until then.
- **Assertions changed**: none. `TestJobTokenMergesAndCancels` has the switch off, as it tells its own run and pushes a workflow file that says nothing.
