# 413: The end of events and seed files

Depends on: 410, 411, 412

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Nobody can post an event or load a file of them, and the docs say how a world is set up now.

## Context

About 110 of our test files post events over HTTP.

## In scope

- `/__control/events`, `-seed-file`, the JSONL form of a write, the generated catalogues and `cmd/catalogue`.
- Our tests: over the story builder or a Go call where they posted a line. Do what is least work, by script where possible.
- `--example-world` starts a twin with its example world, which is built in Go and no longer a file.
- Buildkite's example world tells again how its builds 4 to 6 end (cancelled, 1 July) if its clock starts after that. 397 dropped those lines, as nothing is dated ahead, which left `TestBaseHasNoBuildForEver` red.
- An example a consumer can copy: a small review bot's tests, in TypeScript, with no git and no dependency beyond the runtime: set up by script, dump, three scenarios. And the same set-up in the README.
- The docs: `AGENTS.md`'s seeding, `your-own-world.md` and `event-log.md`, which 408 left right but for the seeds. Only `/__control` gets a full reference.

- From [408](../done/408-delete-the-log.md#outcome), what only a line of a seed needs: `eventlog.SelfRecorded`; the checks of `DeliveryAttempted` in both `hookdomain`s; the outbox's `past` calls, `begun` and `oweFrom`; `Payload`s that `omitempty` alone (`TestPayloadsKeepEmptyValues`). `attemptedLog`, in `internal/server`, tells five attempts by a seed, and needs a receiver that answers so.
- `seq`, `from_sequence` and past deliveries go with seeds, if nothing else needs them. `github-runner`'s own protocol (`actions/job`, `token`, `artifacts`) isn't a promise: say so, or give it a path of its own if that is simpler.

- `--example-world` belongs in each command's `seed` function ([410](../done/410-snapshots.md)). "A saved log" and "A twin that is broken" in `server.md` go.

## Out of scope

- Publishing the binaries on npm: a backlog note.

## Done when

- [ ] `grep -ri 'seed-file\|_twin/'` finds nothing but history.
- [ ] The example runs in the tests.
- [ ] `mise run verify` passes.
