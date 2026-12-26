# 327: Buildkite: rules that run its jobs

Depends on: 311, 322

## Goal and scope

The Buildkite side of `/_twin/runners`: jobs matched by step key, label, queue and tags, taken in the documented order of priority, with an exit status as the outcome.

From the review of retries and time (card 322): the twin ends a job 10 seconds after its timeout, so an end that a rule scheduled for later is refused, as the job is over. A rule's end is dropped, or moved into those 10 seconds, when its job is `timing_out`. And a rule has to answer a job that is `canceling` too: nothing else ends one.

## Context

Card K7 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A build made over REST finishes with no story once a rule is set, and stays scheduled without one.
- [x] A rule that fails the first attempt and passes the second meets an automatic retry.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A build started over REST runs and finishes by itself once a harness has set a rule.** `/_twin/runners` is Buildkite's too, with an outcome that is an exit status, a signal and its reason, a log as text or by digest, steps to upload and artifacts. What a rule says, and what it meets of Buildkite's: [rules that run jobs](../../docs/buildkite.md#rules-that-run-jobs). The rules are the twin's own; the pages' part is documented but where marked, and nothing is captured.

**Uploading steps was a small step**, so it is here and on no card: the job's uploads and then its artifacts are events of their own before its end, and the domain counts how many of them the log has.

**The conditions, by test**

- `TestConsumerIsServedByARunnerRule`, a new contract: a build is `scheduled` for an hour with no rule. With three, its first job uploads the rest, its tests fail once, are retried by their step and pass, and the log and the artifact are read. The saved log loads to the same bytes and goes on alike, as in every scenario there (`sameAgain`).
- `TestRulesStopTheirJobs`: cancelled alone, before its start and with its build; timed out with the rule's end an hour later, at the timeout's own second, and with a lost runner; a timeout that is retried.
- `TestRulesAndAgents`, `TestRulesAndAPausedQueue`, `TestRetriesGoToAnAgent`: the order of jobs and of agents, a pause that ends by itself, a stop with and without force, a lost agent.
- `TestOneJumpAndSmallSteps` and `TestASavedLogLoads` have random rules, agents and pauses in their random runs. The first was run once over 120 runs with other seeds.
- `TestNextIsTheFirst` holds the engine's line of jobs against a look at every one, over 500 random worlds.
- `TestRulesOnOtherClocks`: a step and a wall clock.

**Decisions**

- **Which agent**: with no `runner`, nobody is named and nothing waits, so a rule works in a world with no agents. With one, `ci-*` or `*`, the job is a connected agent's that could take it, and waits for one: that is how to test a pause, a stop or too few agents. An agent that happens to be connected isn't used unasked, as one that a seed left busy would hold every build up in silence.
- **The order** is the page's four keys. The engine's jobs have an `Order` beside their priority for it, and what was held up goes by them once it isn't, not by its seconds.
- **`retry=0` is a label**, so one rule fails the first try of every test. `times` can't say that.
- **An upload that is refused fails its job, with the reason in its log.** Otherwise the job would never end, and nothing would say why.
- **A stopped job ends with -1, `SIGTERM` and `cancel`** at that second (K52). What an agent does in its ten seconds isn't told.
- **At one second a rule comes before time**, so `run_for` of 60 makes a timeout of one minute.
- **The answer to a write is of the write.** With a rule due at once, and on the command's default clock, `POST builds` answered a build that was running or over. `Projection.Hold` keeps reads where the write left them until the answer is made. It is on for all of the Buildkite twin's writes, and for none of GitHub's.

**In the engine**: `Runner` and `Order`; `Take`, for a job that is accepted and not started; `Next` and `Of` in place of `Dues`; an outcome's blobs, by `blob.Namer` and `blob.Missing`; and a sorted line, as `Dues` sorted every job at every event.

**Assertions changed**: none of what a rule does. `runners_test.go` reads the line where it read `Dues`, and wants an empty list for a nil one; the toy's `Wake` asks `Next`; the README's build is run by a rule.

**Measured**, on a busy machine: a thousand builds of ten jobs run by one rule in one move of the clock, 31,000 events from the seed on, take 5.6 s made at once and 6.5 s made a second apart, and 9.3 s with a hundred agents, each job then waiting for one. With card 323 merged in, and the machine busier, the three took 10.2, 8.9 and 16.8 s. All but a sixth of it is the projection and reading steps. `BenchmarkRuledBuilds` repeats it.

**What the Actions card can use**

- `Next(now, could)`: `could` says whether GitHub would have the report now, or from when; `now` is the last event's time. A draft that `Check` refuses breaks the twin from a `Wake`, so ask it there.
- **An outcome can be several events.** Count what has been told as it is applied (`Domain.did`), never as it is made: a saved log is then the same half way.
- `checkFollowing` refusing a report (card 311's open question) can be answered as here: end the job as failed, with the reason in its log.
- `Rule.Runner` is there for a `runner_name`. The made-up `GitHub Actions <id>` is for a rule without one.
- `Projection.Hold` for the answer to a dispatch, if the run is to be `queued` in it.
- `prdomain.Missing` can be `blob.Missing`, as `pkgdomain`'s is now. It was left alone, as 324 and 325 are at work there.
- A label such as `retry=` for `run_attempt` is worth having from the start.

**For other cards**

- K10: rules, a webhook and the flaky workflow are all there for it.
- Slice 2: a concurrency group is one more reason in `Domain.could`, and a job's changed priority needs a word to the rules, which have the one it began to wait with.
- A rule for every job that uploads steps runs what it uploads, which uploads more, up to the build's quotas. The doc says to name the job.
- **Left out**: a job's log as it runs, and how a process answers `SIGTERM`; an idle agent that is told to stop doesn't disconnect by itself, as before; `GET /_twin/runners` doesn't list the jobs that are held up, and why.

**With webhooks**: card 323 landed meanwhile and is merged in. A webhook hears of the jobs that a rule runs as of any, once each and in the log's order, and on a wall clock a build started over REST runs and is told of with nobody asking for anything (`TestRulesAreHeardOf`). `Pinned`, in which the outbox reads, goes before `Hold`. Both cards' events are in the random runs of `TestASavedLogLoads`.

`docs/releases/v0.0.9.md` has no line of this card: v0.0.8 had no Buildkite, and no log of GitHub's has a rule. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: pages of `buildkite.com/docs` only.

With main and card 323 merged in: `mise run verify` exit 0, `mise run gen:check` exit 0, `mise run contracts` 236 of 236. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on Buildkite's server, twin and builds, the engine and the command.

**Least sure**: how a retry's affinity and the agents' priorities go together (K69); -1 for a job that somebody cancelled, where another page has 143 (K52); and that an agent takes a job at the very second it is free.
