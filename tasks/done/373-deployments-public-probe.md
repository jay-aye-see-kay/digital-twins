# 373: What public repositories show of deployments

Depends on: 372

## Goal

The open questions of deployments and environments that an anonymous read of public repositories can answer are answered, and the twin does what was seen.

## Context

Cards 370 to 372 were written from the specs and the docs alone. As [public-ci](../../docs/public-ci.md) did for Actions, a few anonymous `GET`s of public repositories that deploy show what GitHub sends. It is observed, never captured.

## In scope

- A probe by hand of a few repositories' deployments, statuses, environments and a run's reviews.
- What it corrects in the twin, and in the doc's labels and open questions.

## Out of scope

Files of the probe (none was kept), and building a job's environment.

## Done when

- [x] docs/public-ci.md says what was seen, and of what.
- [x] The twin does what was seen where it did otherwise.
- [x] `mise run verify` passes.

## Outcome

Fifteen anonymous requests, of `cli/cli`, `github/docs`, `vercel/next.js`, `withastro/docs` and `actions/runner-images`, on 2026-12-28. What they showed is a table in [docs/public-ci.md](../../docs/public-ci.md#deployments-and-environments); no file was kept, which that section says.

- **Corrected in the twin**: `repos/get-all-environments` lists by name, not by when each was made; a `required_reviewers` rule's keys are in GitHub's order.
- **Confirmed** (believed until now): deployments and statuses newest first, a status moving its deployment's `updated_at`, an unprotected environment's `[]` and `null`, and the node ID prefixes `DE_`, `EN_` and `GA_`.
- **For the design of a job's environment**: its deployment is made with the job, by who triggered the run (a bot too), `performed_via_github_app` GitHub Actions, never production; its statuses are `waiting`, `queued`, `in_progress` and its end, each with the job's page as `log_url`; a run's reviews may be an App's. The design and DP17 say so now.
- **Found and not built**: `can_admins_bypass`, which GitHub sends and the pinned description hasn't (`tasks/backlog/environment-admin-bypass.md`).
- **Still open**: whether a job whose environment has no protection gets `waiting` (the one seen had `waiting` and `queued` in one second, and its environment's rules weren't read), and what a job whose ref may not deploy says.

The card doesn't change what the agreement suite selects.
