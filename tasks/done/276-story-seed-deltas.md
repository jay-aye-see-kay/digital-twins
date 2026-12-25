# 276: Story seeds as deltas over the base world

Depends on: none

Each boundary story's seed (`internal/world/stories/*.jsonl`) is the whole base world followed by the story's own events: nearly all of `backfill.jsonl`'s lines are `base.jsonl`'s. So every change to the base world (each domain card adds people, repositories or settings) rewrites every story file, which makes the diffs noisy and every card that touches the base world conflict with every other one on each generated file.

Store a story as its delta: the events after the base world, with a header naming the base it extends (`{"extends":"base"}` or the base's line count and a hash, so a stale delta fails loudly). The loader (`world.Story`, the seed flag of `github-twin`, the agreement and fidelity harnesses) concatenates. Sequence numbers in the delta continue the base's, or are left out (the log assigns them; `seq` is optional on input). A JSONL consumer that loads one story file by itself is the one thing this breaks; check `docs/base-world.md`'s promise first, and keep a `go run ./internal/world/gen -full` for anyone who needs the flat file.

## Done when

- [ ] A change to the base world rewrites `base.jsonl` and no story file. (Nine of ten: see the Outcome for `page-edge-nested`.)
- [x] A delta whose base has changed under it fails loudly, by name.
- [x] Every loader (`world.Story`, the binary's seed flag, the agreement and fidelity harnesses, the published seeds) loads a story to the same log, byte for byte, as before.
- [x] [Base world](../../docs/base-world.md) says how a story file is read, and the next upgrade note has a line if a published file's format changed.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

A story's file is now its own events under a header that extends `base.jsonl`, and every reader joins the two into the seed the file used to hold, byte for byte. The ten files went from 959,485 bytes to 260,337 (the base world's 69,162 bytes ten times over, less the `seq` on each line). `internal/world/stories/` is 272K on disk, from 956K.

**What I found first**

- **Every story was a delta already**: for all ten, the file's first lines were `base.jsonl`'s exact bytes, and its own events followed. None reorders or interleaves base events, so none stays whole.
- **`docs/base-world.md` promised** that "a story's seed repeats the base world, so the binary can load it alone", and gave `go run ./cmd/github-twin -seed-file internal/world/stories/sync-window.jsonl`. The command still works; the sentence is rewritten.
- **One story is tied to the base world's length.** `page-edge-nested`'s 199 replies carry `reply_to`, a review comment's ID, which is the review's sequence number times 1000 plus its place. Over five earlier commits that added events to the base world, the other stories' own lines were identical but for `seq`, and those 199 lines changed each time. No other story's events hold a number made from a sequence.

**Readers, and how each loads now**

| Reader | Before | Now |
| --- | --- | --- |
| `world.StoryJSONL(name)`, which every Go reader goes through: the story tests (`internal/world`), `internal/server`'s workflow tests, the REST, GraphQL, gitserve and registry tests, `cmd/github-twin`'s tests | The embedded file | The embedded file joined to the embedded `base.jsonl`: the same bytes as before |
| `twintest.SeededOn` and the image (`twin.Image`, `twin.Config.From`) | Given `world.BaseJSONL()` and `StoryJSONL`'s bytes, and checks the second begins with the first | Unchanged: `StoryJSONL` returns the whole seed, so the prefix check and the image are as they were |
| `github-twin -seed-file` | Opened the file and gave it to `twin.New` | `seedfile.Read`: a file with a header is joined to the file its `extends` names, relative to itself. A flat seed is read as before |
| The agreement harness (`internal/github/agreement/harness.go`) | `world.BaseJSONL()` | Unchanged: it never read a story |
| The fidelity harness and `cmd/fidelity` | The lab world (`fidelity lab-seed`), no story | Unchanged; nothing in `internal/fidelity` was edited |
| The capture dry runs (`scripts/capture/dry-run.sh`, `plans/dry-run.sh`), `gh-twin.sh`, `gh-differential.sh`, `gh-queries.sh` | `base.jsonl` or the lab seed | Unchanged |
| `examples/reviewer`, `docs/webhooks.md`, `docs/app-writers.md`, `docs/base-world.md` | Tell a user to run `-seed-file internal/world/stories/<name>.jsonl` | The same command, which works from a checkout |
| The release and the image (`release.yml`, `image.yml`, `docker/github-twin/Dockerfile`) | Publish the binary, and `base.jsonl` in the image | Unchanged: no release or image has ever carried a story file |
| A raw reader of one file (`POST /_twin/events`, `twin.Config.Seed`, a tool of the user's) | Loaded a story file | Refused on line 1 (`unknown field "extends"`). `go run ./internal/world/gen -full <directory>` writes the whole seeds |

**The design** ([how a story file is read](../../docs/base-world.md#how-a-story-file-is-read))

- `internal/seedfile` is new: `Join` (base, then the delta's lines numbered on from it), `Read` (the same from a path), `Delta` (the generator's inverse) and `Split`. A delta's lines have no `seq`; `Join` writes each one's, so the joined seed is what `world.Tell(name)` saves.
- `world.StoryFile(name)` is what the generator writes. `world.StoryJSONL(name)` still returns the whole seed, so none of its callers changed.
- `go run ./internal/world/gen -full <directory>` writes the flat files; they were compared with the files before the card and are identical.

**What the header guards**

- **The base's file, by name** (`extends`): with none where it says, `seedfile.ErrBase`, naming both files.
- **The base's length, for `page-edge-nested` alone** (`"after":298`): on a base of another length, `seedfile.ErrStale`, naming the file. Without it that story would load on a longer base as a valid log with replies in other threads, which reference validation can't see. The generator decides which stories need it by telling each a second time, one event later, and seeing whether what it tells changed; `TestAStoryFileFollowsTheBaseWorldOrSaysItCant` names the one story and fails if another starts to.
- **Not the base's content**: no hash and, for nine stories, no count. What they need of the base they name, and the log refuses a missing reference or a time before the base's last, on its line. The test loads each of the nine on a base world one event longer, from its committed file, with every event one sequence number later.

**Not fully met: `page-edge-nested` is still rewritten when the base world gains or loses an event** (its header and 199 lines). The other nine are not. Making its IDs move with the base needs the join to know which payload fields hold IDs, or a reply that names its target otherwise; both are in [a backlog idea](../backlog/story-ids-by-position.md), with nothing chosen.

**Proof that every load is the same log**: `TestStorySeedsAreCurrent` (the joined seed is `Tell(name)`'s bytes, embedded and from the disk, and the file is what the generator writes), `TestStoryFilesLoadToTheLogTheWholeSeedGave` (each story told whole, as the files were, and loaded; the delta loaded both ways; the saved logs are the same bytes, and every event's sequence, time, actor and type agree), `TestRunServesAStoryFromItsFile` (the binary, from the story's path: `GET /_twin/events` is the told log) and `TestRunFailsLoudlyOnAStoryWithoutItsBase`.

**What a user sees change.** Nothing published changed format: releases carry the binary and the image `base.jsonl`. A story file in a checkout did, so [docs/releases/v0.0.9.md](../../docs/releases/v0.0.9.md) is started, for the next tag, with this line, and [releasing](../../docs/releasing.md#upgrade-notes) lists it as not tagged yet:

> A story's seed file (`internal/world/stories/<name>.jsonl`) holds the story's events alone, under `{"extends":"../base.jsonl"}`. `-seed-file` with its path works as before from a checkout; a copy without `base.jsonl` one directory up, or one posted to `/_twin/events`, no longer loads: copy `base.jsonl` too, or write the whole seed with `go run ./internal/world/gen -full <directory>`.

A load error for a story now counts lines from the base's first line, not the story file's.

**The agreement suite** selects, samples and skips what it did: its harness loads `world.BaseJSONL()`, which this card didn't touch, and no file under `internal/github/agreement` changed.

No recording changed. `mise run fidelity` printed the same report, line for line, on the commit before and with the card.

**Unsure of**

- Starting `docs/releases/v0.0.9.md` before anyone has decided the next tag is v0.0.9: the release workflow publishes that file as it is, so its first lines say it isn't finished.
- `tasks/done/240-stale-words-and-churn.md` links this card in `ready/`; I left it, as a card doesn't edit another.

`mise run verify` passes; the replay reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`.
