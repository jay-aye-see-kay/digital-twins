# 421: The tests take main's time

Depends on: 417

Branch: `one-state`.

## Goal

`go test ./...` and `mise run check` take about as long as on main.

## Context

`go test ./...` took 343 s on main, and 613 s here before [416](416-speed.md#tests)'s last mends. `prdomain`'s tests take 131 s alone for main's 9, as rules that were Go maps are rows. A profile (415):

- 20% tells a story twice: `domainstest.Told` makes all of its writes again in a second state, at 11 places left after 416's `copied`, and `prdb`'s `load` at 16.
- 21% is SQLite preparing statements and 7.5% reading the schema of a new connection. `reuse.go` saves that for `twintest`'s worlds alone: the empty state that each story starts from could have it too.
- 3% is `Reusing()` on an image used once (`imageOf`).
- Five tests of random runs are half of the time.

## In scope

- Those, then a profile again, then the slowest packages by it. Fewer random runs only where main's took as long to say as much.

## Out of scope

- The agreement suite's read traces ([422](../ready/422-read-traces.md)).

## Done when

- [x] `go test ./...`, `check` and `verify` from cold, against main's on the same quiet machine, are in the Outcome.

## Outcome

**The tests take less than main's time**, by a sixth to a fifth. In turn, with nothing else at work (31 December, 8 cores), and `check` and `verify` with empty caches of their own, for builds, lint and results; processor time in brackets:

|                              | main                | here                |
| ---------------------------- | ------------------- | ------------------- |
| `mise run check`, from cold  | 6 min 38 s (35 min) | 5 min 24 s (29 min) |
| `mise run verify`, from cold | 8 min 27 s (43 min) | 7 min 4 s (36 min)  |
| `go test ./...`              | 5 min 11 s (37 min) | 4 min 15 s (29 min) |

One run of each. Before this card `go test ./...` was already no slower: 4 min 34 s for main's 4 min 54 s, beside two other agents. The 613 s in the context are from before 416's last mends.

What the mends gave, a package alone at the suite's settings, one run each beside `one-state`, but `fidelity` two each while others worked:

|                   | before      | after      |
| ----------------- | ----------- | ---------- |
| `prdomain`        | 105 s (100) | 66 s (62)  |
| `fidelity`        | 98 s (102)  | 58 s (67)  |
| `internal/server` | 84 s (168)  | 61 s (123) |
| `prdb`            | 56 s (55)   | 45 s (45)  |

### What changed

- **A story knows all of its writes** (`story.World.All`), those that the twin made by itself too. So `prdomain` tells none a second time to learn them: `redone` and `domainstest.Told` are gone, `copied` has the writes.
- **A story can be copied** (`story.World.Copy`): one of its own that goes on from where another has come to. `world.Base` is told once a process, which was a quarter of `internal/server`'s time, and `prdomain`'s common worlds once a binary (`begun`).
- **An empty state's database is used again** (`statedb.ReusingEmpty`), for stories and `domainstest.New`. It helps where a test closes its state. A story is closed by the garbage collector, mostly too late for the next.
- **A recording is normalised once a process**, where a report did it twice, and the package's tests three times more.

No test went, and none runs fewer random schedules. New: `TestCopiesGoOnApart`, `TestAnEmptyStateIsUsedAgain`.

### Left, and why

- **`prdomain`** is still the longest that main hasn't (its domain's tests took 34 s of main's suite). Half of it is three tests of 150 to 800 random runs, which main's ran as many of in less, so their counts stay. If it ever holds the suite up: a package of their own, as `prdb`'s shards.
- **`prdb`'s `load`** still tells a story twice, at 16 places. It isn't among the 40 costliest of its profile.
- **Webhook payloads**: looking a property up in the lists of omissions (`webhooktest.listed`) is 7% of `internal/server`, and makes a string for each line. Split the paths once, as the lists are read.
- **Taking an image ends the reuse of a story's database**, as SQLite serialises only what is committed there. A database that makes its own tables could go on, but making them takes about 40 ms, more than it saved.

### Two tests that fail now and then

Neither is of this card, and I left both. `TestWorldByRequest` (`internal/npm/server`) failed once in a whole run, and not in 150 tries here nor on main: its requests go by `http.DefaultClient`, whose idle connections any other test closes as it closes its `httptest.Server`. A client of the server's own (`srv.Client()`) mends it. `TestReorderedOnAWallClock` (`internal/twin`) failed once on `one-state` as it was before this card, by the wall clock on a busy machine.
