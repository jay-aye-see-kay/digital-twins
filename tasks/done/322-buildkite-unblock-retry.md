# 322: Buildkite: unblocking, retries and time

Depends on: 316

## Goal and scope

`job_unblocked` with fields as meta-data, `job_retried` by hand and by rule, rebuild, retry of failed jobs, `job_canceled`. The deadlines: a step's timeout, a scheduled job's expiry, the build's lifetime.

## Context

Card K8 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

The reviews' findings are written here as what should hold.

- [x] A job nobody takes expires when the clock passes 30 days and not before.
- [x] A timed-out job fails its build.
- [x] A retried job's build leaves `failed` and comes back.
- [x] Nothing is accepted after the lifetime: no retry, unblocking or upload.
- [x] A retry rewrites no history (card 307): what has ended stays as it ended, with its times, a finished wait before which something is retried too.
- [x] Of two blocks in a row, unblocking the first has the build finish again at the second: `finished_at` is then the second's, though the state is `blocked` before and after (card 307).
- [x] An upload with `replace` that takes a pending retry away takes its step, and leaves its earlier attempts as history; the domain and the projection say the same of it (card 316).
- [x] Automatic retries follow the page's rules, by exit status, signal, its reason and limits, and REST says in which job, how often and how a job was retried.
- [x] A job, or all that failed, is retried over REST; a build is rebuilt; a block is unblocked with fields, required or not, which are its build's meta-data; one job is cancelled.
- [x] A timeout holds of the step, the pipeline and the organisation, up to 2,147,483,647 minutes, more than a `time.Duration` holds.
- [x] A lost agent's job is retried by its step's rule, and a forced stop of an agent at work cancels its job and build.
- [x] One jump of the clock and small steps give the same, and so does the saved log.
- [x] The state function agrees with an independent model over random builds with retries, unblocks, cancellations and deadlines.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A backend can unblock, retry, rebuild and cancel over REST, and time does the rest.** Eight operations more (a job's unblocking, retry and cancellation by both addresses, a build's rebuild and `retry_failed_jobs`), on eight event types more, three of which the twin makes itself. The rules, and how sure each is: [unblocking, retries and time](../../docs/buildkite.md#unblocking-retries-and-time). All is documented or believed; nothing is captured.

**For flaky tests**: `retries_count`, `retried_in_job_id`, `retry_source`, `retry_type` and `retried_by` are served, by hand and by rule, and [the table](../../docs/buildkite.md#by-hand) says which is on which job. The pages show a retry and never a job that was retried, so half of the table is put together from the tables' words and the GraphQL schema (K47). A test that fails and passes when it is retried never has its build `failing`.

**The conditions, by test**

- `TestTime`, `TestDeadlines` and `TestLifetimes`: 30 days and a second before; the page's table of overdue builds; what comes first at one second.
- `TestConsumerRetriesAFailure`, `TestConsumerFindsAFlakyTest` and `TestConsumerUnblocksARelease`, three new contracts.
- `TestHistoryStays`, and the invariant in the model's test: no job that has ended changes, but by being retried.
- `TestAReplacedRetry`, and `TestKeptStatesAreTheFunctions`, which now has every event of a build and compares the projection with a telling of its own.
- `TestAutomaticRetries` is the page's sentences, a rule and an ending at a time.
- `TestTimeouts` has the longest timeout there is, also at the end of the year 9999.
- `TestOneJumpAndSmallSteps`: eight random stories over weeks, one jump, small steps with reads, and the log loaded again.
- `TestAgainstTheModel`: 20,000 random builds with retries, unblocks, cancellations, timeouts, expiries and lifetimes. Run once over 300,000 with another seed: 1.7 million moments, 188,000 retries, no difference. Both tellings are by one hand, so a page misread is misread twice.
- `docs/releases/v0.0.9.md` has no line of this card: v0.0.8 had no Buildkite.

**Decisions**

- **The function is handed one thing back: that a step's turn has come.** Without it a retry moved a finished wait back. Without a retry or a cancellation it changes nothing, which the model's test checks. An upload resets it for what nobody has taken, as 316's test of a wait uploaded before a step wants.
- **An automatic retry is a follow-up event by the harness**, not by the build's creator as the design had it: `retried_by` is null for one.
- **A timeout is two events**: `job_timed_out`, and the job's end by its agent, or by the twin 10 seconds later with what the page says of one (-1, `SIGTERM`, `cancel`). A person's cancellation waits for the agent for ever, as before: no page gives its status.
- **At one second an expiry comes before the lifetime**, so a job nobody takes fails its build, and the page's "scheduled: canceled" is seen only with a shorter lifetime (K50).
- **An organisation's timeouts are an event**, `timeouts_set`, in minutes; the lifetime by the harness alone.
- **`builds.finishes` counts how often a build has finished**, for two blocks in a row and for webhooks (323).
- **`scheduled_at` of an uploaded job is now its uploader's**, as the page on concurrency says. It was the upload's time.

**Assertions changed in tests there were**: a job that its step retries, a lost agent's such job and a forced stop at work were refused by name and are now done (four cases taken out, each with a test of what happens now); the pipelines of the example world, which has `web`; the count of operations; the operations that take a body. Everything else is as it was.

**Measured**, on a busy machine: loading the thousand builds of `BenchmarkLoadBuilds` 3.8 s, where the commit before took 4.7 s in a worse moment. A page of 100 builds took 163 ms and 137 ms before it, one after the other and with noise as large.

**For later cards**

- K7: a job that is `timing_out` waits for its runner as one that is `canceling` does: `runners.Stop`. A retry is a job of its own ID, with a number of its own, and `scheduled_at` is its first job's.
- 323: compare `finishes`, not `state`, for `build.finished`; `build_lifetime_reached` that ends a blocked build sends nothing. A build can run and finish more than once.
- Slice 2: a synchronous child takes its parent's deadline; the function has what a concurrency group needs of a retry (its `scheduled_at`), and no `limited` state.
- Not served, by name: `reprioritize`, a job's timeout changed while it runs (the Agent API's), `allowed_teams`.
- On a wall clock the example world is long past its lifetimes, so its open builds end as it is loaded.

`mise run verify`, `mise run gen:check` and `mise run contracts` (227 of 227, on a second run: the first met a port of `TestReviewerApp` that something else had, which nothing here touches) exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on the server and the twin. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: pages of `buildkite.com/docs` only.

**Least sure**: what the API refuses of a block's fields (K47); `retries_count` of the job that was retried; that a forced stop has a null `cancel_reason` (K52); that a rebuild has the build's steps and not the pipeline's (K51); and `automatic: true` not retrying a lost agent, which is the page to the letter.

### After the review

An outside model agreed over 6,000 random builds. Fixed, each with a test:

- **Deleting a pipeline scanned whole tables**, minutes for 5,000 builds: `builds.rebuilt_from` and `jobs.retry_of` have indexes now, and it takes 0.4 s for 5,000 builds of ten jobs. `TestDeletingScansNothing` asks the schema of every key that refers to a row which can be deleted; there were no others.
- **A rule with `signal_reason: cancel` and no `exit_status` retries a timeout**, the twin's -1 too, as a sentence of the page is about just that (believed, K53). `automatic: true` and `"*"` stay 1 to 255.
- **`retry_failed_jobs` is one event, `jobs_retried`**, and one change of the build. As one event for each job it went through `failing` within the request, which 323's webhooks would have told.
- **`"states": "failed,"`** says that a name is empty.
- What a runner rule owes a job that is stopped is in [K7](../backlog/buildkite-cards.md).

Main, with card 321's shared server and command, is merged. The changed assertions: `TestConsumerRetriesAFailure` counts one event, and `TestKeptStatesAreTheFunctions` wants 5 lifetimes where it wanted 10, as its random events are others now.
