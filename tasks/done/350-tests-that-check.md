# 350: Tests that check what they say

Depends on: 335, 339, 347

## Goal

A wrong cell of the event type table fails a test, a comparison that never ran fails, and a list that says "every" holds every one.

## Context

[The review of the tests](../ideas/tests-review-2026-12-27.md): ten that check less than their name or comment says, each with a fault that passes it and the smallest fix.

## Done when

- [x] 1: each `gate`, `size` and `rules` cell that says a system runs is seen by a test to matter, or is made a no with the reason, or stands in a short list of those that cost time and change nothing; `no` cells likewise can't be wrong unseen. The review's four stories are in it, and each of the 48 cells turned to `no` fails a test or is in that list. The table is turned by a test or a script that stays, if it is cheap.
- [x] 7: a replay whose callback wasn't called for every event fails.
- [x] 2: every served field is compared or its type is left out by name with a reason; what the new lines find is fixed, or noted in the backlog with the field.
- [x] 3, 4, 5, 6, 8, 9, 10: the smallest fix of each, shown to fail on its fault.
- [x] `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**All ten do what they say**, each shown to fail on its fault. Making them do so found one fault of the twin.

### Found

**A member turned into an outside collaborator, with no team that gave them anything, broke the twin.** The organisation domain kept them as a collaborator with the permission `none` on every repository of the organisation, and the projection didn't. So an invitation to a repository was refused as if they were in it already, and removing them from one was taken by the domain and failed in the projection's tick, which stops the twin. Fixed in `orgdomain`; one of the new stories (`whoCounts`) does both, and it is in the release notes.

The four rows that the review showed to be faults when turned were right on main: they were faults that no test would have seen, and now they are seen.

### 1: the event type table

- **What sees a cell** ([projection](../../docs/projection.md#systems-that-look-narrowly)): beside each story runs the projection that skips nothing, now with triggers on the tables that the three columns' systems read and write (`watch_test.go`). `TestNarrowSystemsMissNothing` then asks of each yes that its systems changed something after some event of the type, and of each no that no such event touched what they read, or that `quiet` says why that changes nothing.
- **The stories** it asked for are eight worlds in `scope_stories_test.go`, the review's four among them, a tenth of a second each.
- **Then it turns the table**: each of the 96 yeses to a no, one at a time, replayed as far as the event it was seen to matter to. All 96 make the comparison differ, which takes 4 s. `check` runs the stories without either; `verify` runs all.
- **No list of what costs time is left.** Of the 48 cells, 47 are yeses that a story shows. `file_deleted | size` is a no: it makes no version of a file.
- **`rules` was a yes for 200 types, and is for 49.** The other 151 touch nothing that `effective_rules`, `branch_layers` and `reviews` read, or are in `quiet` (a new repository, a plan, a visibility), so those systems no longer run after a label, a star or a comment pinned.
- **19 noes are in `quiet`** with a reason.

### 7

`Replay` counts its calls. Without the watcher, every test with a callback fails.

### 2: every served GraphQL field

- The list is turned over: a type is checked unless `gqlLeftOut` names it (32 lines, of which connections, edges, payloads, events and `Mutation` are globs). A field counts where a column's path reads it at any depth. The rest have some 130 lines of reasons, by glob where a type has many alike.
- **New columns**, for what REST has too: paths, repositories and full IDs of comments and reviews, whether a review comment is outdated and its subject type, the comment pinned to an issue, reaction groups, a commit's URLs, dates and headline, sizes in a tree, a milestone's `closed`, and an App's name, description, URL and times.
- **They found no disagreement.** One column was wrong itself: an outdated comment keeps a `position` (captured), and it is `line` that is null.
- [Eleven served fields that nothing reads](../backlog/fields-nothing-reads.md) are noted; `Issue.bodyUrl` is the likeliest to be wrong.

### 3, 4, 5, 6, 8, 9, 10

|  | Now | Its fault |
| --- | --- | --- |
| 3 | The feed is read as frank too, once his repository is private | Fails |
| 4 | A subtest's name must be a string of its package; the two that are made are listed | A renamed one fails |
| 5 | `go.mod`, and a file that loses its executable bit | Both fail |
| 6 | As the base world is compared, each entity must ask for all it names: `ops`, and GraphQL's `gqlCovers` too, which 2 rests on | An operation nobody asks fails |
| 8 | The feed's whole JSON, of a star, a push and a comment | One value changed fails |
| 9 | Imports by `go/parser`, and `os.StartProcess` and `syscall`'s calls | `run "os/exec"` fails |
| 10 | Every actor and repository there has been | A permission lost in `bob/kit`, which it left out, fails |

### Time

User CPU seconds, one after the other on the same machine:

|                                            | Before | After       |
| ------------------------------------------ | ------ | ----------- |
| `prproj` alone                             | 47.7   | 55.7        |
| `shards/still` alone (`stepping` is alike) | 47.6   | 42.2        |
| `shards/worlds` alone                      | 32.5   | 33.3        |
| The agreement suite, all of it             | 463    | 461 and 475 |

`prproj`'s four together are about 2 s cheaper, as the rebuilds run fewer systems.

### The agreement suite

What it selects, samples and skips is unchanged, and so are the shards and their cells. The queries of the comment, review, commit, tree, milestone and check suite entities ask for more, so more is compared in a cell, and a fault in one of those fields may now be killed. The gate runs all again anyway, as the code changed.

### For later cards

- A new event type that says yes needs a story where it matters. One that says no needs nothing unless its events touch what the systems read. The failure says which table, event and story.
- A new served field needs a column, an entity or a reason, whatever its type.

### Least sure of

- **A no is as sure as its stories.** `org_setting_changed` read as touching nothing until a story changed the base permission. I went through the 151 by hand for such cases, and `quiet`'s reasons are mine.
- What a system reads is listed by hand in `watch_test.go`. A table left out there would let a wrong no pass, as before this card; a new read has to be added.
- `gqlLeftOut`'s types are as many fields as the old check left out by saying nothing. The reasons name tests, and only their being needed is checked.

`mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` reads `total  96.3%  (5258 steps, 562699 values, 20959 diverged, 0 unexplained)`, and no recording changed.
