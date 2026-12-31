# 424: A write looks at what it can have changed

Depends on: none

Branch: `follow-ups`.

## Goal

No write of a pull request, a push, a comment or a star costs what the repository or the world has of others.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

- GitHub's own description says of a repository's `size` that it is "calculated hourly", and captures show storage on disk. So nothing ties it to a merge group's landing, and it may move as the group's commits are made (Jack: what real GitHub does decides).

## In scope

- `reviews`, `effective_rules` and `branch_layers` look at the write's own, with a story for each case that `TestNarrowSystemsMissNothing` didn't catch (the last push, a rule that came or went).
- One function says which branch a write moved.
- Webhook rules read `ref_moves`; pull requests' refs are found when asked for; a commit's files come from its parent's; open pull requests by an index, if it is worth its column.
- `open_issues` and pending bumps without a scan; `runLatestPush` only where a ref moved.
- `repo_size` in one statement, its column of the write type table gone.
- The bumps and event writers that are written out five times. `Asks.Checks`, which nobody reads.
- A push loads the store less often (416's last).

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [x] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.

## Outcome

**What a write costs no longer grows with what the repository has of others**, but for a push to a base, which still makes a test merge of each open pull request into it. Lines of Go: 851 out and 738 in, and of tests 52 and 164.

In ms a write, told to the state alone, in a repository that asks for a review and a check. Half of the pull requests are merged and half closed. The better of two runs each, a load of 5.

| Pull requests there |        | push | open | approve | comment | merge |
| ------------------- | ------ | ---- | ---- | ------- | ------- | ----- |
| 100                 | before | 2.0  | 2.5  | 1.4     | 0.24    | 2.9   |
|                     | now    | 0.8  | 0.8  | 0.5     | 0.21    | 1.2   |
| 2,000               | before | 22   | 32   | 20      | 0.44    | 35    |
|                     | now    | 2.2  | 1.5  | 0.8     | 0.22    | 2.7   |

And with 10,000 issues, a comment 1.76 and now 0.19. Over HTTP, processor time, the median of three runs:

|                                                                   | before   | now      |
| ----------------------------------------------------------------- | -------- | -------- |
| A file pushed, of 60; of 3,000                                    | 2.7, 49  | 1.9, 32  |
| The same with webhooks, of 60                                     | 3.7      | 2.9      |
| A branch, a file, a pull request, an approval, a merge, 300 times | 25       | 9.8      |
| The same with webhooks, 200 times                                 | 32       | 17       |
| A push that starts a run, with its job                            | 4.8      | 4.1      |
| A comment, a status                                               | 1.1, 1.2 | 1.2, 1.2 |

### What changed

- **`decidedPulls`** (`scope.go`) says whose review decision a write can change, as `gitScope` and `gatePullsOf` do for theirs. **`landedOn`** is the one function that says which branch a write moved, where six did.
- **`effective_rules` is gone**, its system and its table: the rule that a branch gets is one of its layers. `branch_layers` looks at the branches in `touched_refs`, and at all where a rule, a ruleset or the default branch changes.
- **Triggers on `issues`** keep a repository's `open_issues`, and `pulls.open`, which has an index of the open ones by base. That column is worth it: a merge beside 2,000 pull requests took 12 ms without and 3.
- **A commit's files** are copied from its parent's rows, but for what differs. It has its write's number from the start, and brings the repository's `size` with it, so `repo_size`, `size.go` and the table's `size` column went. `size` now moves as a merge group is built, and not as it lands.
- **A load of the git store** reads the refs that moved since the last, and never the tree of a commit that was just made. So a push still loads it several times, each of which costs little.
- **`latest_push`** asks whether a ref was touched, and not the type.
- **Webhooks**: `push`, `create` and `delete` ask `Reader.RefsMoved` after the write, and not for every ref before it and after. A push's payload alone reads all the refs, as it is made (`AboutPush.Was` is a function).
- **`refs/pull/`** are looked for when somebody names one or lists all.
- **Bumps** are a table and a condition, with one statement each for now, later and with the push. The timeline's writer counts for itself what the write has written. `Asks.Checks` and its columns went.

### What shows that nothing changed

- 757,675 rows are the same as before: every table after every 60th write of the lab, the base world and the story, after the other stories, and three times in each of 30 random worlds. One row less: a `touched_refs` of a deleted repository, which waited for the next push.
- `TestNarrowSystemsMissNothing` has a story, `who pushed last`, for each case that it missed. I turned each case of `decidedPulls`, of the layers and of what else is new to a wrong one, 31 in all: each fails a test. New besides: `TestSizeIsTheContents`, `TestFilesAreTheTrees`, `RefsMoved` in `TestLatestPush`, the kept refs against the rows in `TestKeptStoresAreAsLoaded`, and a delayed bump after one that has shown, which nothing tested.
- Every package that reaches `prdb` or `gitmodel` passes, `agreement` with `-short`.

### Dropped, and why

- **"A rule came or went" with the branch** of the review's `decidedPulls`: it can't. A pull request's base has its layers whether the branch is there or not, but for a rename, which looks at the whole repository.
- **`ref_moves` or `moved_seq` in place of `landedOn`**: the first leaves out a move to the same commit, which makes the test merge again, and the second has branches that are only made.

### For later cards

- **A new type of write** fills `gate`, `rules` and `access`, and needs no case for a size.
- **`size` once an hour**, as GitHub's: [more consistency toggles](../backlog/more-consistency-toggles.md).
- **What still grows**: [a push to a base](../backlog/twin-read-hotspots.md#at-a-real-repositorys-size), by its open pull requests. A rename of a branch, and what changes a rule, look at all of their repository.
