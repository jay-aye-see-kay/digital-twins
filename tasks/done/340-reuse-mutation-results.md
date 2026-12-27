# 340: A mutation run that only does what changed

Depends on: 339

## Goal

The mutation gate takes a fraction of its 104 minutes after a night's work, and gives the scores the whole run would.

## Context

The run of 2026-12-26, after card 293, took 104 minutes on 8 cores and moved no score. It has to be alone on the machine, so nothing else is done meanwhile. [Tools and shipping](../../docs/tools-and-shipping.md) says how it works; only the main session runs it.

## In scope

- Where the time goes, from the logs of that run and from one small package run alone with a fake or shortened list, never the whole.
- A mutant's result kept by what decides it: the mutated file, the test binary it is run against, the seeds and the tool's version. The same key gives the same result without running.
- The tests most likely to kill a mutant first; a survivor's cost bounded; mutants of code that no test of the set reaches known without a run.
- The new twins' packages: whether the gate covers Buildkite's domain and `internal/engine`, what it would cost, and a proposal.

## Done when

- [x] The kept results are compared with a fresh run for at least two targets: equal, mutant by mutant.
- [x] A change to a rule or to a test of it runs again every mutant it could decide, held by a test.
- [x] An estimate of the next whole run, first and second, with how it was reached; a flag that keeps nothing.
- [x] `mise run verify` passes. The Outcome says what the main session should run, and how it knows the scores can be trusted.

## Outcome

A run after a night's work should take about 12 minutes on the 8-core machine alone, against 104, and one where nothing it depends on changed takes well under a minute. The whole run was not run here, so both are estimates (below). What the gate promises, what is left out and why that is sound: [agreement meters](../../docs/mutation.md#what-it-promises-and-what-isnt-run).

### Where the time went

34 targets (33 mutants and the twin as it is), each on all 13 packages, one target at a time, about 180 s each. Of a package's requests two thirds were cells that only the exhaustive matrix compares, most of them after a step that had changed nothing they read. And 24 of the 33 mutants fail in `org` or `teams`, done in 25 and 85 s, while three shards went on to 180.

### What was built

| What | Effect, CPU seconds (user) |
| --- | --- |
| A cell only the exhaustive matrix compares keeps its outcome while its read traces hold; 1 in 32 runs anyway | one target on everything, 1,734 to 648 (the 1,734 has the next two rows already) |
| The suite's twins start from an image of the base world (`verify` and `check` too) | with the next row, `internal/github/agreement` 65 to 36 |
| Garbage collected late, as `scripts/suite` does | `shards/reviews` 42 to 35 |
| A mutant runs on the one shard that settles it (`shard` in `mutants.go`), for 29 of 33 | 11 to 45, not 648 |
| A package isn't run again on the same binary, environment and files | two mutants again: 1 s |
| Packages of all mutants share one queue, half the cores at a time, the longest first when known | not measured: `-j 1` only |

The key is card 339's, moved to `scripts/suite/testkey` for both commands.

### Kept against fresh

Compared cell by cell (test, step, entity, viewer, subject, variant, size, tiers, requests, failed), and by the failed tests outside the cells:

- **`adv-rest-private-filter-archived`**, all 13 packages, against `-whole`: 634,518 cells, 16 of them failed, the same.
- **`gql-archived-false`**, the five packages `org`, `social`, `stars`, `teams` and `issues`: 258,492 cells, 508 failed, the same. Its scores from `teams` alone are those of `-whole`.
- **The unmutated twin**, `reviews` and `issues`: the same.

The comparison found one bug, fixed since: a new test of `internal/github/agreement` failed under `-whole`, which would have failed the baseline. That package was run again with the fix, on the twin and on the first mutant, and passes.

`TestReuse` in `scripts/mutants` holds that a change to a rule, or to a test of it, runs again every mutant it could decide, and nothing else.

### What changed in what the gate promises

- The four rules, and the K columns and rates of `scores.txt`, mean what they did.
- **`scores.txt` says less about where**: for the 29 mutants with a shard, its failing cells and notes are of that shard, and the new `ran` column says so. Expect most of those lines to change tonight, and the K columns not to.
- **A mutant with a shard no longer shows that another shard, or a test outside the matrix, stopped catching it.** `-whole` does.
- **The exhaustive tier leans on read traces**, as `check` does. If a mutant made a trace unsound only for a cell no tier runs, the canary has a chance in 32 for each such cell, and `-whole` sees it. `verify`'s cells are all run and cross-checked as before.
- `-score` is gone: a run with everything kept does it. `-only` no longer writes `scores.txt`, which could be made from results of different code.

This card changes what the exhaustive matrix runs. It changes nothing in what `check` and `verify` select, sample or skip.

### What the main session should run

    MUTANTS_I_AM_MAIN=1 mise run mutants

It can trust the scores if the command exits 0 and the diff of `scores.txt` changes no K. For one check of the whole thing, `-- -whole` on a night with two hours to spare: its K columns must be the same.

**The estimate.** One target on everything is 648 CPU seconds and was 1,734 the old way, both on the same loaded machine: 0.37 of it. The old way took 183 s alone on 8 cores, so about 70 s now; five targets need everything: 6 minutes. The 29 others are about 800 CPU seconds: 1.5 minutes. Compiling 33 mutants, two at a time: 3 to 4. That is 11 to 12 minutes; 10 to 18 is likely. A mutant that its shard no longer settles runs on the rest, and adds a little over a minute. A second run with nothing changed only asks Go what the binaries are made of: under a minute. A change to GitHub's twin changes every binary, and so is a first run.

### The other twins' packages

`internal/engine` is in every shard's binary, so the gate can cover it at the usual cost; Buildkite's twin has no agreement suite, so there is nothing for the gate to ask of it. The costs and a proposal are in [mutants of the other twins](../backlog/mutants-of-the-other-twins.md).

### Not done

- Mutants of code that a package never runs still run there: worth about two minutes by reading the code, in the same backlog note.
- A trimmed Go cache for mutants: [why not](../../docs/mutation.md#running-it). A first run adds about 2 to 3 GB to the shared one.

### Least sure of

- The estimate, for what it says of several packages at once: only `-j 1` was measured.
- The shards named in `mutants.go` come from the run of 2026-12-26. Four mutants, of four shards, were tried on today's code, and each was settled. One that is wrong costs time, not truth.
