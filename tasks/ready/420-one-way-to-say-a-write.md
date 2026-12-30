# 420: One way to say a write

Depends on: 417

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

A write's change, and what is worked out after it, are written alike in all three twins, and none says that it can fail where it can't.

## Context

From the look for opportunities of 415, whose numbers these are. Names are those of before 417.

## In scope

- **(1) GitHub's changes and systems lose their `ctx` and their `error`**, as `pkgproj`'s, Buildkite's and npm's have: `tx.Exec`, `ExecAll`, `Get` and `All` panic into a fault, which is all that the errors could ever be. 376 functions return only such an error, with 601 blocks that hand it on, and 193 calls of four lookups have one each. `exec`, `execOne`, `one`, `scanErr` and the bridges between the styles go. Reads that handlers share keep both. `everywhere` needs another carrier.
- **(6) A module takes its writes**: `Payloads`, `Check` and `Apply` become one list, each entry a type with its check and change, and GitHub's `Feature`, `Wire` and `Wiring` go into it as far as that is less.
- **(3)** `unopened` sorts every type's name once for each system, 1.5 ms for each new state. What it works out of the modules once is worked out once.
- **(7)** The type table's `constants` column says `safe` in all 258 rows: it goes, with what reads it.
- **(5) Lint**: `wrapcheck` passes over the module's own packages (373 directives go), and `funlen` and `gosec` in tests, `nilnil` in GraphQL's resolvers, if a run agrees.

- **What a refusal says to us alone** (the number and type of a write that never was, the class that a status says) is cut out of its text by a pattern in `control.FailWith` ([419](../done/419-control-shapes.md)). Have the write's error carry them, for the log, so that the text needs no cutting: but some 501s of the services' APIs quote the text, and stay as they are.

## Out of scope

- What a write does, and any answer but the words of a 500.

## Done when

- [ ] Lines before and after are in the Outcome, and the time of a write and of the tests is no worse.
