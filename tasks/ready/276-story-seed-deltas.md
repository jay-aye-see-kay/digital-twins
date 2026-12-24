# 276: Story seeds as deltas over the base world

Depends on: none

Each boundary story's seed (`internal/world/stories/*.jsonl`) is the whole base world followed by the story's own events: nearly all of `backfill.jsonl`'s lines are `base.jsonl`'s. So every change to the base world (each domain card adds people, repositories or settings) rewrites every story file, which makes the diffs noisy and every card that touches the base world conflict with every other one on each generated file.

Store a story as its delta: the events after the base world, with a header naming the base it extends (`{"extends":"base"}` or the base's line count and a hash, so a stale delta fails loudly). The loader (`world.Story`, the seed flag of `github-twin`, the agreement and fidelity harnesses) concatenates. Sequence numbers in the delta continue the base's, or are left out (the log assigns them; `seq` is optional on input). A JSONL consumer that loads one story file by itself is the one thing this breaks; check `docs/base-world.md`'s promise first, and keep a `go run ./internal/world/gen -full` for anyone who needs the flat file.

## Done when

- [ ] A change to the base world rewrites `base.jsonl` and no story file.
- [ ] A delta whose base has changed under it fails loudly, by name.
- [ ] Every loader (`world.Story`, the binary's seed flag, the agreement and fidelity harnesses, the published seeds) loads a story to the same log, byte for byte, as before.
- [ ] [Base world](../../docs/base-world.md) says how a story file is read, and the next upgrade note has a line if a published file's format changed.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
