# 374: Which statuses a job's deployment has

Depends on: 373

## Goal

Before a job's `environment:` is built, know which statuses its deployment gets: the one question the design left (DP17).

## Context

The main session asked for the slices of `tasks/backlog/job-environment-cards.md` to be built, an unprotected environment first. That slice makes a deployment and its statuses for every such job, so what GitHub makes has to be known first. A second anonymous look at public repositories, as card 373's.

## In scope

Reading more deployments of jobs, by the protection their environment has. The design and the build order corrected by what is found.

## Out of scope

Building it.

## Done when

- [x] docs/public-ci.md and the design say what was seen.
- [x] The build order says what can be built on it, and what waits.

## Outcome

**The unprotected slice can't be built faithfully yet, and wasn't.** A job whose environment has a protection has the statuses the design expected (`waiting`, `queued`, `in_progress`, its end). One whose environment has none has a single status and no history: its end, or `inactive` alone once a later deployment to the same environment has ended, eight deployments in two repositories, none with a `success` or an `in_progress` beside it. Either the status is replaced as it changes, or the history is removed when the deployment is made inactive; the two put different events in the log, and nothing seen tells them apart. A reviewed job's `waiting` comes twice in one second, which isn't understood either.

- The design's table of statuses, DP17, and [docs/public-ci.md](../../docs/public-ci.md#deployments-and-environments) say this.
- The build order in `tasks/backlog/job-environment-cards.md` now starts with a capture, and builds the protected path first.
- No code changed: the Actions engine is as main has it.

**For the owner**: whether to build the protected path now on what was observed of other people's runs (one repository each for reviewers and for a branch policy), with the unprotected one refused by name, or to wait for the capture. I stopped at the question: a wrong history in every log that has a deploy job seemed worse than a named refusal.
