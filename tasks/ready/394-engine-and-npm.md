# 394: The one-state engine, with npm's twin on it

Depends on: none

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

`internal/engine` keeps one state in SQLite, and `npm-twin` runs on it.

## Context

[The decision](../../docs/one-state.md), its [engine](../../docs/one-state.md#the-engine) above all. The prototype has most of this: `git diff main...spike/one-state-npm`. It has no follow-ups, deadlines or webhooks, and it kept scheduling, which goes. GitHub's and Buildkite's twins stop building here; 395 and 397 bring them back.

## In scope

- `Do`, the one way in: a write (actor, time, typed content), or several, in one transaction. Check, change, systems, follow-ups; all or nothing. A panic rolls back and fails the request.
- Follow-ups and deadlines, asked of the state, and a refused one: [as decided](../../docs/one-state.md#the-engine).
- What is owed others is worked out in the transaction, seeing the state before and after the change, as webhooks need. The outbox itself may stay in memory until 407.
- Time: [forward only](../../docs/one-state.md#time). A write with a time of its own moves a simulated clock there first; an earlier one is refused. No schedule.
- The state as bytes and back, in process: the test images use it, and 410 serves it.
- The toy twin of `internal/engine/control` on the new engine, with a follow-up, a deadline and a webhook.
- npm's twin from the prototype, reviewed, its checks and changes in one place.
- `POST /_twin/events` still takes lines, for our tests, until 413. `internal/eventlog` keeps only what the other twins need to be ported.

## Out of scope

- HTTP changes to the control plane (409 on).

## Done when

- [x] The toy's tests and npm's are green, but those of the log, which are deleted.
- [x] A batch that fails half way leaves no trace, and nor does a panic.

## Outcome

Done. The toy's tests, the engine's and npm's are green, and nothing is red but what doesn't build: GitHub's and Buildkite's projections, twins, stories and all above them (395, 397), and `cmd/catalogue`, so `mise run gen` too. Their domains build.

**The engine's API**

- **`projection.Module`** is a domain, a struct: `Payloads`, `Schema`, `Check(db, ev) error`, `Apply(tx, ev) error`, `Systems`, `FollowUps`, `Deadlines`. A nil `Check` takes everything, which is 395's "unchecked". A check gets a `DB`, which can't write, so a handler (`Projection.Ask`), `Held.Judge` and a follow-up can ask the same function.
- **`DB.Get` and `Has`, `Tx.Exec` (one row) and `ExecAll`** return no error: SQL that fails panics, and that is `projection.ErrFault`, a 500 and a rollback, whose cause is in its words alone. `Tx` has `ExecContext` and `QueryContext` too, so an apply of GitHub's ports by its type.
- **`FollowUp(db, offer)` and `Deadline(db, offer)`** offer what is next, first things first. Each area can have its own, in one ordered list. They get no event, so what a write leaves to be done has to be a row, which the write that does it clears. The engine keeps nothing, and passes over what it refused.
- **`Do(drafts...)`**, of `Held` in a handler and of `Shell` elsewhere: one transaction with the deadlines due before it. One that fails takes the clock back too. The same goes for a move of the clock.
- **`Config.Around(tx, ev) (after, err)`** sees each write, follow-ups too, after its check and once it is done. An error of the first half refuses the write (redelivery; it was `Admit`). Any reader works in both halves, at the write's time: no more `Pinned`, `Hold` or `Bind` with a release. `outbox.Rules.Owes` has the same shape. `tx.OnCommit` is for what is still beside the state.
- **`Shell.Image`, `projection.FromImage`, `ImageOf(bytes)`**, with the clock's time; `Reusing` as before. `storyline.Line.Image` gives a story's world.
- `controltest.Writes` stands in for `EventsAfter` in tests.

**Decisions**

- `Check` and `Apply` stay two functions. A check that returned its change would ask less twice, but GitHub's code is in two already.
- A command leaves out a refused follow-up or deadline (`LeaveOut`), logs and counts it once, and tries it again after the next write.
- A seed is told on a clock of its own from its first line's time. A `seq` in it has to be the number that the line gets.
- What only the log could answer is gone from `/_twin`: `GET events`, `dropped`, the list of `blobs`, `pending`, `dropped` and `broken` in the status, `dropped` in the clock's answer, and `until` in `webhooks/wait`.

**For later cards**

- **395**: a line of the twin's own (a run started, a merge by auto-merge) is refused or done twice in a seed, so the worlds have to be written again without them. `TakesUntil` (a step clock waits for a new repository) has no successor: the writer needs a way to move the clock while it holds the twin. `KeptBy` and `Forget` lost their context. `Projection.ReadState`'s number is of states and no longer the last write's: that is `Applied`.
- **397**: runner rules' endpoint and their toy tests wait behind the build tag `card397`, as they need the rules as rows.
- **406**: a deadline isn't told how far the clock is going, which `Omit` was, for the schedules it leaves out. That is one more parameter.
- **409, 413**: part of what they remove is gone, above.

**Speed**, against main, on 8 cores:

|                                                                  | main   | here   |
| ---------------------------------------------------------------- | ------ | ------ |
| Loading 20,000 events of people, organisations, teams and tokens | 0.42 s | 0.46 s |
| Loading 20,000 of which 4,000 are publishes                      | 3.28 s | 3.30 s |
| One token issued, with 20,000 events before it                   | 21 µs  | 24 µs  |

In the toy a write is 27 µs with 10,000 deadlines waiting, and moving the clock past those takes 0.29 s.

**Answers**: 14,400 random operations over HTTP, refusals among them, gave main and this the same 30,864 answers, but for ETags, which have the test server's port in them.
