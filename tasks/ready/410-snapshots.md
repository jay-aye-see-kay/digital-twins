# 410: Snapshots over HTTP and by flag, and a database on disk

Depends on: 407, 409

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

A test can dump a twin, put it back, and start others from the dump, with a world larger than memory if need be.

## Context

[Snapshots](../../docs/one-state.md#snapshots).

## In scope

- `GET` and `PUT /__control/snapshot`, streamed. A `PUT` replaces the whole world, time included, and drops the caches; an answer or a delivery that was on its way can't touch the new one.
- `--from-snapshot FILE`. Another build's file, or one that isn't a snapshot, is refused in plain words, and a `PUT` of one changes nothing.
- `--db-in-memory=false`, and `--db-dir` for where: a scratch database in WAL mode, removed on exit.

## Out of scope

- A list of snapshots, names for them, reading another build's.

## Done when

- [ ] For each twin, over HTTP: set up, dump, three scenarios each from a restore, answered alike whatever ran before.
- [ ] Four processes from one file at once.
- [ ] With `--db-in-memory=false`, a blob larger than the memory the process is allowed goes in and comes out.
- [ ] How long a dump and a restore of the example world take is in the Outcome.
