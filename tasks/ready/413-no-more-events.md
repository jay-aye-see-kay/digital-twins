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

- [x] `grep -ri 'seed-file\|_twin/'` finds nothing but history.
- [x] The example runs in the tests.
- [ ] `mise run verify` passes: 414's, as four agents share the machine.

## Outcome

**Nobody posts an event or loads a file of them.** Gone: `/__control/events`, `--seed-file`, a write's JSONL form and its registries, the generated catalogues with `cmd/catalogue`, every `base.jsonl` and story file, `Shell.Append`, and the outbox's past calls. Our tests start from a world's image and write by Go calls (`Tell`, `Do`), in the order they had, so their IDs are the same.

**A world is set up** by `--example-world`, by a script over the API and `/__control`, or by `--from-snapshot`. [Your own world](../../docs/your-own-world.md) is written anew and tests run its commands. [`examples/review-bot`](../../examples/review-bot/bot.test.ts) is the example to copy: a bot in TypeScript and its three scenarios, each from one snapshot.

**Not asked for, or decided on the way:**

- **`github-twin` has `--stories a,b`**, in place of the story files that the docs and `examples/reviewer` used.
- **The example world is told in Go at each start**, with no database in the binary.
- **It announces its history to nobody**: no past deliveries are listed.
- **Buildkite's builds 4 to 6 end** if the clock starts after 1 July (`world.End`). `TestBaseHasNoBuildForEver` is green.
- **`job_log_written` and an artifact that is `new` or failed stay**, though [412](../done/412-buildkite-npm-control.md#outcome) had them go. Only our own stories tell them, but both are answers of the API with tests. Dropping them is a cut to Buildkite's domain.
- **`github-runner`'s protocol** keeps its path. [`server.md`](../../docs/server.md) says it is no promise.
- **A dry run of a capture plan leaves out the steps done `by_hand`** on GitHub's website, which it played by events: plan 36's.

### Tests

- `internal/world` starts each story from one image of the base world: 20 to 34 s, 72 s before.
- **Dropped with what they tested**: posting and loading (`TestAppendEvents`, `TestHarnessSeedsARuleset`, `TestBadSeedFailsLoudly`, `TestBaseLoadsIntoTheTwin`, Buildkite's `TestAttempts`, npm's `TestTheDesignsExample`), files being current, payloads' round trips, `TestPackagesStoryIsOneFile`, and past webhooks (`TestPastWebhooks`, `TestBodiesMadeLater`, `TestSeedEnd`).

### Checked beside main

Main on its seed files, this on `--example-world`, each answer compared. None differed.

- **GitHub**: random writes, clock moves and reads of both APIs, on the base world and each of eight stories.
- **Buildkite and npm**: reads only, at the world's end and at later clocks, for Buildkite on both sides of 1 July.

### Slow for now

- **`github-twin --example-world`** listens after 0.46 s, main's with its seed after 0.25 s. Told a second time in one process the world takes 0.27 s, so part is the first use of everything. Idea: put a snapshot in the binary when it is built.
- **Tests**: `prdomain` 161 s, `internal/server` 110 s, `internal/fidelity` 101 s, on a shared machine.

### For later cards

- [Test time after webhooks](../backlog/test-time-after-webhooks.md) is mostly about loading seeds, which is over.
- 417 (names) could rename `command.Seeded` and each command's `seed`, which choose the world to start from.
