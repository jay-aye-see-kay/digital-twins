# 336: What v0.0.9 has to say

Depends on: every card merged before it

## Goal

A user of v0.0.8 who upgrades is surprised by nothing, and somebody new runs each twin in five minutes.

## Context

Findings 4, 5, 6 and 14 of [the tech health review](../ideas/tech-health-2026-12-27.md).

## In scope

- `docs/releases/v0.0.9.md`: every Outcome since v0.0.8 read for answers, defaults and webhooks that changed, not only logs that don't load. First what most people meet: runs that start by themselves, checks by a workflow's newest run, time limits, permissions over GraphQL and REST, `buildkite-twin` itself and that each twin has its own clock.
- `buildkite-twin` on its default clock refuses the 51st read for ever: the image and the quickstart use one that doesn't, or the default changes; the note says which.
- `README.md`, `AGENTS.md`, `docs/releasing.md`, `docs/event-log.md`: what is no longer true (finding 14 has the lines), the title and tag message of the release for several twins.
- How to make a world of one's own: a page a newcomer can follow for each twin, with a catalogue of the event types generated from the payloads.
- One table of labels for the three designs, and AGENTS.md's.

## Out of scope

- Splitting the long docs. Tagging.

## Done when

- [x] Every command in the README and the new page is run by a test, but the `docker run` lines (the images' smoke test starts the same images) and the `mise` tasks under Developing.
- [x] Each changed answer found has its line, and the list of Outcomes read is in this card's Outcome.
- [x] The release gate passes on GitHub's machines (`gate.yml`): on d0bc8e83, which the tagged commit adds only words to, and again on the tag by `release.yml`. Tries before it found a test that opened the machine's browser, and one that read every program on `PATH` and stalled for minutes.

## Outcome

The card stays in `ready/` until the last box is ticked: the gate on GitHub's machines is the main session's to run, on the commit to be tagged.

**The first box isn't ticked, for three commands.** `TestREADME` of each twin's command runs its part of the README, and `TestAWorldOfYourOwn` all of the new page, as written but for the ports (`internal/doccmds`). Not run by a test of this repository: the README's `docker run` lines, of which the images' smoke test starts the same images but not the one with a mounted seed, and the `mise` tasks under "Developing". `bk` is `TestBK`'s.

**Built**

- [The note](../../docs/releases/v0.0.9.md), rewritten for whoever uses v0.0.8: what is new for each twin, twelve changes with what to do and a list of small ones, saved logs, what is refused. What it has sent to a twin is run by `TestReleaseNote`. What to do about [a block in a saved log](../../docs/releases/v0.0.9-blocks.md) is a page of its own.
- **One repair for a log of v0.0.8's**, where there were two programs. It also keeps a merge that rested on a job of Actions': the job becomes a commit status of its name. The old one had such a log made again.
- [A world of your own](../../docs/your-own-world.md), and a catalogue of the events of [each](../../docs/events-github.md) [of the](../../docs/events-buildkite.md) [twins](../../docs/events-npm.md), written by `gen:events` (`cmd/catalogue`) from the payloads, their comments and the seeds. `TestCataloguesAreCurrent` fails if one is stale, and an event type without a comment can't be generated.
- [One table of labels](../../docs/labels.md); the three designs link to it.
- `scripts/release/title.sh`, "github-twin, buildkite-twin and npm-twin v0.0.9", for the tag's message and the page's title. The tests run `tag.sh` against a remote of their own, and the workflow's publishing step against a `nix` that writes down what it is asked.
- `AGENTS.md`, `README.md`, `docs/event-log.md`, `docs/server.md`, `docs/releasing.md`: finding 14's lines, and what else was untrue beside them.

**Decision: `buildkite-twin` runs on the real time by default**, in the binary and so in the image ([why](../../docs/buildkite.md#rate-limits)). With `-clock wall` in the image alone, whoever downloads the binary would still have met the trap, and before its first release the default costs nobody anything. By hand: 50 answers, five 429s, and a 200 a minute later.

- The cost is that the example world's open builds are past their lifetime, and end as it loads. The README and the design say so, and that `-clock step` shows them.
- `-clock-start` or `-clock-step` without `-clock` is refused there, as a wall clock would ignore them in silence. `github-twin` and `npm-twin` keep their default and are unchanged.
- Rejected: a clock that runs at real speed from the seed's end. It keeps the example world, but dates builds and webhook signatures months before the consumer's own clock.

**The upgrade, tried.** v0.0.8's binary, built from its tag, saved a world with runs of Actions told the old way, an App's checks, statuses, webhook deliveries made and answered, reviews, merges, one of which a required check of Actions' let through, and a workflow file. That log is `internal/server/testdata/saved-by-v0.0.8.jsonl`, and `TestRepairOfWhatV008Saved` loads it.

- It is refused with the words the note has, and repaired it loads with every number as it was.
- The same world in both binaries: 6,684 `GET`s, every one of GitHub's operations by six callers, and before that 8,748 on the example world; 1,240 GraphQL queries, those of gh by five callers; and some 45 writes in order, with their webhooks. What differed is in the note.

**What no note had**, found by the trial or the sweep:

- An App without `issues` that asks for `issues { totalCount }` loses the whole `repository`, as the field can't be null.
- A saved log with a merge that rested on Actions was given up, and needn't have been.
- `/_twin/events` takes one event a line, so an example broken over several is a 400.
- From Outcomes that said nothing of v0.0.9: a new repository's dates (281), merges as git's with several bases or submodules (282, 291), refused updates that leave nothing, in one second (284), reopening a merged pull request (284), old node IDs (290), a blocked user's writes (293), a repository's `size` (335).

**Outcomes read**, every file that is new in `tasks/done` since v0.0.8, and the three older ones that changed:

- _A line in the note_: 276, 281, 282, 284, 286, 290, 291, 293, 295, 296, 300, 304, 305, 308, 309, 310, 313, 317, 318, 319, 324, 325, 328, 330, 331, 332, 333, 334, 335, 338, 343, 344, 345; and for what the new twins do, 302, 303, 306, 307, 316, 322, 323, 327, 329, 337, 341, 342.
- _Nothing that a user meets_: 162, 218, 240, 245, 275, 277, 278, 279, 280, 283, 285, 287, 288, 289, 292, 294, 297, 298, 299, 301, 311, 312, 314, 315, 320, 321, 326, 339.
- _Left out as too small_: a pull request's draft state in an archived repository is refused for the archive first (293), and a fork refused by its destination for who asks before the name (295).

**When 346 lands**, the note needs, from its branch: a pull request whose commits reach its base another way is merged, which a saved log replays too, so a later `pr_merged` or `pr_closed` of it is refused; an App reads a public repository without the permission, which takes most of the seventh change away; and the triggers it adds. `gen:events` has to run again.

**For others**

- [Milestones](../milestones.md) still has milestone 9 as "Started", with the Actions API and webhooks to come. That is untrue, and not this card's to change.
- [149](149-attest-release-artifacts.md) speaks of four archives; there are twelve.
- `ghcr.io/jay-aye-see-kay/buildkite-twin` and `npm-twin` have to be made public by hand before the note's `docker run` lines work for anybody else.

**Assertions changed**: none of an answer. Buildkite's command tests that rested on the step clock say `-clock step`; the repair's tests run the one program.

**The agreement suite**: nothing it selects, samples or skips changed. No mutants were run. **Network**: `gen:specs`, and nothing else.

**Least sure**: that a real clock is what a harness author expects of `buildkite-twin`, where replaying needs a flag; and whether twelve changes are five minutes.

With main and card 345 merged in, `mise run verify`, `mise run gen:check` and `mise run contracts` (267 of 267) exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed.
