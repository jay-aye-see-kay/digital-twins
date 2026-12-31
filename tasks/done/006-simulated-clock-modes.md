# 006: Simulated clock modes

Depends on: 005

## Goal

The simulated clock and the seeded random source that every part of the twin uses instead of the wall clock and global `rand`.

## Context

See "Ticks, sequence and clock" and "Determinism" in [AGENTS.md](../../AGENTS.md). The packages must match the exceptions allowed by the lint rules from card 002.

## In scope

- Clock modes: manual (advanced by the harness), fixed step per write (including 0 for same-second ties; 1 s by default), and wall clock. The clock only moves forward; setting it backwards is an error.
- Timestamps at GitHub's precision (whole seconds, UTC).
- A seeded random source, passed in.
- Wire the event log's append function to the clock.
- Visibility: a way to ask for "events visible at now", so seeded future events appear when the clock reaches them.

## Out of scope

- HTTP control endpoints (card 008).

## Done when

- [ ] Tests cover each mode, moving backwards being rejected, same-second ties with step 0, and future events becoming visible.
- [ ] No other package reads the wall clock or global random (lint enforces it).
- [ ] `mise run check` passes.

## Outcome

Built:

- `internal/clock`: `Clock` with manual, fixed-step (0 for same-second ties, `DefaultStep` 1 s) and wall modes. Whole seconds in UTC, never backwards (`Set` earlier is `ErrBackwards`; a wall clock that is corrected back holds still; sub-second values are refused, not truncated). It satisfies `eventlog.Clock`; `NewWallFrom` takes a time source for tests. Only this package reads the wall clock.
- `internal/rng`: a seeded PCG `Source` with `IntN`, `Shuffle`, `Seed` and `Fork(name)` for independent streams. The stream is pinned by a test.
- The schedule in `eventlog`: a draft or loaded line dated after the clock's now is held with `Seq` 0 and sequenced, validated and observed only when the clock reaches it. New API: `Release`, `Visible`, `Pending`, `NextDue`, `Event.Scheduled`, `ErrScheduled`. `Append` releases due events first so live writes never overtake them; JSONL `Load` schedules future lines (they need `"seq": 0`) and `Save` writes pending events back.

Decisions, all in [docs/event-log.md](../../docs/writes.md): sequence numbers are assigned on admission; a scheduled event that is invalid when due is dropped and reported, without a sequence gap; `Release` is explicit (the server calls it after moving the clock and, for a wall clock, before each read); a saved log loads with a clock at or after its last recorded event.

Changed from 005: `Append` with its own `At` in the future of a clock now schedules instead of recording (and returns `Seq` 0); with no clock it still records. Existing tests were adjusted.

For later cards: 007's projection subscribes as an observer, so it only ever sees visible events; reads call `Log.Release` first (or `Visible`). 008's `/_twin/clock` set and advance must call `Release` afterwards, and wrap `Set`/`AdvanceBy` errors (`ErrBackwards`, `ErrWallClock`, `ErrPrecision`) as 4xx. 009's builder can use `At` freely: a future `At` is a scheduled event. No card needs correcting.

Deferred: switching a clock's mode at runtime (construct a new clock for now), and a timer-driven release for wall-clock servers (reads release instead, which keeps the twin free of goroutines).

### Review follow-up

- **Fail early, drop loudly.** Scheduling (and `Load`) dry-runs the whole schedule on a scratch log, so an event that can't be admitted fails at `Append` or `Load` with its line. To build scratch domains, `New` and `Load` now take an `eventlog.Factory` instead of domain values. An event that live writes make invalid by its due time goes to the persistent `Log.Dropped()` (event and reason) and never fails someone else's `Append`. Observer errors are fatal: the log is broken (`ErrBroken`) until rebuilt.
- **The log owns the clock.** `Log.SetClock` and `Log.AdvanceClock` (via `MovableClock`) release what became due; `Visible` and `VisibleAfter` release before reading, so 008 never calls `Release`. The correction above to "For later cards" is: 008 uses `SetClock`, `AdvanceClock`, `Visible` and `Dropped`. A clock move is not rolled back by drops (documented).
- **JSONL `seq` is optional** and checked against the line's position, so a seed loads under any start clock. `Save` writes a seq on every line. This replaces the "seq must be 0" rule above.
- Nits: the wall clock's `Now` comment is honest, the duplicated timestamp check in `Load` is one check, and tests cover stable same-second order, a cascading drop, and an observer failure during release.
