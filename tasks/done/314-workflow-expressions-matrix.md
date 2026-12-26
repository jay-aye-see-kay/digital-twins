# 314: Expressions and a fixed matrix

Depends on: 310

## Goal and scope

GitHub's expression language over `github`, `inputs`, `matrix` and `needs`, for `if`, `name`, `run-name`, `runs-on` and a matrix with `include` and `exclude`.

## Context

Card 10 of [Actions cards](../backlog/actions-cards.md); the design is [GitHub Actions](../../docs/actions.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**Built**

- `workflowplan.Of` in `internal/github/workflowplan`: a file that was read, and what is known of the run, to its title and jobs as a run's request has them, or every reason it can't be planned, by name and place. [Planning a run from a file](../../docs/actions.md#planning-a-run-from-a-file) has the rules, how sure each is, and the reasons. It is pure and nothing calls it yet: no run starts.
- GitHub's expression language, all of the page, with `case`, which is newer than most people know. What each context may be used in is checked against the page's table wherever the reader reads an expression.
- A matrix by the page's algorithm, its names, and the 256 limit.
- A job's `if`, worked out as far as it can be when the run is requested: to a word of `when`, or to an expression of what is left. `Condition.Holds` asks either once the needs are over.

**Tests**

- The pages' examples: the literals, each function, both object filters, all the matrices, the table of where a context may be used. Some 80 forms of `if`, each for a push and for a pull request. 600 generated ones, whose reduction gives the same as the whole expression for every way that the needs can end. A plan of the reader's corpus, and that the domain takes such a plan and agrees on each word of `when` (`prdomain/actions_file_test.go`).
- Two fuzz tests, run for 90 s each and, after the last change to the code, for 45 s, with nothing found. A file that would take long is refused; the slowest of ten made to be slow took 0.7 s.
- **Once, by hand**: the 39 whole workflows on the pages that were read, for a push. 32 are planned. The seven others have a variable nobody told, a matrix from an output, two calls, two groups of runners and an environment.

**Decisions**, in the design doc

- **A value the twin doesn't know isn't null.** The zero `Value` is unknown, so a caller that forgets one gets a refusal, not an empty text. It is refused only where the outcome depends on it.
- **The event isn't changed.** `when` can't say `!failure() && !cancelled()`, `needs.x.result != 'failure'` or `needs.x.outputs.y == 'true'`. [The proposal](../../docs/actions.md#conditions-a-plan-has-no-word-for) is an `if` in a planned job and `outputs` in a runner's report, with replay and compatibility; [the backlog](../backlog/plan-conditions.md) has what is left to do. 308 was changing `actions_plan.go` beside this card, so it wasn't done here.
- **A job that is certain to be skipped** isn't refused for what only a running one needs, and what needs it is worked out from that. So a deploy that a pull request skips doesn't stop its file from being planned.
- **What the pages leave open is refused where it decides**: `16` against `'16'` in an `exclude`, a text beside an `if`'s braces, a matrix's name whose expression doesn't read the matrix.
- **The planner knows nothing of `prdomain`**, so that the domain can call it. The words and the fields' names are the event's, and a test holds them together.

**No contract** is registered: nothing public plans a file yet. Card 11's is the first.

**Assertions changed**: none.

**For later cards**

- **Starting runs (card 11)**: do [the conditions](../backlog/plan-conditions.md) first. `Context.GitHub` takes the page's names; `event` is the webhook's payload, by `FromJSON` if it is whole, and `Part` if the twin leaves something out. Give `Inputs: Map()` for a run that wasn't dispatched. An empty `Plan.Title` means the event's own title. `fail_fast` and `timeout_minutes`, 308's fields, are filled, and a test requests runs with them. A plan with two jobs of one name is given, and the domain refuses it (A10). `concurrency` at the top is refused, and is in many real files: card 14 may be wanted soon after.
- **Concurrency (card 14)**: the expressions of a group are checked, and not worked out. Drop its refusal in `plannable` and `plan`, and add the group to `Job` and `Plan`.
- **Dispatches (card 12)**: what `inputs` has of the defaults and types is the caller's to make. A `number` of a dispatch is a text there (documented).
- **Variables**: until they are modelled, a file whose outcome depends on `vars` is refused, unless the caller says what they are.
- A40 to A44 are new questions, with a step in [the capture](../backlog/capture-actions.md).

**Least sure of**: the default names of a matrix's jobs (A40), from memory but for their form: a required check is known by that name. Then what `needs.x.result` is under `continue-on-error` (A41), and .NET's way with numbers (A42).

`docs/releases/v0.0.9.md` is unchanged: no event changed, and every log and seed that loaded still loads. **The agreement suite** selects, samples and skips as before. No mutants were run.

**Network.** Some 15 ordinary pages of `docs.github.com`. No API, account or token.

`mise run verify` exit 0, with main and its cards 308 and 309 merged in. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed.
