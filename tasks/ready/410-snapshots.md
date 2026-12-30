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

- From [409](../done/409-control-path.md#outcome) and [407](../done/407-all-state-as-rows.md#outcome): wake the sender and let go of the call in flight after a restore, and what else is in memory. A build is told apart by itself, not by `version`, which is `dev` for every build of ours.

## Out of scope

- A list of snapshots, names for them, reading another build's.

## Done when

- [x] For each twin, over HTTP: set up, dump, three scenarios each from a restore, answered alike whatever ran before.
- [x] Four processes from one file at once.
- [x] With `--db-in-memory=false`, a blob larger than the memory the process is allowed goes in and comes out.
- [x] How long a dump and a restore of the example world take is in the Outcome.

## Outcome

Done, and [Snapshots](../../docs/server.md#snapshots) says how it is used.

**The shape**

- **A restore makes a whole new world beside the old one, and then puts it in its place**: database, twin, servers, who sends the webhooks (`command.Worlds`, which has `/__control/snapshot`). So nothing had to learn to forget. That settles all that 407 names: the keys of links and registry tokens, the clock that servers were given, the call in flight, the uploads' turns, what is kept, npm's packuments and git's directory.
- **A request ends in the world that it came to**, which closes after its last one. Only `/__control/webhooks/…` is interrupted, as it would go on sending the old world's webhooks.
- **A command gives one function**, `func(command.Place) (command.World, error)`, that makes a world from its flags or from a snapshot. The first world is made by it too.
- **A database is in memory or in a file by the same code** (`projection.Make`), and a snapshot is SQLite's own backup into a file and out of it (`Projection.Save`, `projection.Saved`). So neither has the world in memory twice. `Image` and its bytes stay for tests.
- **A build is the SHA-256 of its executable**, worked out at the first snapshot, and stands in the snapshot's `meta`. On Linux it is right even if the file was built anew under a running twin.
- **Each process has a scratch directory**, `github-twin-…`, in `--db-dir`: a directory for each world, and snapshots on their way. It is removed on exit, but not after a `kill -9`.

**What 407 had missed**: what fell due between a dump and its restore, on a clock that runs, made webhooks that were "past", as a seed's are, and so never sent. The engine now leaves it to who asks first.

**Went**: `command.KeepDelivering`, and GitHub's own temporary directory for git.

**How long it takes** (8 cores, busy; the example worlds; the middle of 10, over HTTP)

|           | Size   | Dump | Restore | First dump, with the hash | Start from it                 |
| --------- | ------ | ---- | ------- | ------------------------- | ----------------------------- |
| GitHub    | 1.8 MB | 7 ms | 13 ms   | 103 ms                    | 182 ms, for 555 from its seed |
| Buildkite | 0.5 MB | 2 ms | 3 ms    | 20 ms                     | 41 ms, for 153                |
| npm       | 0.3 MB | 1 ms | 2 ms    | 30 ms                     | 24 ms, for 84                 |

- **With 1,000 issues more** (GitHub, 10.9 MB): 14 and 23 ms. **Of 3 GB**, on disk: 10 s each way, with 125 MB of memory at the most.
- **On disk is as fast as in memory** in what I measured: an issue 3.3 ms for 3.5, a read 1.4 for 1.5. It takes 35 MB less.

**How it was checked**

- `commandtest.GoesOn` tells a busy story for each twin, goes on, and compares each answer, header, webhook and row with going on from restores: after other ways on, in another process, and between memory and disk.
- A random comparison, which is not kept: 45 streams of 150 steps on GitHub, 2199 writes taken and 2848 refused, one twin going straight on and the other sent astray and put back 530 times in all, one in memory and one on disk: every answer, header and read alike.

**For later cards**

- **411, 412**: nothing. A route of `control.New` works in any world.
- **413**: `--example-world` is one more thing for each command's `seed` to do, and is passed over with `--from-snapshot` as `--seed-file` is. "A saved log" and "A twin that is broken" in `server.md` can go: a snapshot is both. For a list of the flags a snapshot can't go with, see `Seeded.Parse`.
- **415**: `--db-in-memory` could be `false` by default, or go, if a file is always as good. And `Image.Reusing` and its 300 lines of `reuse.go` are for tests alone: is a copy still too slow?
