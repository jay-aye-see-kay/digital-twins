# 323: Buildkite: webhooks

Depends on: 301, 316

## Goal and scope

A webhook notification service as an event, with its events, pipelines and branches. `ping`, the four build events and the four job events, with the token or the signature header.

## Context

Card K9 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A build of two jobs with a block between sends each event once, in the log's order.
- [x] A signature verifies as the documentation's example does.
- [x] A delivery that fails is recorded and not sent again.

From the review of the outbox (card 301): its `show` hides the token header, which is the raw secret.

- [x] The answer timeout needs a value and a label.
- [x] `Owes` reads the projection inside `Projection.Pinned`.

From the review of builds (card 307): two blocks in a row show no change of `state` to send from, and `blocked_state` can change while `state` doesn't, so comparing `state` isn't enough for once each.

- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A backend can be told of its builds.** A webhook notification service is made by an event or over the seven operations of REST's notification services API, which the design hadn't named, and hears `ping`, builds, jobs and agents, once each and in the log's order, with REST's own objects in the bodies and a token or a signature. The rules, and how sure each is: [webhooks](../../docs/buildkite.md#webhooks). Nothing is captured.

**The first condition isn't ticked, as nothing on this branch opens a block**: that is card 322's `job_unblocked`. `TestConsumerHearsItsBuilds` and `TestTwoBlocksInARow` go as far as the block, say so in their log, and go on by themselves once the event is there. With 322's commit merged in a scratch worktree they pass to the end (below).

**The other conditions, by test**

- `TestSignature` checks one as the page's Ruby does, line by line, and refuses another body and another time. The page has no worked numbers to check against: its example signature isn't hex.
- `TestFailures`: a 500 and a refused connection are recorded once and never sent again, and the saved log shows the same and calls nobody. `TestTimeout`: ten seconds on a wall clock, on timers that the test moves.
- `TestConsumerHearsTheBinary` builds the command and runs it as a process, on a wall clock with the example world, with a small receiver that uses the API before it answers.
- `Owes` reads inside `Projection.Pinned`; `TestASavedLogLoads` has webhooks in its random runs.
- No saved log or seed of v0.0.8 is affected: it had no Buildkite.

**Decisions**

- **What is told comes from what changed, not from the event's type.** The derivation notes each build it works out and each job whose state is another (`state_changes`, emptied each tick), and one function, `tellings`, says what that is told as. So a retry, a timeout or an expiry needs no rule here.
- **Where no page says, it is withheld and listed** (K61, K62, K65, K66), except for two that a consumer would miss: `build.finished` again at a second block (K60), and `job.finished` of a job that never ran (K63).
- **A signature is made as the webhook is sent**, as the page says what its timestamp is. The outbox froze headers when a call was caused, so the engine gained `Call.Stamp`. On a simulated clock the time is the twin's.
- **Ten seconds to answer in** is the twin's choice, GitHub's number. No page of Buildkite's has one.
- **A build in a webhook lacks its `pipeline`** (K67): the page excepts only the jobs, but shows a pipeline beside it. What isn't there can't mislead a consumer that would find it missing on Buildkite.
- **No secret of a pipeline's in a body**: `provider.webhook_url` is empty, as REST has it for whoever may not write.
- **`build_states` narrow nothing** (K64). The page's words could be read so that its own example hears only of failed builds.
- **A webhook without a token or without events is a 501.** Buildkite probably makes a token; no page says so.
- **No webhook in the example world**: one that pointed nowhere would be refused connections in every image.

**Assertions changed**: `TestToyOutbox`'s chime is signed at its sending, and what times it has is new; the story `everyEvent` of the twin's tests leaves out event types that can't be scheduled, as the attempt's can't; `TestBadBodies` wants a 422 for an unknown field from the two operations whose page has one; the comparison with the pages reads a required field from a row that begins "Required." and two sections that others refer to. The fixture of the server's tests gives every twin its webhooks.

**Measured**, on this machine while others used it: a webhook of a job costs some 0.6 ms to derive, so loading a seed of a thousand builds takes 22 s with one webhook that hears all of it, and 3 s with none (`BenchmarkLoadWebhooks`). Noting changes costs a load without webhooks a few per cent, within the noise here.

**For later cards**

- **Merging with 322**: both change `derive.go` (the notes of changes and `finishes` go side by side; `b.was` needs `string()`), `TestBadBodies`, `savedlog_test.go` and generated files. A retried job's `retry_source` has `retried_by` in a webhook and not in REST, so the body needs `buildproj.Job.Source.By`. All of it is done and passes on the branch `trial/322-323`, with two tests more (retries, timeouts, the lifetime).
- 321: `cmd/buildkite-twin` now has GitHub's `origin` and `keepDelivering` nearly word for word, and listens before it makes the twin.
- K7, runner rules: their events are told of like any other. K10: a webhook over REST is there for it.
- Fault rules for webhooks aren't there: on a step clock a timeout can't be had. The effects are in the engine; the rules' domain is GitHub's.
- The link to GitHub posts through the same outbox: `Rules` would then owe two kinds of call.

**Least sure**: which jobs send `job.finished` (K62, K63); that `build` lacks `pipeline` (K67); that `ping` has to be asked for (K65); that nothing is tried again (K7).

`mise run verify` exit 0, `mise run gen:check` exit 0, `mise run contracts` 227 of 227. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on the server, the twin, the engine and the command. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: pages of `buildkite.com/docs` only.
