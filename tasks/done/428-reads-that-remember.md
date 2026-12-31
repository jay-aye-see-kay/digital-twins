# 428: One request reads a thing once

Depends on: none

Branch: `follow-ups`.

## Goal

What a request has read is kept in one place, and an organisation's readers are short.

## Context

Ten reviews looked for what one state ([394](394-engine-and-npm.md) to [422](422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- One `env` for a request, viewer and state, which takes in what `Memo` keeps, pull requests too. A caller can't change what is kept.
- `permissions` runs after what can change one, checked against the whole computation. Job tokens' rows are written alone.
- `orgdb`'s readers with one `paginate` and no `Read` before each. Rows scanned into the struct.
- The small duplicates.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [x] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.

## Outcome

**Three things, in four commits.** Without tests, 2,523 lines of Go out and 1,058 in; tests, 100 out and 648 in.

**1. One request reads a thing once.** `prdb.Memo` is now one map of the readers' `env`, by viewer, for as long as the state's number and the read clock stay. The `env` keeps pull requests, issues' and pull requests' references, milestones, commits, Apps, review comments, workflow names, accounts, repositories, associations and exemptions, each by one helper (`kept`). `Memo`'s three maps and its lock are gone: fields are read one at a time by their gate, and `-race` finds nothing. REST has a `Memo` for every request too.

**2. Who may do what** (`permissions`, and `package_roles` of the packages) is worked out after the 29 types that can change it, and not after all 99 of the organisations': a new column, `access`, of the write type table. A token's rows, a job's too, are written with it and dropped with it.

**3. The readers scan rows into what they are of** (`ScanTime`, `ScanMaybeTime`, plain bools and pointers), not into strings that are parsed after. `orgdb`'s have one `paginate`, one `lookup` and one `value`, and no `Read` before each query. Small duplicates went: a second list of the pull requests' sort keys, `MembersWithRole`, `ViewerForToken`, half of `Teams`, half of `reviewComments`, a second question whether a repository is visible.

|  | before | after |
| --- | --- | --- |
| gh's 243 queries: SQL, time | 9,233, 176 to 196 ms | 6,201, 142 ms |
| The largest `gh pr list` | 1,739, 30 to 37 ms | 643, 18 ms |
| `gh pr status` | 1,018, 17 ms | 456, 9 ms |
| A star; a token issued; a repository made, in the base world | 0.31, 0.32, 0.51 ms | 0.14, 0.21, 0.59 ms |
| The same with 1,000 tokens more | 4.6, 4.8, 4.8 ms | 0.20, 0.24, 4.8 ms |
| And 50 users and 150 repositories | 17, 16, 17 ms | 0.31, 0.44, 16 ms |

The least of 7 and of 15 runs, with others at work. REST asks an eighth less SQL, which I couldn't see in its times.

**What shows that nothing changed**

- `TestMemoAnswersAsAFreshRead` makes every common read with and without a `Memo`, as three viewers: inside a write that is rolled back, after it, after a refused one, after four that are taken, and once the clock moved. The writes are of one second, so it fails if any part of the `Memo`'s key goes (tried).
- `TestOneMemoAnswersEveryQuery` (gh's queries) and `TestOneMemoAnswersEveryRequest` (REST) answer from one `Memo` that goes on from request to request, as each does alone. So nobody changes what is kept.
- `TestNarrowSystemsMissNothing` has the new column: each cell is seen to be right, and each yes turned to no is found. `TestNobodyKeepsWhatWasTaken` compares random worlds of people, teams, Apps, tokens and packages with a twin that works all out after every write. Turned to no one at a time, it finds 26 of the 29 yeses by itself, and the stories' test all.
- 80,000 random requests, over REST and GraphQL, to the binary from before and this one gave the same status, headers and body. 278 operations had success.

**Dropped**

- **Expired tokens left out of the whole computation**: their rows would go at some later, unrelated write, which the narrow system doesn't see. They cost only writes that change who may do what.
- **The readers in `prdb`'s `apply_*.go`** keep their parsed strings, as 424 was at work there. `parseTime`, `parseOptionalTime` and `optional` stay for them.
- **One builder for the filters of `PullStates` and `IssueStates`**: they differ in too much.

**For later cards**

- **429**: `orgdb.Reader` has a field, `now`, whose every query is a `State.Read`. Once `Read` gives a `DB`, `now`, `lookup` and `value` get shorter or go.
- **427**: whole pull requests are kept, so a count that reads a page costs less than its review measured.
- **What is left of [incremental permissions](../backlog/incremental-permissions.md)** is a write that does change them: 16 ms with 50 users and 150 repositories.
