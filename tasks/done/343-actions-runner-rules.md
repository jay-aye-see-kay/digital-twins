# 343: Actions' jobs run by rules

Depends on: 311, 317, 332, 338

## Goal

A harness says once how jobs end ("`test` passes in 90 seconds, fails one time in ten with this log, leaves this report"), and a push, a dispatch or a re-run then has its whole run by itself, on the twin's clock, as on Buildkite's twin.

## Context

The rules and their engine are cards [311](../done/311-script-runner-rules.md) and [327](../done/327-buildkite-runner-rules.md); Actions' reports are cards 304, 317, 325, 331. Without this a consumer must play the runner for every job. What earlier Outcomes left: `Wake` asks `Check` first; outcomes of several events are counted as they are applied; a rule reports `outputs` (`{}` when none) where a later `if` reads them; a report that would be refused fails its job with the reason in the log.

## In scope

- `POST /_twin/runners` and the seed's form for GitHub's twin, in the same shape as Buildkite's where they mean the same: match by repository, workflow (path or name), job (id, name, matrix values), event, branch, labels of `runs-on`, attempt; an outcome with a conclusion, times to start and to run, steps with theirs, log, outputs, annotations, artifacts, a check's summary; shares and sequences ("fails twice, then passes"); order and default.
- Jobs waiting (`needs`, a group, `max-parallel`), stopped while running (a cancel, `if: always()` steps, the five minutes), out of time, re-run (attempt), of an expression matrix.
- What can't be ended by a rule, such as an unmodelled job, is said by name.

## Out of scope

- Running a step's script. Rules by GraphQL or REST: this is the harness's.

## Done when

- [x] A push to a pull request with tests in a matrix, a flaky job and a deploy that needs them runs to the end with nothing else asked; `gh run watch` ends; the merge gate, webhooks, logs and artifacts are as if a runner had reported.
- [x] A month of pushes with rules, in a seed and by HTTP, gives the same runs for the same seed and clock, and its saved log loads to the same bytes, with the rules or without.
- [x] Rules against jobs played by hand: a random comparison on the same events.
- [x] The docs say what a rule may say, once, for both twins, with what differs.
- [x] The design doc says what was built, and `docs/releases/v0.0.9.md` what a saved log no longer loads.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A harness says once how jobs go, and every push, pull request, dispatch, merge group and re-run then has its whole run by itself.** `/_twin/runners` is GitHub's twin's too, over HTTP or as a `runner_scripted` event of a seed. What a rule may say, once for both twins, with what differs, is in [runner rules](../../docs/runners.md); what GitHub's has of its own in [rules that run jobs](../../docs/actions.md#rules-that-run-jobs). In code: [`actions_runners.go`](../../internal/eventlog/prdomain/actions_runners.go).

**The conditions, by test**

- `TestConsumerIsServedByRules`, a new contract: a pull request with a matrix, a flaky job, a deploy that needs them, a required check, an App's webhooks, a log, an annotation, reports, a re-run and the merge, with nobody playing the runner. `TestConsumerWatchesARunWithGh`, another: `gh run watch` on a wall clock ends.
- `TestMonth` (`internal/scale`): a month in a seed and over HTTP. The same requests give the same log; the saved log loads to the same bytes, with the rules in it and with a harmless event in place of each.
- `TestRulesBesideAHand`: random pushes, dispatches, rules, cancels, forced ones and re-runs are played twice, with rules and by a runner written from the docs that steps through each job second by second. The two logs are the same, line for line: 150 schedules in the suite, 2,000 by hand. Eleven faults put in by hand each failed a test; a twelfth changed nothing that can be seen.
- `TestRuleSteps`, `TestRulesAndStops`, `TestRulesThatWait`, `TestRulesAndReruns`, `TestRulesHeldUp`, `TestRulesAreRefused`: each case of the card at its second. `TestASavedLogLoads` has random rules.

**Decisions**

