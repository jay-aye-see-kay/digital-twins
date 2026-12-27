# 339: Tests that passed on this code aren't run again

Depends on: none

## Goal

`mise run verify` of code whose tests have passed, in any worktree on the machine, takes minutes less: only what a change can touch runs again.

## Context

Measured on 2026-12-27 with five agents at work on 8 cores (load average 30 to 40): most of the CPU is test binaries running, a few percent is compiling. A card's branch is verified in its own worktree, and the same code again when it lands on main. Go's test cache should give the second for nothing, but a worktree's path is in its binaries and perhaps in what the cache asks. What is known of the suite's time: [test time](../backlog/test-time-after-webhooks.md), [294](../done/294-shared-test-databases.md) and finding 13 of [the tech health review](../ideas/tech-health-2026-12-27.md).

## In scope

- What of `verify` and `check` is cached today, within one worktree and across two at the same commit, and why each package that isn't isn't (`GODEBUG=gocachetest=1`, `gocachehash=1`): paths in binaries (`-trimpath`), environment, files read outside the module or with new times, `-count`.
- Making it so where it is right. A result may be reused only if everything the test read is in its key: a test that reads a file, a program (`git`, `gh`, `npm`) or a variable the cache doesn't see is found, and named.
- Lint and the generators' checks, by the same question.
- Then the suite itself, by profile: the longest packages, and tests that say what another says. The same for GitHub's machines (`gate.yml`, `release.yml`), whose cache begins empty.

## Out of scope

- Fewer assertions, fewer seeds, or a cell skipped that verify compares today, unless the Outcome shows what else catches it. The mutation run (card [340](340-reuse-mutation-results.md)).

## Done when

- [ ] A table: CPU seconds and wall time of `check` and `verify`, first run and second, in the same worktree and in a second one at the same commit, before and after.
- [ ] A change to a file a test reads (a recording, a spec, a script, a story) makes that test run again in both worktrees, held by a test or a script.
- [ ] A way to run everything afresh, which the release gate uses.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
