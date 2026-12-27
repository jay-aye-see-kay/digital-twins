# Mutants of the engine and of Buildkite's twin

From card 340. The [mutation gate](../../docs/mutation.md) asks whether the agreement suite still catches what it did after `check` skips more. It covers GitHub's REST and GraphQL renderings and the projection under them.

- **`internal/engine` is in every shard's binary**, so a mutant of it can be listed today, and costs what another does: about 45 CPU seconds if a shard settles it, about ten minutes of CPU if none does. None is listed. What agreement could catch of it is little: both APIs stand on the same engine, so a bug there is mostly wrong on both sides alike (`gapSharedCode`). Worth listing are the ones that break read traces, on which `check`'s skipping rests: a clock read that isn't recorded, a budget that is.
- **Buildkite's twin has no agreement suite**, and nothing of it is skipped by a rule that could go wrong: its 20 test packages (about 95 seconds of tests, half of them `rest/docpages`) all run whenever its code changes. So the gate's question doesn't arise there, and to add it to this gate would measure nothing.

What could be asked of both is the ordinary question: do the tests fail on a realistic bug? A proposal, as a list and a command of its own, on `scripts/suite/testkey` as the gate is:

- 10 to 15 mutants of each, from bugs that their cards fixed.
- Each runs on the packages that import the mutated one, the cheapest first, until one fails. For Buildkite at most 95 seconds of tests a mutant; for the engine its own packages and `internal/twin` first (50 seconds), and `internal/server` (125) last.
- About 15 to 25 minutes of CPU for all of them, so 3 or 4 on 8 cores, and nothing while neither has changed.
- It says which mutants no test catches. That is a finding to look at, not a gate, until the list is settled.

## Left from card 340

- **A mutant of code that a package never runs** has the unmutated twin's results there. Go's coverage of the unmutated run would say so, by block. Only mutants that run on everything would gain: `rest-needs-push-readers` and `adv-rest-private-filter-archived` might skip most shards, the two in shared projection code none. By that reading of the code it is two minutes of a whole run, and the unmutated twin would have to be built with coverage. Not measured.
- **`verify`'s cells are most of what is left** of a package that runs in full: they are all asked again, as whether the cross-check fails on a mutant is part of what is scored.
