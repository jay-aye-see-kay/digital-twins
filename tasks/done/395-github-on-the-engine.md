# 395: GitHub's twin runs on the engine, unchecked

Depends on: 394

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

`github-twin` builds, loads the example world and answers reads on the new engine. Writes are taken without their domain's checks.

## Context

The applies and systems of `orgproj`, `prproj` and `pkgproj` already write every row. The checks, `Follow` and `Wake` of `orgdomain`, `prdomain` and `pkgdomain` read Go maps, and come back in 396 and 398 to 406.

## In scope

- The modules on `Do`. The domains' old code stays in the tree, as what the areas port and delete, but nothing calls it to decide a write.
- The story builder and example worlds write to the engine, and the tests' twins start from its images.
- The fidelity replay feeds its story as the clock gets there, and never dates ahead (`World.Feed` does so for some scenarios already). The agreement suite asks for its cast another way than `GET /_twin/events`.
- Webhooks and the events feed on the engine's before and after.
- Tests that need the log to exist: deleted, or moved to the engine.

- The twin's own lines in the worlds (a run started, a merge by auto-merge) stay for now, as nothing follows here. The card that brings a follow-up back takes its lines out.
- A new repository's creation takes time, for which a step clock waited (`TakesUntil`): the handler moves the clock after its write, still holding the twin, by the smallest addition to `Held`.

## Out of scope

- Any check, follow-up or deadline of GitHub's.
- Making a test of a refusal green.

## Done when

- [x] The binary serves the example world, and the tests of reads are green, but for those whose world has a run with jobs, which the story leaves to the twin.
- [x] The Outcome lists the red tests by area of 398 to 406, so each area knows what is its own.

## Outcome

`github-twin` runs on the engine and takes every write that the rows allow. 2,873 tests of GitHub's packages run, 749 are red: [each, by the card that makes it green](395-red-tests.md). None is unexplained.

**How we know the port is right.** In a trial that isn't in the tree, main's domains checked every write of the new engine, from their Go maps. 311 tests were red then instead of 749, all but the two blob tests below for want of a follow-up, a deadline or a runner rule, or because a test asks what its check will refuse. All of `internal/fidelity` was green. It is about 60 lines in `Around`, and worth doing again before an area deletes its maps: a test that is green with the old checks and red with the new is a mistake of the new.

**What a write does without its check.** A constraint of the rows still refuses some, as `ErrFault`, a 500. Otherwise it is written, whatever it says. Repeating what is so already (a star, a follow) is a 500, where the check had the handler answer as before.

**What answers otherwise until a later card**

| What | Now | Card |
| --- | --- | --- |
| `/_twin/runners` | 404. A `runner_scripted` line is taken, and nothing goes by it | 396 |
| `/_twin/actions`, and a job handed to a runner (`Twin.Actions`, `JobHandOff`) | `twin.ErrNotYet`, a 500: which runs weren't started was only in Go maps | 406 |
| A read of checks where a run is missing | **Answers as if none were**, where it was a 501 that says so (`TestMissingRunsAreSaid`) | 406 |
| `github-runner` | Waits by `until`, which 394 took out, and reads `/_twin/runners`. It ends at once. The README's release by a tag waits by `until` too | 406 |
| `twin.Config.From`, a start from an image | Refused if the image has webhooks, or writes that the feed still shows, as both are in memory. Tests build those twins from the seed | 407 |

No handler asks a Go domain anything now. Four did: redelivery (`Judge`, now a query in the outbox's `Owes`), what wasn't started, the runner rules, and the hand-off.

**For 396**

- A run in the example worlds has its queued jobs told by `queued()` in `internal/world/base.go`, as nothing makes them. The world files are byte for byte what they were. It goes with the twin's own lines.
- Tests whose story runs a job stop with "isn't in the plan, or needs a job that isn't over": a story, too, leaves jobs to the twin. That is most of the 283.
- `prtest.WholeStory` has every type of event and needs the twin's own. `prtest.Story` does without, and most tests use it.
- 397 changes `internal/engine/runners` and the control plane's runner rules. Start from what it leaves.

**For the areas**

- `internal/domains/domainstest`: `State` is the rows alone. `Old` has the Go domains beside them, told of each write and deciding nothing, for the domains' tests that ask the maps. An area has its tests ask the rows, and `Old` goes with 408.
- A module's `Check` is nil in all of `orgproj`, `prproj`, `pkgproj` and the rest. `domains.Modules` is the one list.
- **These are green and will be red once their check is back, as they write what it refuses**: `prproj` `TestWholeRuleIsStored`, `TestWholeRulesetIsStored`, `graphql` `TestRuleSettingsNoRuleHasYet` (405: people and Apps in a rule who can't write); `orgdomain` `TestFactsForLaterDomains` (399: a default branch that isn't there), `TestEveryEventTypeAppliesAndRoundTrips`, `orgproj` `TestStoryCoversEveryEventType` and `TestCountsAreWhatTheRowsSay` (406: dismissing a run that isn't missing); `orgproj` and `prproj` `TestApplyFailsWhenItHitsNoRow` (an apply without its check, which there won't be: delete).
- **Blobs are kept before the check**, by the engine (394). So a refused manifest leaves its blob in the store (`container` `TestManifestsRefused`), and an invalid digest is a 400 where it was a 422 (`server` `TestEventsThatNameBlobs`). 404 can't make either green: 407 can, with blobs as rows of the transaction.

**Found and mended on the way**, each a mistake of 394's or of this card's that a test showed: a push's payload went by `ReadState` for a sequence number, which it isn't on a twin from an image; a team whose parents go in a circle, which only the check prevents, was asked about for ever; a seed with webhook attempts at its own deliveries was refused.

**Tests deleted**, as tests of the log: saved logs, rebuilds, rehearsals, scheduling (the agreement suite's `TestAgreementAtTheSameClockTime` too), and the domain against the projection. `GET /_twin/events`, `/_twin/blobs`' list and `until` had gone with 394, so tests, the README and `your-own-world.md` no longer use them, but for the README's release.

**The replay** goes on when a scenario can't be replayed to its end, so an area sees all the others. It always feeds the story as the clock gets there.

**Load**, one by one over REST, 3,000 each, on 8 cores at a load average of 2: a comment 2.2 ms and an issue 4.5 to 4.7 ms, and main's binary the same within the noise. The Go maps' checks cost next to nothing, so whatever 396's queries add will show.

**`cmd/catalogue` and `mise run gen` don't build** on this branch: `cmd/catalogue/main.go` calls `Modules()` of Buildkite's twin, which 397 has. With that entry out it ran, and `docs/events-github.md` is from it (the sections are in the modules' order). After both are merged, run `mise run gen` once.

**Shared packages changed**: `internal/projection` (`Wiring.Apply`, for a module with work on both sides of its features' applies), `internal/engine` (`Held.StepUntil`), `engine/outbox` (attempts in a seed), `engine/storyline` (`Line.Ask`), `engine/control/controltest` (`Wrote`), `internal/eventlog/typetable` and `internal/catalogue` (payloads, not domains).
