# Agreement explore tier

From [agreement scaling](../../docs/agreement-scaling.md). Two things that could be added:

- **Pairwise in `verify`.** After a change, `verify` compares only the first variant in pages of 100, so a bug that needs a variant and a step together survives it. The mutant `adv-rest-private-filter-archived` (branch `inv-sampling`) shows this: only the exhaustive matrix kills it. A seeded covering array over viewer × step × variant × page size cost about 14% more than `verify` in the prototype, and caught that mutant at 25% of seeds.
- **An explore tier.** The exhaustive matrix with a rotating, printed seed, plus `mise run mutants`, run occasionally, or nightly once there is CI. It reports whether the mutation score fell.
