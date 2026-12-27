# 338: Dispatching a workflow

Depends on: 324, 325

## Goal and scope

`create-workflow-dispatch` in both versions, inputs with their types and defaults, the `workflow_dispatch` webhook. `repository_dispatch` with its operation and webhook.

A job's token may start runs by these two events, where nothing else it does can (card [325](../done/325-actions-job-tokens.md) left room). Checks of a run dispatched by hand don't satisfy a ruleset's required check: see [required check events](../backlog/required-check-events.md), which goes with this card if it is settled here.

## Context

Card 12 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

Written from the brief before the work began.

- [x] `create-workflow-dispatch` in both versions: 204, or 200 with the run where `return_run_details` or the version says, and the run it names is there to read. By ID and by file name, on a branch and a tag, by their short and full names.
- [x] The run is of the file at the ref asked, which has to have the trigger; the workflow has to be known (its file on the default branch, or a run it had, as the page says). Its actor, title, head commit and branch are right over both APIs.
- [x] Inputs of each type, with defaults, required ones, an unknown one, a bad value and both limits: each accepted or refused in words whose label is said. `inputs` and `github.event.inputs` reach the planner, booleans as booleans in the first and all as texts in the second.
- [x] A workflow that is turned off, one whose file is gone, a file that GitHub refuses and one that only the twin can't start are refused, each in its own way, before anything is recorded.
- [x] Who may: a reader, a writer, a token without the scope, an App with and without the permission, and a job's own token, whose dispatches start runs where its pushes don't.
- [x] `repository_dispatch`: `types`, `client_payload` in the planner, its limits, the default branch's files, and a file the twin can't start listed as missing. Nobody listening is a 204 too.
- [x] The webhooks `workflow_dispatch` and `repository_dispatch`, to Apps alone, by GitHub's schemas, before the run's own.
- [x] A dispatched run meets no required check, as the page on them says, and doesn't hide the run that does; the backlog note says what is left.
- [x] `gh workflow run` works: by name and file, with `-f`, `--json` and `--ref`, and prints why it is refused.
- [x] A saved log loads to the same bytes, and a dispatch in a seed starts the same run.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built.** `create-workflow-dispatch` and `create-dispatch-event` in both versions, by a person, an App or a job's token, each one event (`workflow_dispatched`, `repository_dispatched`) that the run follows. Inputs in both contexts, `client_payload`, the two webhooks to Apps, and which events' runs meet a required check. The rules and how sure each is: [dispatches](../../docs/actions.md#dispatches). In code: `events_actions_dispatch.go` in `prdomain`, `inputs.go` in `workflowplan`, `service_dispatch.go` in `rest`. Contracts: "Start CI from a bot" and "Run a workflow with gh".

**Decisions**

- **A dispatch is refused before it is recorded if the twin can't make its run**, unlike a push, since its caller asked for that run and its answer may name it. The check starts the run on trial by the same function that starts it (`trial`), so the two can't differ. An event of somebody's own refuses nothing, and lists what is missing.
- **The event has what was sent**, each input as a text, and no default: the file says those.
- **`return_run_details` is in the event**, as with the harness's switch off nobody can say which run it is.
- **A workflow that only another branch has can be dispatched once it has run**: two sentences of the page disagree, and the one about the API is followed (A73).
- **A dispatched run meets no required check**, by GitHub's page, under a ruleset and, believed, under protection. This settles what could be of [required check events](../backlog/required-check-events.md), whose note has the rest. It matters to a bot that starts CI: the pull request still waits.
- **The refusals' words** are remembered from GitHub's answers, and none is captured (A70).

**Tests.** Each refusal at its limit, over the domain and over REST; the bot's whole story with a runner of its own, webhooks and a replay; `gh workflow run` by name, file and ID, with `-f`, `-F`, `--json` and `--ref`; dispatches among the random steps of `TestASavedLogLoads`; and in the projection's story, whose oracle compares the gate of both after each event.

**Assertions changed.** `TestMissingInTheGate` told its newer run as a `workflow_dispatch`, which now meets no required check: it is a `pull_request_review`. The counts of `docs/milestones-scope.md`: `create-dispatch-event` went from milestone 1's later to milestone 9. The `reviewer` App of the story `app-reviewer` is subscribed to the two new events, as to all it can be.

**What no longer loads**: a log or a seed with a merge that only a run for such an event allowed ([v0.0.9](../../docs/releases/v0.0.9.md)).

**For later cards**

- **Concurrency (332)**: nothing here looks at groups, so a dispatched run joins its group as any other. Both cards edit `TestMissingInTheGate`: keep 332's file and this one's event.
- **The other triggers (13)**: `trigger.path` is for one file alone, `trigger.dispatch` its inputs. `knownOf` has the `github` members of a ref.
- **Called workflows**: `workflowplan.Dispatch` is a dispatch's; a called one's `number` is a number.
- **Environments**: an input of that type is any text until there are some.
- A70 to A75 are new, with a step in [the capture](../backlog/capture-actions.md).

**Least sure of**: the words and the order of the refusals (A70); what an input that was left out is (A71); whether a dispatched run's checks are in the rollup (A74).

**The agreement suite**: nothing it selects, samples or skips changed; one write test and three bump cases are new. No mutants were run.

**Network.** 11 ordinary pages of `docs.github.com`, and gh's public source. No API, account or token.

`mise run verify` exit 0, `mise run contracts` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed.

**With main merged in, 331, 332, 333 and 335 among it**

- **A dispatched run joins its group as any other**, and nothing had to change for it. A group named by `github.head_ref || github.ref_name` with `cancel-in-progress` has a dispatch end the pull request's own run, whose check is the required one: such a pull request is blocked until something runs for it again.
- **What a group can't be told** (`vars` in its name, `queue: max` beside a `cancel-in-progress` that comes to true) refuses the dispatch by name, as an environment does.
- **`isRequired` agrees with the merge gate**: a dispatched run's job isn't required (`prproj.Reader.MeetsRequired`). An older run's still is, by its name, as `gh pr checks` lists it (its contract holds that): the gate reads the newest alone.
- Milestone 9 has 36 operations. The step of the capture is 16.
- The two events have no system run after them (`no gate`, `no size`, `no rules`): the run that follows is what changes something.
- After it `mise run verify`, `mise run gen:check` and `mise run contracts` exit 0, and the fidelity total is as above.
