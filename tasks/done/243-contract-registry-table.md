# 243: The contract registry as a union-merged table

> `cmd/contracts/main.go` is the file most cards touch, and the only list every card appends to that is still Go.

Each feature card registers its consumer examples there ([contracts](../../docs/contracts.md)): 64 of the 150 commits before card 240 changed it, more than any other file. The rows are struct literals at the ends of a dozen functions, so two cards in flight that add to the same group conflict, where the operations table and both `fields.txt` merge as a union (`.gitattributes`).

A table file beside the command, one row per example (`name | test | source | limitations`), loaded as `optable` loads its rows and refusing a row listed twice, with `merge=union`. What it has to keep:

- The sources and limits that several rows share (`pullRequestDeliveries`, `actionsLimits`, `believed`), now constants: either written out in each row, or named in the file and expanded by the loader.
- The groups (`webhookDeliveries`, `reviewGate`, ...), which are only comments on blocks of rows: as comment lines.
- The order of the report, which is the order of the rows: a union merge keeps each side's order, and the report could sort by group instead.
- A card that changes an existing row's limits (a refusal that is now served) still conflicts with another that does. That is a real conflict.

`cmd/contracts/main_test.go` covers the report's logic, not the registry's content: write the loader's tests first (a duplicate, a row with too few columns, a name that isn't a test's).

## Done when

- [x] The loader's tests come first: a duplicate row, too few columns, a name that isn't a test's.
- [x] The report `cmd/contracts` prints is the same before and after, byte for byte (keep the two outputs and say so in the Outcome), unless the order is deliberately changed to sort by group: then the same rows.
- [x] The table merges as a union (`.gitattributes`), and AGENTS.md's sentence on "the lists every card appends to" and [contracts](../../docs/contracts.md) name it.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

## Outcome

The registry is `cmd/contracts/contracts.txt`, one row per example, `name | test | source | limitations`, embedded and loaded by `registry.go`. `main.go` keeps the runner and the report, and has no rows.

**Decisions**

- One file, in the report's order. The groups are comment lines over their rows, in the order `registry()` concatenated them, so the order didn't have to change.
- Shared values are written out in each row (`pagination`, `pullRequestDeliveries`, `createReviewComment`, `actionsLimits`, the review gate's and reviewer App's `believed` and `refused`, and their `docs +` and `payloads +` prefixes). A name expanded by the loader would be a second line for a union merge to duplicate or lose, and a row that reads whole is easier to translate and to search for. The cost: a shared limit that changes is changed in each row.
- Cells are split on `|` and trimmed, as `optable` does; no cell had one in it, and none had a line break.
- The loader refuses, by file, line and name, with `ErrRegistry`: a name listed twice, a test listed twice (both were unique before), a row without four cells, an empty cell, a test that isn't a test's name, a source that isn't an `https://` link (a constant's name left in a translated row), and a table with no rows. The command prints the error and exits 1 before running anything.
- `TestRegistry` also refuses a row whose test function isn't declared in its package's `_test.go` files. That is a test, not the command, so the report still says `missing` as it did. A subtest's name can't be checked this way.
- `TestNoRowsInGo` fails on a `[]contract{` in the command's Go files. A card in flight that adds a row the old way first conflicts with `main.go`, where its function is gone; if that is resolved by keeping the function, this test, or the linter's `unused`, says where rows go.

**Tests first.** `registry_test.go` was written before `registry.go`: `TestParseRegistry`, `TestParseRegistryRefuses` (a row and a name listed twice, too few and too many columns, a name that isn't a test's, and the rest above), `TestCheckTestsExist`.

**The report is the same, byte for byte.** `mise run contracts` before and after, kept in a temporary directory: both 61708 bytes, `cmp` silent, SHA-256 `ad3a3168...fad893b`, `Registered examples: 143; pass 143, fail 0, skipped 0, missing 0`. The table was written by a throwaway test from the old `registry()`, not by hand.

**Union merge.** `cmd/contracts/contracts.txt merge=union` in `.gitattributes`; `git merge-file --union` of two copies that each add a row at the end of one group keeps both. `AGENTS.md`'s sentence and [contracts](../../docs/contracts.md#adding-an-example) name the table, and the doc says how to add a row and how to translate one written as Go.

Cards in flight that add rows to `cmd/contracts/main.go` will conflict once, there, and their rows need translating by hand.

The agreement suite selects, samples and skips what it did.

`mise run verify` passes; the replay reads `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
