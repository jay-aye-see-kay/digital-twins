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

- [ ] The loader's tests come first: a duplicate row, too few columns, a name that isn't a test's.
- [ ] The report `cmd/contracts` prints is the same before and after, byte for byte (keep the two outputs and say so in the Outcome), unless the order is deliberately changed to sort by group: then the same rows.
- [ ] The table merges as a union (`.gitattributes`), and AGENTS.md's sentence on "the lists every card appends to" and [contracts](../../docs/contracts.md) name it.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.
