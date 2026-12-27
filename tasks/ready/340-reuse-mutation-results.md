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

- [ ] The kept results are compared with a fresh run for at least two targets: equal, mutant by mutant.
- [ ] A change to a rule or to a test of it runs again every mutant it could decide, held by a test.
- [ ] An estimate of the next whole run, first and second, with how it was reached; a flag that keeps nothing.
- [ ] `mise run verify` passes. The Outcome says what the main session should run, and how it knows the scores can be trusted.
