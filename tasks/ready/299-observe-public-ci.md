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

- [ ] Each question is answered from evidence, or says why public data can't.
- [ ] The evidence passes the repository's checks for captures and secrets, and isn't counted by fidelity as a recording of the lab.
- [ ] `mise run verify` passes; `mise run fidelity`'s total is unmoved.
