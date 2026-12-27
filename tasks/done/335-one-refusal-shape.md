# 335: One shape of refusal for every twin

Depends on: 329, 330

## Goal

A write is judged once, by the domain, and the API says its refusal in the service's words, in one way for Buildkite's and npm's twins.

## Context

Findings 7, 8 and 9 of [the tech health review](../ideas/tech-health-2026-12-27.md): Buildkite's REST checks a write from the projection and the domain checks it again from its own state, so a disagreement is a 500; HTTP statuses stand in the domain; and `Refusal` types sit where npm's twin can't import them. GitHub's `command` maps the domain's refusal instead. npm's writes come next and would copy it.

## In scope

- `Refusal` in the engine's packages, with no status in it; Buildkite's handlers map a domain's refusal to the page's status and words in one place, and check nothing twice but what only the request says.
- The event's own time used wherever a rule asks for now.
- A forced choice, in the type table, of whether each derived system runs for an event type, where a hand-kept switch decides today (finding 8).

## Out of scope

- Moving GitHub's packages under `internal/github`. GitHub's own handlers.

## Done when

- [x] No answer of Buildkite's changes, by a comparison made before anything moves, or each that does is listed with its page.
- [x] A write that the domain refuses for a reason no handler names answers 500 in a test only, never on a path that random writes reach.
- [x] `mise run verify` and `mise run gen:check` pass; `mise run fidelity`'s total is unmoved.

## Outcome

**A write to Buildkite's twin is judged once, by the domain**, at the event's own time, and one file of the API, `internal/buildkite/rest/write.go`, says the refusal in the page's status and words. What passes between them is `internal/engine/refusal`, for npm's twin too: [refusals](../../docs/server.md#refusals).

**The conditions, by test**

- **Compared before anything moved.** A throwaway program (not committed) sent random writes, the harness's events and clock moves to the binary of main, and then the same requests to this one: nine runs, 129,012 requests, on a step and on a manual clock, with every status, header and body compared. It met every refusal that the handlers had, by both of a job's addresses, but for the quota of 4,000 jobs. Main's binary against itself was the same.
- **Two answers of Buildkite's differ:**
  - A pipeline that is made or changed with both a cluster that isn't there and a `clone_mirror_url` has the same two entries in its `errors`, the cluster's first ([pipelines](https://buildkite.com/docs/apis/rest-api/pipelines), which gives no order). The comparison saw it 8 times, and nothing else.
  - `retry_failed_jobs` of a build near 4,000 jobs ([builds](https://buildkite.com/docs/apis/rest-api/builds)) counts only the jobs that it would retry. It counted those that can't be retried as well, and so refused some that fit. This is by reading the code; no run reached it.
- `TestEveryKindOfRefusalHasItsAnswer` finds every constant of a domain's and fails for one with no answer. `TestRandomWritesAreAnswered` sends 2,000 steps of random writes and wants no 500, and each kind of write both taken and refused. With one row of the table taken out, both fail.
- A thing that goes between a handler's look and its append, as on a wall clock, was a 500, and is now the 404 or the refusal.

**Decisions**

- **`Held.Judge` says what `Append` would, and records nothing.** It is for three cases: a request that is wrong in itself, whose faults are told with the domain's; a block that can't be opened, which is said before the body is read; and which of a build's failed jobs can be retried.
- **An ID that names nothing is an empty name in the payload**, which the domain refuses. An agent that has gone is one too, as its name may be another's by now.
- **The domain's words are the API's** unless the table has others. The table has the codes `ci_skip`, `branches_disabled` and `branch_mismatch`.
- **`refused` is an error type**, in the allowed list of `errors_test.go`: a sentinel can't carry reasons. `refusal.Because` needs no wrapping (`.golangci.yml`).
- **`projection.System.Runs`** says of every event type whether a system runs, and `projection.New` refuses a type that is missing. GitHub's two are columns of the event type table, `gate` and `size`; Buildkite has no such file, so its one is a table in `buildproj/types.go`. A type that has a system run and no case in it fails the tick. No type was found wrong.

**Assertions changed**: none of an answer. The type table's own tests have the two columns, and `rest_test.go` a type's new name.

**The words of some of the harness's own refusals changed** (`/_twin/events` and a seed, all still 422): a pause's minutes are looked at before its agent; several jobs retried in a build that is past its lifetime or cancelled are refused for the build, and not "job 0"; a new pipeline's name before its cluster.

**For later cards**

- **A branch with event types of its own** gets the type table's three new cells for each when it merges: `gate`, `size` and `rules`, or `no` before each, after `safe`. The load names a row that lacks them.
- Npm's publish (337) has a sentinel for each rule and one table, agreed with this card. Each sentinel becomes a `refusal.Kind` when the two meet, and `orgdomain.ErrNotImplemented` of npm's can be `refusal.ErrNotImplemented`, as Buildkite's is.
- A new write of Buildkite's: `s.append`, and a row in `answers` for each new kind.
- A handler's reads of what only a check needed are gone: `pipeproj`'s `Taken`, `HasQueue` and `Reader.Buildable`, `buildproj`'s `StatesOf` and `Configuration`.

**Least sure**: that the two answers above are no worse than what was there, as no page speaks of either; and that asking the domain once for each failed job is quick enough in a build of thousands, which wasn't measured.

`mise run verify`, `mise run gen:check` and `mise run contracts` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: none but `gen:specs`.

### Merged with cards 331, 332, 333 and 337

- **Card 333's list of what three systems skip (`besidePulls`) is a third column, `rules`**, so whether a system runs is said in one place. What a system looks at once it runs stays its own, in `scope.go`: [which decides what](../../docs/projection.md#systems-that-look-narrowly).
- **333's test now holds the table too.** Its second projection runs every system after every event, the gate over every open pull request and the size over every repository.
- **It found a fault, from before this card**: a commit made over the API, and a branch or tag that `git push` creates or moves with new commits, didn't change the repository's `size` until some later push did. They do at once now (`size` of `commit_created`, `ref_created` and `ref_updated`; `TestSizeOfWhatGitPushes`). So GitHub's `size` and `diskUsage` differ from before after those three, and that alone.
- `workflow_artifact_deleted` has its cells: none of the three systems but `rules` runs for it. Card 332 brought no event type.
- Npm's errors are as card 337 left them.

After the merge `mise run verify`, `mise run gen:check` and `mise run contracts` exit 0, and the fidelity total is as above.
