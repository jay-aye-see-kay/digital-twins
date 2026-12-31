# Agreement suite scaling

> Decided 2026-12-03: how the agreement suite stays fast as domains are added without losing what it catches. Each reduction in what runs is paired with something that fails if the reduction goes wrong.

## Why

Four investigations after card 055 measured the suite. Their prototypes are on the local branches `inv-measure`, `inv-cache`, `inv-deps` and `inv-sampling`, which will never be merged.

- **Growth is quadratic.** Every change step re-checks every entity of every domain.
  - Today a full run is 233k requests and `-short` is 108k. A model fitted to those counts within 2% projects ×1.7 with issues added, ×4.7 at about five domains, and ×33 at about ten domains plus writes.
  - 95–96% of change-step requests return byte-identical responses to the previous state.
  - 24% of all requests repeat one already made in the same state.
- **Coverage was never 100%.** 30 realistic mutants (injected bugs) were run against the suite.
  - The exhaustive matrix kills 24.
  - The other six are design gaps no amount of testing finds: the state's code both APIs share, declared differences that are too broad, no persona with maintain or triage, and `Link rel="last"` not compared.
  - The `-short` sample kills 22.6 on average over seeds. Card 055's rule "the owner sees all a change can show" is false: alice's private fork is invisible to the owner. Adding each step's actors to the sample kills all 24 at every seed.
- **Go's test cache can't skip the suite.** A test result is keyed on the test binary, and agreement links 33 of 41 packages. Every change to the twin's Go code re-ran it (26 of the last 40 commits). Splitting it into packages pays as process parallelism, not cache hits. Per-domain servers would have saved a re-run in 2 of those 26 commits.
- **Separate processes get round the locks.** Inside one process, modernc's allocator lock and gqlgen's field gate cap parallelism at about 6 Ps. Separate processes avoid both: 9 processes of 2 Ps ran 3–4× faster than one.

## Decisions

1. **Measure detection, not size.** A mutation harness with a list of realistic mutants is a permanent meter. The gate is: `check` kills every mutant `verify` kills (card 057).
2. **Waste goes first, losing no coverage** (card 058):
   - a memo of identical requests within a state;
   - no full re-check at a clock moment where nothing becomes visible;
   - a stable test-cache key.
3. **Shard across processes** (card 059): eight shard packages of 2 Ps each, dealt by measured cost, with entities that share requests in one shard so the memo keeps its hits ([api-agreement.md](api-agreement.md)).
4. **After the changes, `check` compares one state** (card 422): the last, which has every change in it, where `verify` compares the state after each. Every mutant that fails a cell after a change fails one in the last state too, so `check` kills what `verify` does. What shows only in a state between is `verify`'s to find.
5. **Close the gaps no matrix reaches** (card 061):
   - declared differences conditioned on the viewer;
   - maintain and triage personas;
   - `rel="last"` compared;
   - the state's tests for shared code.
6. **The rest of `check`** (card 062): the other packages a typical change re-runs, about 120–150 s of package time.

## Not doing

- Caching keyed on the files a test opens or the files its coverage touched: unsound, since a hit can hide a failure.
- Per-domain servers, for now: revisit once three or more domains exist.
- Pairwise selection in `check`: covering every viewer at every step costs what `verify` costs. Pairwise in `verify` and an exploration tier with a rotating seed are backlog ideas.