- **`share` is a rule's own** ("one time in ten"), in the engine, for both twins. What it draws hangs on the rule and on how many jobs it matched, and not on the twin's `-seed`, which a saved log doesn't have. A sequence, "fails twice, then passes", is `times`, or the label `attempt=`.
- **A job is two events, however many steps it has.** All steps are told as it starts and again as it ends, so in between a poll sees the first `in_progress`. An event a step would have cost a month of pushes more than everything else a rule does ([backlog](../backlog/runner-rule-extras.md)).
- **A stop keeps the steps honest**: what ended keeps its log, the step that ran is cancelled with the runner's own line in it (remembered), `always` steps run on for 5 minutes at most. A timeout is known as the job starts, so its steps are told too.
- **An end that is refused** fails the job with the reason in its log. If its failure is refused too, `GET /_twin/runners` says why under `held`, and the clock ends the job.
- **`GET /_twin/runners` lists the jobs** that wait or run, with the names and labels a rule can call them by. It is what a rule that matches nothing needs, for Buildkite's too.
- **A plan has the values of a job's matrix** (`matrix`), for `matrix.os=`: a job with a `name` of its own can't be told by them otherwise.
- **`*` in an artifact's name is the job's name**, and in a runner's a number, since one rule serves a whole matrix.
- **Answers to writes are held**, as Buildkite's are (`Projection.Hold`): with a rule that takes no time, a mutation's answer had a commit whose checks had all passed. No other test noticed.

**What changed in the engine** (`internal/engine`, for card 334): `runners.New` takes `func(Rule[O]) error`; a rule has `share` and `seed`, and `*` in labels; a `Due` has `RunFor`; `Stop` may name a later time; `Domain.Why` and `Domain.Jobs`; and `GET /_twin/runners` has `jobs`. Nothing in `internal/eventlog`. `orgdomain` has `Last` and `OnRepoDeleted`.

**Speed.** A month of 1,200 pushes, each with a matrix of four, a lint and a deploy, whose tests leave steps, logs and a report: CPU time on a machine that others used (load 12 to 25).

|                                                   | Events | CPU          | Events a second |
| ------------------------------------------------- | ------ | ------------ | --------------- |
| A seed with rules, before the two steps below     | 23,152 | 13.1 s       | 1,770           |
| The same, now                                     | 23,152 | 8 to 9 s     | 2,600 to 2,900  |
| Its saved log                                     | 23,152 | 8.5 to 9.4 s | 2,500 to 2,700  |
| Over HTTP, a request a push and one for the clock | 23,558 | 12.6 s       | 1,900           |
| 2,400 pushes in a seed                            | 45,894 | 17.0 s       | 2,700           |

So it grows with the events and no faster. Two things did: the push webhooks' states read every commit of the repository twice a push, whether or not anybody listens (they ask of one commit now, `prproj.Reader.HadCommit`), and an artifact's name was looked for among all the repository's.

**Assertions changed.** None of an answer of GitHub's API. `TestLatestPush` asks `HadCommit` of every commit, where it compared two lists. The toy's and Buildkite's tests of `GET /_twin/runners` have `jobs` in it. `plans.want` and `TestRest` have `matrix`. `domains_test.go` counts seven domains. `TestASavedLogLoads` closes fewer pull requests, to make room for rules.

**Nothing v0.0.8 saved stops loading, and no ID moved**, so `v0.0.9.md` only says that there are rules. A log saved since card 324 by a build of this branch's past, with a matrix from a file in it, doesn't load: its request has no `matrix`. No release has made one.

**For later cards**

- **334**: a rule's report is checked before it is offered (`Domain.ruled`), so none is refused. `skip` goes in `wakeRules`' `could`.
- **Environments, called workflows, approvals**: a job that becomes `queued` is a rule's, whatever held it. A run that isn't started has none, and `GET /_twin/actions` has it by name.
- **Schedules**: with rules, a year's jump makes every run and its reports; their cap should count both.
- **Another twin's jobs** want `Why`: it is what a harness reads when nothing happens.
- What a runner rule could say more is [in the backlog](../backlog/runner-rule-extras.md): times that vary, for histories that aren't flat, first.

**The agreement suite**: nothing it selects, samples or skips changed. A request that writes holds what it reads after; reads are as they were. No mutants were run.

**Network**: none, but for `gen:specs`.

**Least sure of**: the line a stopped step's log has; that `always` steps don't run once a job is out of time, where only the page on cancelling speaks of them; and that a consumer can live with steps that are told at the start and the end alone.

**Checked**, with main and card 338 merged in: `mise run verify`, `gen:check` and `contracts` (261 of 261) exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed.
