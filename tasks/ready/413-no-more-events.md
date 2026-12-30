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
- The docs: `AGENTS.md`'s architecture, `your-own-world.md`, `event-log.md` and `projection.md` become what is true now, shorter. Only `/__control` gets a full reference.

## Out of scope

- Publishing the binaries on npm: a backlog note.

## Done when

- [ ] `grep -ri 'seed-file\|_twin/'` finds nothing but history.
- [ ] The example runs in the tests.
- [ ] `mise run verify` passes.
