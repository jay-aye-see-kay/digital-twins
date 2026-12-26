# 333: The GitHub twin at a real repository's size

Depends on: none

## Goal

A push, a check report, a commit's status and a start cost about the same in a world of 50,000 events and 1,000 commits as in the base world.

## Context

Findings 1, 2, 13 and 15 of [the tech health review](../ideas/tech-health-2026-12-27.md), measured there: a push goes from 3 ms to 50 ms, a commit's status from 2 to 60, a seed of 51,000 events takes a minute to start where Buildkite's twin takes 6 seconds. Analytics over a year of runs is a main use.

## In scope

- A benchmark first: a world of thousands of runs, jobs, commits and open pull requests, made cheaply by the story builder (whose lookup of a ref replays the log: finding 15), with the times of a push, a report, the reads that matter and a start. It stays, small enough for the suite, large when asked.
- Each push and read reloading a repository's git store from SQLite: keep a store and apply to it, dropped where a rollback, a rebuild or an image would leave it wrong.
- The gate recomputed for every open pull request on every check event: only those the commit touches. Reviews likewise where the profile says so.
- The start from a seed, by the profile: whatever of it is work done again.

## Out of scope

- Any answer changing. Skipping systems by event type in a way that a new type passes silently: if one is skipped, a test compares with not skipping.

## Done when

- [ ] The benchmark's table before and after, for 5,000 and 50,000 events, is in the Outcome; what still grows is named with its cause.
- [ ] What is kept in memory equals what a fresh load gives, after each event of random worlds, refused writes, rebuilds, reused test databases and loads.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording moved, no assertion changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
