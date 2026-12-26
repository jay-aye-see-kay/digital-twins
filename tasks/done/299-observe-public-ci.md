# 299: What public repositories show of CI

Depends on: none

## Goal

The open questions of both CI designs that public data can answer are answered from it, so that less is built on belief.

## Context

The owner agreed on 2026-12-26 to evidence from public repositories. The questions are A*n* in [Actions](../../docs/actions.md#open-questions) and K*n* in [Buildkite](../../docs/buildkite.md#open-questions). Attempts of a run and their check suites (A1) and how a run's conclusion follows from its jobs' (A2) matter most, then what Buildkite's statuses and check runs look like on GitHub (K10).

## In scope

- A plan first: each question, the requests that would answer it, and what each answer would mean. Then the requests, kept as evidence with the repository's own redaction and conventions for captures, and labelled as observed on a public repository, not captured in the lab.
- `GET` requests to `api.github.com`, with no credential of any kind, at most 60 in all and within the anonymous rate limit, stopping at the first sign of being limited. Public repositories only, and nothing about a person kept beyond what the question needs.
- The answers in both designs' open questions, with the evidence named; what stays open says what it would take.

## Out of scope

- Any write, any account or token, `ghcr.io`, npm's registry, Buildkite's API. Changing the twin: what an answer changes goes in the Outcome, for the cards that build it.

## Done when

- [x] Each question is answered from evidence, or says why public data can't.
- [x] The evidence passes the repository's checks for captures and secrets, and isn't counted by fidelity as a recording of the lab.
- [x] `mise run verify` passes; `mise run fidelity`'s total is unmoved.

## Outcome

- **The evidence**: `captures/20261226T113921Z-public-ci`, 56 anonymous `GET`s of public repositories, by a new `scripts/capture/public.sh`, reduced by `public.jq` so that no person is named. Tests check the script (people taken out, no credential, its stops) and the files (anonymous, `GET`, 60 at most, no secret or person, no recording made). [What public repositories show](../../docs/public-ci.md) has the plan, what was seen by file, and how far to trust it.
- **The answers** are in both designs' open questions, with two new labels: O, observed, and P, a page read.
- **It stopped at request 56**, GitHub's 403 for the anonymous limit. The answer before it said 4 were left, so something else behind the address had used them. The main session kept the other 4 unspent, so two questions stay open that two requests each might answer: a queued job (A8, and when a run reads `queued`), and a cancelled Buildkite build (K10).
- Two more of the 56 were GitHub's 502s, for one page of a run's jobs.

**What changes for later cards**

- 296 and the re-run card: a re-run copies the jobs it doesn't run, with new IDs (A3). The suite and the run keep theirs (A1).
- 296: a run that has started can read `queued` again, so the table of statuses in `actions.md` is wrong there. The rule that replaces it isn't known. I left the table to 296, which rewrites that section, and said so above the questions.
- 296: a run's suite reads as the run, so C1's `cancelled` before `failure` isn't for Actions' suites.
- Cancelling: jobs still waiting become `cancelled` or `skipped`, by a rule not known. Approving a fork's run: attempt 1 is `action_required`, and the approved run attempt 2.
- 298: `schema.graphql` may be copied, under MIT with its notice (K8). A job's UUID has a time in front and version 4 (K2).
- The link: the statuses' words, links and author are known (K10). No check run by Buildkite was seen.

**Not answered by public data**: A4, A5, A7, A12, A16, K1, K13 and K16 need a write, a webhook or an account. A2's `continue_on_error` rests on a page, and a lone `timed_out` or `cancelled` job on nothing.

No existing assertion was changed, nor the twin, nor what the agreement suite selects.

`mise run verify` passes; the replay reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`, as before the card.
