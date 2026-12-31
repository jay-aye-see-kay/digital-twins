# 430: The tests pay once

Depends on: none

Branch: `follow-ups`.

## Goal

What took a tenth or more of a package's time for nothing goes, and so do tests of a migration that is over.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- `TestActionsRunsCounted` on a commit of no pull request.
- The review ownership suites and attribution by operation; `cmd/fidelity report` stays byte for byte.
- Blocked scenes from an image. `docpages` reads its pages once. `webhooktest.listed`. The two tests of 421 that fail now and then.
- The agreement suite's request counter, if nothing reads it.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- A single tier for the agreement suite: Jack, 2026-12-31, says no. `recordings/` stay in git.

## Done when

- [x] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.

## Outcome

**Nothing that a twin answers changed.** The one change to a twin's code is how a publish's base64 is read. Go in files that aren't tests, the tests' shared helpers among them: 399 lines out and 133 in. Tests: 821 out and 66 in.

Processor seconds of a package's tests alone, at `-cpu 2` (`fidelity` at 4), while up to four others worked (load 5 to 14, which moves these by a tenth or more):

| Package | Before | After | By |
| --- | --- | --- | --- |
| `internal/fidelity` | 80 | 35 | the suites that went, and what is read once |
| `internal/fidelity -short` | 17 | 7 | a string of a capture is normalised once |
| `cmd/fidelity` | 8 | 3.5 | the same |
| `internal/server` | 143 | 94 | the blocked scenes, the payloads' lists |
| `internal/github/rest` | 44 | 24 | `TestActionsRunsCounted`: 26 s to 2 |
| `internal/buildkite/rest/docpages` | 35 | 15 | the pages |
| `internal/github/registry/npm` | 35 | 21 | a publish's base64 |

**What was done**

- **`TestActionsRunsCounted`** puts its 2,600 runs on `main`'s tip. On a pull request's head the gate read all of them after each.
- **A lab act is claimed by its write's type**, `review_submitted` as every other. `lab/review_sources.go`, the sources in the plan, and the three ownership suites went (820 lines). `cmd/fidelity report` and `diff all` (18,113 lines) are byte for byte what they were.
- **A table's blocked scene is told once** and copied for each write (`onScenes`).
- **`docpages`** reads its pages once for all mistakes, and works out each section's text and the endpoints as it reads. The 69 differences that the mistakes give are the same.
- **`webhooktest.listed`**: a line's path is split as the list is read, and lines aren't copied to look at them. 9 s of `internal/server` to 1.
- **The agreement suite's request counter** went (245 lines): only its own docs named it. `scores.txt` has the requests of each tier.
- **Comments and messages** that 417's rename broke, in the test helpers, `scripts/suite` and four other files.

**Found by profile, and cheap**

- **A publish's base64 was read a character at a time** (`npmdoc`), three quarters of the time of `registry/npm`'s tests, and of any large publish to GitHub's or npm's twin. It is read as far as what is buffered goes.
- **Fidelity** normalises a string of a capture once, reads the scope's files once a process, and tells the lab once.

**What the ownership suites said, and where it is said now**

| They said | Now |
| --- | --- |
| The recorded write is reached, answers GitHub's status and isn't a 501 | `TestReplay`: an unexplained divergence fails, and a new 501 is a difference to `testdata/unsupported.txt`. No status of these scenarios is declared away |
| No later step's status diverges | `TestReplay` |
| Claimed and not served fails | `TestWriteMovesToReplay`, `TestImplementedWriteAnswering501` |
| Told by the lab and sent too fails | `TestReplay`. Tried for each of the seven types, with its claim taken away: six are refused by name, and `review_comment_deleted` is an unexplained 404 |
| Claiming one takes only its acts from the chapter | `TestPlanWithout`, and `TestReplay` for these acts, as above |
| An operation that isn't sent claims nothing | `TestOnlyWhatIsSentIsClaimed`, new |
| An act partly claimed stays whole | `lab/plan_test.go`, which was `ownership_test.go` |
| Of four operations that cause `review_submitted`, each claims its own acts | Nowhere, as it isn't so any more. No recording needs it: each sends all that its chapter has |

**Nothing to do**: the two tests of 421 that failed now and then were mended on `one-state` (`eff4940b`). 150 and 60 runs of them pass.

**Dropped**

- **The app-reviewer story from an image** (3% of `internal/server`): its webhook's address is each test's own, so a copy needs one more write, which moves the IDs that tests name.
- **Fewer reads in `hidden`'s `TestREST`**: leaving out what the owner is refused saves a fifth, and weakens a test for leaks.
- **The lab's writes before each recording, from an image** (a fifth of `fidelity`): each recording begins at its own moment, so it needs images by moment, and a proof that the writes before it are the same.

**For later cards**

- `prdb`'s `gateRuns` reads every run on a pull request's head after each report there. A repository whose schedules run on such a commit is quadratic in them. The gate needs only those that are required or aren't passing.
- The mutation gate needn't run for this: what the agreement suite selects, samples and skips is as it was.
