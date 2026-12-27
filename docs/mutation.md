# Agreement meters: mutation gate and request counter

> How the agreement suite's power and cost are measured: a mutation harness that scores which tier (`check`, `verify`, the exhaustive matrix) catches each of a list of realistic bugs, the gate on those scores, and the request counter.

The [agreement tests](api-agreement.md) don't run everything everywhere. After a change step, `verify` compares only each entity's first variant in pages of 100, and `check` (`-short`) compares those cells but the ones whose [read traces](api-agreement.md#read-traces) still hold. [Agreement scaling](agreement-scaling.md) cuts more over time. Each cut is paired with a meter that fails if the cut loses what the suite catches. This is that meter.

## How it works

```mermaid
flowchart LR
  m[mutant: old → new in one file] --> o[go test -overlay]
  o --> k{run before on the same code?}
  k -- no --> x[its shard, or every package, over the exhaustive matrix]
  k -- yes --> c
  x --> c[every cell, passed or failed]
  x --> f[failures outside the matrix]
  b[baseline: no mutation] --> s[the cost of each cell]
  c --> sc{score each tier offline}
  f --> sc
  s --> sc
  sc --> t[table, scores.txt, gate]
```

- **A mutant** is one deliberate bug, an exact text replacement in one file of the twin (`scripts/mutants/mutants.go`). It is built with `go test -overlay`, so the tree is never edited and mutants run side by side.
- **The exhaustive matrix.** With `-agreement.exhaustive` the change tests compare every variant in every page size after every step, which no tier does, a `thenOnly` step's included (no tier compares the world after one; its cells are recorded as not `verify`'s). A run is of a package of the suite: its whole-suite checks, or one [shard](api-agreement.md). With `-agreement.cells=DIR` each comparison of one viewer and one subject (a **cell**) runs in a subtest of its own and is written as a JSON line to its package's file, `DIR/<package>.jsonl` (the shard's name, or `agreement`): its test, step, entity, viewer kind, subject, variant, page size, requests (what it asked for, whether the server or the [memo](api-agreement.md) answered, so the count doesn't depend on which cells ran first), whether `verify` compares it, whether it failed, and, after a change, how `check` stands with it: whether it skips it because its read traces held (`Skip`), how many of its reads it answers from the cell's record (`Carried`), and whether the cell failed only the cross-check of such a read (`Missed`). The format is `Record` in [`cellfile`](../internal/github/agreement/cellfile/cellfile.go), a package of its own so the harness doesn't link the suite. A package that wrote no file didn't build.
- **The baseline** is the same run with no mutation. It must pass: every cell, every test, every cross-check. Its cells give each tier's cost.
- **Scoring is offline.** A comparison only reads, so a cell's outcome doesn't depend on which other cells run. A tier kills a mutant if its selection holds a failed cell, or if the mutant fails something every tier runs: a step's own `then` checks, another test (`TestBumpRulesThroughTheAPIs`, `TestRESTVersionsAgree`, ...), or a base-world verdict (a stale declared difference, an unmapped REST key). Those show in `go test`'s output as failed tests that aren't a cell. The selections:
  - **exhaustive:** every cell;
  - **verify:** the cells `verify` compares (the whole base world, then the first variant in pages of 100 at every step, as every viewer);
  - **check at seed s:** `verify`'s cells, but after each step not those it skips (`Skip`) unless the canary picks them at seed s (`cellfile.Canary`, a hash of the seed and the cell), nor those that failed only in a read it answers from the record (`Missed`).

Every tier keeps each cell's record as `check` keeps it (replaced when `check` runs the cell, carried on when it skips it), so the `Skip` a mutant's exhaustive run records is the decision `check` would make on that mutant, from the traces that mutant's code records. A mutant changes code, not inputs: the request path stays a deterministic function of its rows and conditions, so a cell `check` skips answers as its record does, and a mutant's failure in a skipped cell is a failure where `check` last ran it, or the cross-check's. That is why `check` can only miss what `verify` kills through the cross-check, which is what `Missed` and a skipped cell's failure score as `verify`'s alone.

The scores are of `check` at the shipped seed (`-agreement.seed`'s default, the one `mise run check` uses) and `check`'s kill rate over seeds 1 to N (200 by default): how likely a different seed's canary would have been to catch it.

## What it promises, and what isn't run

The gate says four things, and its scores are what they rest on: `check` kills every mutant that `verify` does; no known gap is killed by any cell; every other mutant is killed by some cell or test; and the twin as it is passes. A run may be left out only if it can't change one of them.

- **A cell comes out as it did while its read traces hold.** After a step, a cell that only the exhaustive matrix compares, and whose [read traces](api-agreement.md#read-traces) hold, is recorded with the outcome and the requests it had. It is the rule `check` skips cells by, on the mutant's own traces. One in 32 of them runs anyway and is cross-checked, and every cell `verify` compares runs and is cross-checked, as before. `-agreement.fresh` runs them all.
- **A mutant runs on the shard that settles it.** A mutant names the cheapest shard that catches it (`shard` in `mutants.go`). If a cell fails there that `verify` compares, and that `check` compares at every seed (in the base world, or after a step that its traces didn't hold through), then all three tiers kill it at all seeds, whatever the other packages would find: they aren't run. If none does, all of them are. The unmutated twin, the known gaps, and a mutant that `verify` misses always run on everything, as what they say is that nothing fails.
- **A package isn't run twice on the same thing.** Its cells and output are kept in `.mutants/` with a key: the content of every compiled package in its test binary, with the mutant in it, the environment, the programs on `PATH`, its flags and every file it opened, all as [the suite's](tools-and-shipping.md#tests-that-passed-arent-run-again) (`scripts/suite/testkey`). So a change to a rule, or to a test of it, runs again every mutant it could decide (`TestReuse`). As every shard's binary has the whole twin in it, a change to GitHub's twin runs everything again; one to the docs, to Buildkite's or npm's twin, or to a mutant alone doesn't. A run that crashed isn't kept, nor a baseline that failed.

What this costs is a diagnosis: `scores.txt` lists the failing cells and tests of what ran, and its `ran` column says what that was. That another shard has stopped catching a mutant, or that it is caught outside the matrix too, shows only with `-whole`.

## Running it

    MUTANTS_I_AM_MAIN=1 mise run mutants   # what has changed; about 12 minutes on 8 cores if everything has
    MUTANTS_I_AM_MAIN=1 mise run mutants -- -j 2   # fewer packages at once (each is about 2 cores and up to 3 GB; the default is half the cores)
    MUTANTS_I_AM_MAIN=1 mise run mutants -- -only rest-fork-false   # some, and their scores; doesn't write scores.txt
    MUTANTS_I_AM_MAIN=1 mise run mutants -- -fresh   # keep nothing: run all of it again
    MUTANTS_I_AM_MAIN=1 mise run mutants -- -whole   # leave nothing out: every package on every mutant, every cell after every step

The runs go to `.mutants/` (ignored by git), a directory for each mutant: a package's cells in `<package>.jsonl`, `go test`'s output in `<package>.out`, and in `<package>.kept` the key; the mutated source and its overlay are under `src/`. It prints what each package took, then the table, and writes the table to [`scripts/mutants/scores.txt`](../scripts/mutants/scores.txt), which is checked in, so a fall in what the suite catches shows in review. It exits 1 if the gate fails. One that is stopped keeps the packages that ended.

Mutants are compiled into the machine's Go cache, 40 to 160 MB each, which Go drops when nobody has used it for five days. A cache of their own would hold the whole twin a second time, and compile it again whenever main moves.

It takes most of the machine's cores, so it is in neither `check` nor `verify`, and it is run rarely: by the main session (the human, or the orchestrating agent), never per card and never by a subagent. The harness refuses to start unless `MUTANTS_I_AM_MAIN=1` is set, so a run is a deliberate choice.

## The gate

`mise run mutants` fails if:

1. **`check` misses a mutant `verify` kills**, at the shipped seed. A cut to `check` must not lose what `verify` catches.
2. **A known gap is killed.** A mutant with a `gap` reason in `mutants.go` is one no agreement run can kill, the exhaustive matrix included: projection code both APIs share, a declared difference that hides it, a persona the base world lacks, an output nothing compares. When one is killed, take its `gap` out.
3. **An unlisted mutant survives the exhaustive matrix.** Either something stopped catching it, or it is a gap to list with its reason.
4. **The unmutated twin fails**, a mutant's text no longer occurs exactly once in its file, or a run doesn't build: the scores would mean nothing.

The gate doesn't fail when `check`'s rate over other seeds falls, or when `verify` stops killing an adversarial mutant. Those show in `scores.txt`.

## Adding a mutant

1. Add an entry to `mutants()` in `scripts/mutants/mutants.go`: an `id`, its `class` (`rest` or `graphql` for one API's rendering, `proj-rest` for a projection read only REST uses, `proj-shared` for one both use, `adversarial` for a bug built to sit where a tier's selection is thin), the `file`, the exact `old` text (it must occur once) and its `new` text, and `bug`: one line naming the class of real bug it stands for.
   - Model it on a bug this project had or could plausibly have, in the twin's code, not the tests'.
   - If no agreement run can kill it by design, give the `gap` too.
   - Leave `shard` out at first: it runs on everything. The packages whose cells failed are then in `.mutants/<id>/`; name the cheapest that settles it.
2. Leave the scoring to the next batch run. The main session may run just the new one (`-only <id>`), and then everything, which has the others' results if nothing else changed, and commit `scores.txt` with it.

## The rule for cards

A card never runs `mise run mutants` itself. A card that changes what the agreement suite selects, samples or skips (sampling, memos, sharding, skipped steps, read traces) says so in its Outcome, and the main session's next batch run (every 10 to 20 cards, sooner if several such cards pile up) scores it and commits `scores.txt`; if that run's gate fails, the fix is a new card. If it changes how `check` decides what to run, it also makes the recorder say what `check` would run (as `Skip`, `Carried` and `Missed` do), so the scores stay true.

What keeps the scores true now: the memo answers a repeated read with the bytes the server gave, so every comparison still happens; a `thenOnly` step is compared only under `-agreement.exhaustive`, with its cells marked as not `verify`'s (and so not `check`'s); each entity is compared whole in one shard's package, which writes its own cells, and the scorer reads them all (a cell counts what it asks, whether its shard's memo or the server answers); and each step's own `then` checks run once, in `internal/github/agreement` (`TestAgreementUnderChange/what_each_change_shows/...`).

## The request counter

`AGREEMENT_STATS=1` makes each package of the suite print, at the end of its run, how many requests the harness sent: by test, by test and change step, and by entity, each split by API (REST, GraphQL, control plane) and page size. `AGREEMENT_STATS=DIR` writes the same to `DIR/<package>.txt`, one file per package, whose first line is the package's totals; give an absolute path, since go test runs each package in its own directory. `go test` shows a passing package's output only with `-v`, so:

    AGREEMENT_STATS=$PWD/stats go test -count=1 ./internal/github/agreement/...        # verify's run
    AGREEMENT_STATS=$PWD/stats go test -count=1 -short ./internal/github/agreement/... # check's run
    head -qn1 stats/*.txt                                                               # each package's totals

A request is one call into the server's handler. A read the memo answers never reaches it, so it isn't a request: the `memo` column counts those by test. REST and GraphQL counts are exact and repeat run to run: the first to ask for a read sends it and any other asking for it at once waits for its answer. Control requests (events appended, the clock moved, the event log read for the cast) vary by a few dozen, with how often the twin pool makes steps.

Measured 2026-12-03 (nine packages, summed; earlier stages are in [agreement scaling](agreement-scaling.md)):

| Run      | Requests | REST    | GraphQL | Control | Memo    |
| -------- | -------- | ------- | ------- | ------- | ------- |
| full     | 205,846  | 124,185 | 80,643  | 1,018   | 106,270 |
| `-short` | 84,525   | 57,531  | 25,983  | 1,011   | 63,365  |

Of these, 147,758 of the full run's requests and 26,437 of `-short`'s are change steps'. Each change test's pass over the base world, which records every cell's read traces, is answered by what the base world asked (`baseMemo`); a cell's skipped reads aren't counted anywhere, as they are never asked. With `AGREEMENT_STATS` the counter also prints, per change step, how many cells there were, how many had traces that held, how many `check` skipped, how many reads it answered from a record, and how many distinct statements it ran to verify them.
