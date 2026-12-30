# 420: One way to say a write

Depends on: 417

Branch: `one-state`.

## Goal

A write's change, and what is worked out after it, are written alike in all three twins, and none says that it can fail where it can't.

## Context

From the look for opportunities of 415, whose numbers these are. Names are those of before 417.

## In scope

- **(1) GitHub's changes and systems lose their `ctx` and their `error`**, as `pkgdb`'s, Buildkite's and npm's have: `tx.Exec`, `ExecAll`, `Get` and `All` panic into a fault, which is all that the errors could ever be. 376 functions return only such an error, with 601 blocks that hand it on, and 193 calls of four lookups have one each. `exec`, `execOne`, `one`, `scanErr` and the bridges between the styles go. Reads that handlers share keep both. `everywhere` needs another carrier.
- **(6) A module takes its writes**: `Payloads`, `Check` and `Apply` become one list, each entry a type with its check and change, and GitHub's `Feature`, `Wire` and `Wiring` go into it as far as that is less.
- **(3)** `unopened` sorts every type's name once for each system, 1.5 ms for each new state. What it works out of the modules once is worked out once.
- **(7)** The type table's `constants` column says `safe` in all 258 rows: it goes, with what reads it.
- **(5) Lint**: `wrapcheck` passes over the module's own packages (373 directives go), and `funlen` and `gosec` in tests, `nilnil` in GraphQL's resolvers, if a run agrees.

- **What a refusal says to us alone** (the number and type of a write that never was, the class that a status says) is cut out of its text by a pattern in `control.FailWith` ([419](../done/419-control-shapes.md)). Have the write's error carry them, for the log, so that the text needs no cutting: but some 501s of the services' APIs quote the text, and stay as they are.

## Out of scope

- What a write does, and any answer but the words of a 500.

## Done when

- [x] Lines before and after are in the Outcome, and the time of a write and of the tests is no worse.

## Outcome

**One entry for each type of write, alike in the three twins**: a check that may refuse, and a change that can't.

```go
statedb.Checked(checkServiceEnabled, applyServiceEnabled)

func checkServiceEnabled(db statedb.DB, w write.Write, p ServiceEnabled) error
func applyServiceEnabled(tx statedb.Tx, w write.Write, p ServiceEnabled)
```

- **`Module.Writes`** is the list of them. `Payloads`, `Apply`, `Feature`, `Wire` and `Wiring` went, with the 58 functions that listed payloads and Buildkite's and npm's `payload` interfaces: a type is that of its functions' content. `Module.Check` stays as what is asked of all of a module's types first: who may act.
- **`orgdb` and `prdb` say the `updatedAt` rule in the same entry** (their own `change`), so the compiler sees that no type forgets one. `pkgdb` had four bumps, which are parts of its changes now, and no system.
- **Nothing in a change or a system has a `ctx` or an error.** `exec`, `execOne` and `scanErr` went. `statedb.One` and `Tx.Row` read a row that is there, `statedb.Column` scans one column. What is shared with readers keeps both, and a change asks it through `statedb.Must`: 98 times in all three twins.
- **What `everywhere` was carried in** is a parameter of the six systems that read it.
- **(3)** A new state of GitHub's took 4.8 ms, 3.1 with this point, and takes 2.8 with the rest. **(7)** The column went, with `TestConstantsNameTheirLimit`: `TestEveryWriteTypeHasItsRow` says the same.
- **(5)** 831 directives went: `wrapcheck` 389, `funlen` 241 and `gosec` 118 in tests, `nilnil` 83 in GraphQL.
- **Dead**: `scope.InScopeFields`, `reviews.dismissed_by_id`, `gone_issues.to_repo_id`.

**How**: a trial on the small modules, and then `/home/agent/one-state-compare/writes-420`, a program on the types (470 functions), with a second for the entries, and the rest by hand.

| Lines of Go                   | Out   | In    |
| ----------------------------- | ----- | ----- |
| Without tests                 | 8,528 | 4,388 |
| Tests                         | 939   | 692   |
| `orgdb` and `prdb`, of 48,010 | 6,656 | 3,302 |

**A write is no slower**: over REST, 20 kinds beside the binary from before, the medians are 0 to 6% lower, but for one that is 1% higher (`writes420.py`).

**What shows that nothing changed**: every table after every 25th write of the stories, the base world and the lab, and after 40 random worlds of 150 steps, is what the code from before leaves, but for the two columns.

**Not done: the number and the type in the write's error.** Several refusals of the APIs and the registries answer with the error's text, so it has to keep them. A type beside it would save `control.FailWith` one of its pattern's three parts, and cost the type and a place in `errors_test.go`.

**For later cards**

- **A fault's words** begin with the write ("event 3 (user_created): the twin is at fault: …") and end with where in the code it was. The module's and the system's names are no longer in them.
- **`one` and `queryAll` of `prdb`, and `queryAll` of `orgdb`**, stay for the readers.
- **A new type of write** is a struct, an entry and a row in the table ([how](../../docs/writes.md#adding-a-write-type)).
