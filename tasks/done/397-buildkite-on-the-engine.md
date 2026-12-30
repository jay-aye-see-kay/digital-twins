# 397: Buildkite's twin on the engine

Depends on: 394

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

`buildkite-twin` runs on one state, with its retries, deadlines, runner rules and webhooks.

## Context

`internal/buildkite`: 45 types of write in `pipedomain`, `builddomain`, `orgdomain` and `hookdomain`. `internal/engine/runners` is shared with GitHub's twin; say in the Outcome what 406 has to know.

## In scope

- Each write's check and change in one place over SQL; the Go maps deleted.
- Follow-ups (`builddomain/retries.go`), deadlines (`time.go`) and the runner rules, over the state.
- Its webhooks and story builder.

- The runner rules as rows: their endpoint and the toy's tests of them wait behind the build tag `card397`, which goes.
- Its example world without the lines that the twin now makes by itself, in the same order, so that no ID moves.

## Out of scope

- Its control endpoints (412).

## Done when

- [ ] Its tests are green, but those of the log. All but one: see below.

## Outcome

`buildkite-twin` runs on the one state: checks, retries, deadlines, runner rules and webhooks. No Go map of its world is left.

**Red, and left so**: `TestBaseHasNoBuildForEver` (`internal/buildkite/world`). The example world ended with 5 lines dated ahead, which cancelled builds 4 to 6 of `api` on 1 July. Nothing is dated ahead now, so they went, and on a wall clock those builds stay `canceling` for ever. 413 can mend it: once the world is Go, it makes those writes if its clock starts after them. The world's other lines have the numbers that they had, with gaps where the twin makes the write itself.

**The shape**

- **A domain is one package**: each write has its check and its change, and the tables are beside them. `orgproj`, `pipeproj`, `buildproj` and `hookproj` only read.
- **A write that is about a build derives it as its last step** (`builddomain/derive.go`), so there is no system for it, and no table of which types need it. It notes the state changes for webhooks, the build's next deadline (`builds.due_at`, `due_job`), and tells the runner rules.
- **In the engine**: `projection.All` and `ScanJSON`, beside `Get` and `ScanTime`, for rules, which look at no error.

**The runner rules, for 396 and 406**

- `runners.Module` has two tables, `runner_rules` and `runner_jobs`. A twin calls `Wait`, `Hold`, `Take`, `Start`, `Stop` and `Over` as it changes its rows, and `Next` in a deadline of its own. Nothing is told by a callback any more.
- **`Job.Lane` is new**: which jobs the service holds up together. `Next` asks the twin once for each lane, not for each job. For GitHub it is the repository, as an archived one takes no report.
- **What is refused of one job alone**, as GitHub's check of a report can be, isn't a lane's: the function given to `Next` returns true for it, to be offered the next. Many such in one lane are slow, as each sorts it.
- **`Hold`** is for a job that waited and has to wait for something else again.
- `control.Runners` takes the state, and why something due is held.
- A job's `job` in `GET /_twin/runners` is now the ID of its row, where it was `1/0`.
- **A repository that is deleted** takes its jobs' rows with it before anybody can tell the rules. Buildkite has a system that drops the rules' jobs that aren't there any more (`forgetJobs`).

**What the engine's interface was like**

- **"What is owed is a row" stays comfortable.** The retry was a column already (`jobs.retrying`), the follow-up is one indexed query, and nothing has to be reset when a write fails. The one care is that the write which pays it clears it.
- **A deadline knows too little and is asked too much.** It isn't told the time of the last write, which the runner rules read from `meta`, nor how far the clock is going. It has to make the whole write for each question, and for an upload that reads its YAML. I would give it the time to look until, and have it offer a function that makes the draft.
- **Check and change find the same rows twice.** I would not change that before the refactoring is over.
- **Four modules repeat the same ten lines** from a payload to its check and change. `Module` could take the writes themselves.
- **`Config.Around` is one function**, so a test that keeps the writes beside the webhooks needs `both` (`twin.go`). GitHub's twin will too: a list would do.

**Speed**, main and here, on a machine that others used too:

|                                        | main   | here           |
| -------------------------------------- | ------ | -------------- |
| The example world, to its first answer | 0.07 s | 0.10 s         |
| 1,000 builds of 10 jobs, 31,000 writes | 3.4 s  | 5.0 to 6.0 s   |
| The same with a webhook for all of it  | 7.8 s  | 9.0 to 10.2 s  |
| The same run by a rule                 | 3.8 s  | 11.6 to 13.1 s |
| The same for 100 named agents          | 7.2 s  | 21 to 27 s     |
| One build of 4,000 jobs, 300 writes    | 4.0 s  | 5.0 s          |
| Its 3,900 jobs expiring one by one     | 52 s   | 64 s           |

- **Runner rules are three times slower.** A third of that is the deadlines, asked two or three times a write, each with a few queries of 10 to 20 µs. What I would do is above: a deadline that is told until when.
- **A write** is mostly `derive`, which reads all of the build's jobs, and finding the build and the job twice.
- **A build of 4,000 jobs is quadratic, on main too**: every write reads the whole build, 15 ms. Most of it is scanning rows and decoding each step. Only an upload changes a build's steps, so its plan could be kept (`KeptBy`).
- `BenchmarkLargeBuild` can't be compared: here a twin makes what fell due as it starts, and on main at the first question.

**Answers**: some 370,000 over HTTP, to random operations on step and manual clocks, refusals, runner rules, agents, webhooks and moves of the clock among them, were main's to the byte, headers included. Only the rules' job IDs differed, and with them once whether an answer was chunked. The last 25,000 were of the code as it is committed, and the others of it before the renames that the linter asked for.

**Tests**: those of saved logs, rebuilds and schedules are gone. Where they held more, an image stands in: a twin goes on from one in the middle of its rules, and a world with every type of event is the same from a seed and an image.

**For later cards**

- **395, 396**: a story lets go of its database when Go collects it, so one told inside a `synctest` bubble hangs or panics: tell it outside.
- **407**: `webhook_attempts` has nothing but which deliveries had their attempt, and goes once the outbox is rows. `state_changes` has the last write's alone.
- **413**: the example world, above. `docs/events-buildkite.md` waits for `cmd/catalogue`, which doesn't build yet.
