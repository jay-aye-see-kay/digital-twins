# Decision: one state, no event log

> Each twin keeps one copy of its world, in SQLite. A write is one transaction that checks, changes and derives, or is rolled back. The event log, its replay and all that protected it are gone. Decided 2026-12-30 and carried out in cards [394](../tasks/done/394-engine-and-npm.md) to [415](../tasks/ready/415-one-state-review.md), released in [v0.0.11](releases/v0.0.11.md).

## Why

The world was stored twice. Each domain checked a write against Go maps, and then a projection applied it to SQLite, which answered every read. Go maps can't be undone, so a batch needed a rehearsal, a scheduled event a forecast, and a refused event of the twin's own a line in the log. All of it served replay, which nobody used, and every feature paid for it by being written twice.

## What we keep, and what went

| Kept | Gone |
| --- | --- |
| The same script gives the same answers and IDs: one writer, a simulated clock, seeded randomness | The event log, saved logs, replay and rebuild |
| IDs from one counter that every write takes the next number of, so no ID moved | Exporting a running twin as a seed |
| What the service does by itself: auto-merge, merge queue timeouts, workflow schedules, job expiry | Events dated in the future, with their schedule, dry runs and drops |
| History that the service shows: timelines, activity feeds, webhook deliveries | `/_twin/events`, seed files, and the catalogue of event types as something a user writes |
| Every answer of the APIs | A twin that is broken for good: a fault rolls back and fails one request |

**A list of past writes may come back** as a debugging view. Nothing is built for it. What keeps it cheap is a rule we want anyway: every write goes through one function that has its actor, its time and its typed content. Don't add a second way in.

## The engine

- **All that affects an answer is a row**: the data, the clock, blobs, webhooks owed and sent, fault counts, rate budgets, the random source's position. What isn't a row is a cache, and goes with a restore: the bare repositories that git serves, parsed files.
- **A check is Go over SQL**, in the write's transaction. Pure rules, given facts, stay pure functions.
- **What a write brings on is asked of the state**, and so is what time brings on. Nothing is told ahead and kept.

[State](state.md) is how that works, for every twin.

## Time

- **It only moves forward**, but for restoring a snapshot, which brings its own.
- **Nothing is dated ahead.** To have something happen later, move the clock and then do it.
- **Real time is an action**, "run from here", and not a mode. So a history is told on a simulated clock and then let run ([the clock](server.md#the-clock)).

## Setting a world up

**A script, in any language**, over the service's own API, and `/__control` for what that can't do. There is no file format. We timed 3,000 writes against the GitHub twin: a real API call each took 2.5 ms (a comment) and 4.7 ms (an issue), and one batch of events 1.6 and 4.2 ms, so a batch endpoint isn't worth its concept. Do the setup once and restore a snapshot instead.

**The rule for `/__control`: nothing in it that one reasonable call of the service's API can do.** So it stays small, as one day it is what we promise to keep stable. No promise yet. [What there is](server.md#control-plane).

- **A push without git is the one exception.** A tree, a commit and a ref are three calls that hand SHAs on, and a consumer's tests shouldn't need git. It is the only one of git's: branches, tags, merges, syncs and deletions are one call of REST each.
- **Two underscores**, as WireMock's `/__admin`, and no name of ours, so that a rename of the project doesn't move it.

## Snapshots

**The world is one SQLite database, and a snapshot is that database** ([how to use one](server.md#snapshots)).

- **For the build that made it only.** That will never change: it isn't storage.
- **`--from-snapshot` is read, never written**, so many twins can start from one file at once.
- **In memory by default.** On disk, for a world larger than memory, the database is scratch: removed on exit, never opened again.
- **Blobs are rows**, in chunks, as SQLite holds at most about 2 GB in one value. No directory of them is anybody's to mount.
