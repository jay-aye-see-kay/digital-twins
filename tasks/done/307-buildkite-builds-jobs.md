# 307: Buildkite: builds and jobs

Depends on: 303, 306

## Goal and scope

`build_created`. The pure function of a build's steps and reports: the jobs, each one's state, the build's state and `blocked`. Wait, block, `depends_on`, `soft_fail`, `broken`. The three lists of builds with their filters, one build, create, cancel; the lists of jobs and one job.

## Context

Card K5 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A table test of the function has a wait after a failure, `continue_on_failure`, a block with each `blocked_state`, a dependency that fails with and without leave, and a soft failure.
- [x] REST shows `passed` where the function says `finished`.
- [x] A build made over REST and one from a seed are the same event.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A backend can ask for a build, poll it and cancel it.** Nine operations more: the three lists of builds with all their filters, one build, create, cancel, the list of a build's jobs, and one job by either address. The rules, and how sure each is: [builds and jobs](../../docs/buildkite.md#builds-and-jobs).

**Beyond the card, one thing**: `job_accepted`, `job_started` and `job_finished`, told by the harness. Without them no build in a twin gets further than `scheduled`, so neither the projection nor REST could be tested. Agents, logs, artifacts and uploads are still K6's.

**The conditions, by test**

- `TestExamples` has the pages' own pipelines and the card's cases: a wait after a failure, `continue_on_failure`, each `blocked_state`, a dependency that fails with and without leave, a soft failure. `TestAgainstTheModel` takes 20,000 random builds from beginning to end, one report at a time (some 90,000 moments), beside a second telling of the rules that looks at every step each time. Both are by one hand, so a page misread is misread twice. Every state was met at least 100 times. It found one fault that no table had: a plain wait behind one that continues was `waiting` when it could no longer run.
- `TestConsumerRunsABuild` has `passed` and `failed` where the function says `finished`, and is a new contract.
- `TestSameEvent`: over REST and from a seed, the event and the body are the same to the byte.
- `docs/releases/v0.0.9.md` has no line of this card: v0.0.8 had no Buildkite.

**Decisions**

- **The function, `jobs.Plan.Derive`, remembers nothing.** It takes the steps and a report for each job, so a retry (K8) is a changed report or a new step and no new rule. Times aren't its business: they are when the projection saw a state change.
- **What is stored**: the rows of a build and of its jobs hold their states, internal and as REST has them, their times, and the build's counts of scheduled and running jobs. A row changes only with an event about its build. `TestKeptStatesAreTheFunctions` compares them with the function after each of some thousand random events, and again in the twin that the saved log makes.
- **An event names a job by its place in the build**, from 0, so a seed can be written by hand. A harness that has a job's UUID from REST has to count.
- **A build is refused, with a 501, where no page says what it would be**: a queue the cluster lacks, no default queue, a step's `agents` beside the pipeline's where K27 matters, steps that wait for each other, no steps, a pull request's fields (K20), an author who is no member, and one that would skip or cancel an earlier build. A job that its step would retry can't be told to have ended.
- **The deep pages' own rate limit** is counted, since a page gives its number. The 400 for a page that is too deep isn't answered: no page says where that begins.
- **A build's `message` became nullable in the description**, marked believed.

**Measured**, on this machine while others used it: a page of 100 builds of ten jobs, out of a thousand such builds, is 2 MB and takes 55 to 100 ms, first page or last, filtered or not. Without jobs, 8 to 13 ms; without the pipeline too, 5 to 9 ms; one build, about 1 ms. Some 70% of the whole page is the check of the body against the description, done once a build. Loading the seed of those builds, 31,000 events, takes 2 to 3 s. `BenchmarkListBuilds` and `BenchmarkLoadBuilds` repeat it.

**For later cards**

- K6: `Domain.reported` is where an agent becomes the actor in place of the harness. An upload adds steps to `builds.rules`, which `jobs.New` reads, and rows to `jobs`: a job's `number` is both the place an event names and the order it is listed in, and an upload "goes in after the step that uploaded it", so the two have to come apart. "All steps depend on the step that uploads them" isn't in the function. A missing dependency already waits for what could upload it. A taken job is shown without `agent`.
- K8: the function has `Unblocked`, tested, and no event gives it. It has no cancelled job, timed-out or expired one: whether a soft failure covers them, and that a cancellation stops what `continue_on_failure` and `allow_dependency_failure` would let by, are still to be written. `max_lifetime_at` is shown and nothing ends a build at it. `timeout_in_minutes` and the pipeline's two timeouts do nothing yet, and may be up to 2,147,483,647 minutes, which a `time.Duration` can't hold. `JobFinished.retry` finds the rule that matches, and its refusal is what to replace.
- K9: a build's `finished_at` is set when it blocks, as `build.finished` is sent then.
- Slice 2: `pipedomain.MatchBranch` reads a filter of branches, for a step's `branches` too. The function takes each step's rules as data (`jobs.Step`), so `if`, `branches`, a group and a matrix are for whoever makes that list.

**Least sure**: what a build is when something failed beside an open block, and when a missing dependency fails it (K38); that a blocked build is found by `state=blocked` alone (K36); the five counts of a pipeline (K34).

`mise run verify` exit 0, `mise run gen:check` exit 0, `mise run contracts` 214 of 214. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: pages of `buildkite.com/docs` only, two of its diagrams among them.

### After the review

An outside model, written from the pages before the code was read, agreed with the function over 150,000 random plans and 544,000 moments. Fixed around it, each with a test that failed before:

- **A build keeps the cluster it was planned in**: a paused queue was looked up in the pipeline's present one.
- **The 422 with a `code` comes before the twin's own refusals**, over REST and of an event, and after Buildkite's others.
- **The time filters are read in one order**, so several bad ones always give the same answer. No other map's order reaches an answer in `internal/buildkite`.
- **A query that can't be read, and a parameter no page has for the operation, are a 501 by name**, for every operation served. Both listed every build. No page says what Buildkite does (K39). The names come from the description, in the route table.
- **A part of a second in a time filter counts.**
- **An event has to say which job.** It was job 0; the other names were refused already.

Labels corrected in the doc: an input past a wait, `allow_dependency_failure` with no `depends_on`, and what speaks against K38.

After these, `mise run verify` and `mise run gen:check` exit 0, and the fidelity total is the same.
