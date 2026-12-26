# 322: Buildkite: unblocking, retries and time

Depends on: 316

## Goal and scope

`job_unblocked` with fields as meta-data, `job_retried` by hand and by rule, rebuild, retry of failed jobs, `job_canceled`. The deadlines: a step's timeout, a scheduled job's expiry, the build's lifetime.

## Context

Card K8 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] A job nobody takes expires when the clock passes 30 days and not before.
- [ ] A timed-out job fails its build.
- [ ] A retried job's build leaves `failed` and comes back.
- [ ] Nothing is accepted after the lifetime.

From the review of builds (card 307): a retry moves a finished wait back (`scheduled waiting finished`) and clears its `finished_at`, which history mustn't.

- [ ] Unblocking the first of two blocks in a row goes from `blocked` to `blocked`, so the kept state doesn't change and `finished_at` stays the first block's.

From the review of agents and uploads (card 316): a retry is a row of `jobs` with its step's `place` and `rule` and a number of its own, and the function takes the latest row of a place. An upload with `replace` deletes the row of a job that is pending. If that is a retry, `readJobs` would then take the earlier, failed attempt for the step's, where the domain (`StepsUploaded.kept`) has dropped the step. The two have to say the same. Which is right isn't documented: that the step is gone, with its earlier attempts left as history, needs a mark on their rows.

- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
