# 311: Runner rules, for any twin

Depends on: 297, 301

## Goal and scope

A domain like faults': `runner_scripted` and `runners_cleared`, by the harness, unstepped, under `/_twin/runners`. A rule matches waiting jobs by a name and labels, for the nth, the next N or all, and says when one starts, when it ends and with which outcome, a value the twin reads. The domain answers, for a waiting job a twin describes, what is due and when; the twin's own `Wake` makes its events.

[Seam 3](../../docs/ci-plan.md#what-would-be-one-piece-of-engine) says what is shared and what each twin supplies. A fault rule's window and hit counts are in `faultdomain` and `faultproj`, and runner rules would be their second user: share them then (card [297](../done/297-engine-takes-domains.md)).

## Context

Card E3 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A toy twin's job is started and ended by a rule at the right seconds on each clock.
- [x] A saved log loads to the same bytes.
- [x] A rule that matches nothing changes nothing.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**`internal/engine/runners` is the domain, `/_twin/runners` its control plane (`control.Runners`), and neither twin uses it yet.** What a rule says, what happens when a rule or a job goes away, and what a twin supplies are in [runner rules](../../docs/runners.md), with the decisions. The rules are the harness's own, so there was no page to read again and no label to give; [the CI plan's](../../docs/ci-plan.md#open-questions) second question is answered.

**Shared with fault rules**: `internal/engine/rules` has the window, the hits and which rule wins. `faultdomain.Rule` embeds the window, and `faultproj.Counts` calls the count. No test of faults was edited, and a rule's JSON has its fields in the same order.

**Also new in the engine**: `eventlog.Log.Domains` and `engine.Held.Domains`, so that the control plane can say what the rules did; and `projection.Tableless`, a module for events that change no table.

**The toy** (`internal/engine/control/toy_runners_test.go`) is the doorbells' repairs: a backend asks over the API and polls. A rule starts and ends one at 5 and 35 seconds on a manual, a step and a wall clock, on the last with nobody asking. Each scenario's saved log is loaded again and compared byte for byte, with its rules' counts and what is due next.

**Both real uses were sketched, run and thrown away**, on copies of the sibling worktrees of cards 307 and 308 as they were on the day.

- _Actions_: a matrix of two under one key, one job named by its own name and the other by the key and `repo=acme/api`, with steps; then a job that needs both, cancelled as it ran. All in the right seconds, the log loads to the same bytes, and `prdomain`'s tests passed with the rules wired in.
- _Buildkite_: jobs by step key, `queue=` and `pipeline=`, a soft failure, the build blocked after them, and a build cancelled as its jobs ran.

They changed the interface in one way. A job that is cancelled and whose runner has still to answer, which both services have, is `Stop` and `Due.Stopped`. That each word can be said twice is what let Buildkite's sketch tell all its jobs' states after each event.

**What the Actions card supplies**

- The outcome: `conclusion`, and `steps` as names and conclusions. Numbers, statuses and times are the twin's to fill in.
- Names: the job's and its key. Labels: its `runs-on`, with `repo=` and `workflow=`.
- One call at the end of `runChanged`, which every change of a run goes through in card 308; and `Over` for a deleted run's jobs. In `Wake`, one more offer beside `wakeRuns`, skipping a repository that isn't `reportable`.
- A made-up runner for the start: `GitHub Actions <id>`, as hosted ones are named (A15).
- Rows for both types in the event type table, `runners.Rule.Labels` in `emptyIsAbsent`, and the count in `domains_test.go`.
- **Decide**: a report that `checkFollowing` refuses, as one that would skip a matrix without a `matrix_name`, is passed over in silence, so the job never ends. It should be said somewhere.

**What the Buildkite card (K7) supplies**

- The outcome: `exit_status`, `signal`, `signal_reason`.
- Names: the step's key and label. Labels: its agent tags, `queue=` with the queue it was given if it names none, and `pipeline=`. The step's priority.
- `Start` when a job is running, not when it is accepted: the start is then due still, and `Wake` makes `job_accepted` and then `job_started`, in one second. A job that a story has accepted is started by the rule too, until agents have names to tell them apart by.
- Its events name a pipeline by its slug, so the job's ID has to lead back to the slug it has by then.
- A paused queue needs nothing: `Check` refuses the job, and it is taken once dispatch resumes. An automatic retry needs nothing either, if the new job has an ID of its own.
- A log, later: text in the outcome is enough if it is short. One named by digest needs `Scripted` to be a `blob.Namer` when its outcome is, which it isn't yet.

**Left out**: a limit on how many jobs a rule runs at once; labels with a `*`; a job whose priority changes while it waits (K8's `job_reprioritized`); and showing, in `GET /_twin/runners`, the jobs with the names and labels they have, and those held up. The last would help whoever's rule matches nothing.

**No saved log or seed of v0.0.8 stops loading**, so `v0.0.9.md` has nothing of this. Nothing changes what the agreement suite selects, samples or skips.
