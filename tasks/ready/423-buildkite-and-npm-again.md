# 423: Buildkite takes its old time, and npm reads as its rules do

Depends on: none

Branch: `follow-ups`.

## Goal

Buildkite's writes stop reading a whole build for one report, and npm's and Buildkite's reads are plain functions of `statedb.DB`.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- A build's jobs and plan are kept between writes (`KeptBy`), with a test that compares what is kept with the rows.
- The runner rules rank agents in SQL, and `runners.Next` asks `could` of the soonest line alone.
- `statedb.Found`, a check that gives its change what it found, for all of Buildkite's types that find the same rows again, or not at all.
- npm's reads as functions of a `DB`; Buildkite's four readers alike, if that is less.
- The leftovers of the old read packages, and what `BenchmarkLargeBuild` divides by.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [ ] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.
