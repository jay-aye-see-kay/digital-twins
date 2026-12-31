# 060: Verified read traces for change steps

Depends on: 059

## Goal

After a change step, the agreement suite re-runs only the comparisons whose inputs changed. It knows this soundly from traces of what each comparison read, and `verify` proves that every comparison it skipped would have given byte-identical responses. The change tests' cost then follows what a change really affects, instead of growing as domains².

## Context

See [agreement scaling](../../docs/agreement-scaling.md). Prototype: branch `inv-deps` (commits 42dd553, 5227349), report in `/Users/jack.rose/repos/jay-aye-see-kay/digital-twins/notes/agreement-suite-plan/inv-deps.md`. Read the report in full first. What it established:

- **Every read goes through one place.** That's `Projection.Read`, which returns `stmtCache` (`internal/projection/stmts.go`). A comparison's trace is the statements it ran (text and arguments), each with a hash of the rows they returned.
- **Verifying a trace.** After a step, re-run the trace's statements. If every one returns the same rows, the comparison's answer is unchanged.
  - That holds when a missing row appears, too: re-running sees the new row.
  - Measured on all 59,370 comparisons of `TestAgreementUnderChange`: 84% skippable, 0 wrong skips, identical across 3 runs.
  - Skipping by table would save only 5%, because `repo_permissions` changes in most steps.
- **Cost.** Re-running every trace costs about 44% of the comparisons. The suite runs 784k statements, but only about 4–5k are distinct per step, so a shared per-step record of verified statements (all twins at one step hold the same data) cuts that to about 2–3%.
- **The hole.** Some inputs aren't SQL: REST version selection reads the clock in Go, and so do rate-limit budgets, the fault injector, and the anonymous GraphQL refusal's reset time. `TestTraceMissesTheGoClock` shows a 400 turning into a 200 with every SQL row the same.
  - The fix: a recording wrapper on the clock and limiter that the server reads through. An access is recorded as a condition that is re-checked at verification ("now is before the release date", "budget left ≥ cost", "no fault rule matched").
  - Lint keeps the wrapper the only way in, as it already does for `time.Now`.
- **Fail safe.** Never skip when:
  - a fault rule matched;
  - a statement ran unprepared or untraced;
  - a read wrote something;
  - the trace is incomplete for any reason;
  - the subject is new.

  The base world always runs in full.

## In scope

- Traces in the projection's read path, test-only or behind an option that costs nothing when off. Plus the Go-side input recording (clock, rate limits, faults), with lint or a test that stops a handler reading them any other way.
- The harness carries each comparison's trace and response hashes from one step to the next. It verifies traces with a shared per-step record and skips comparisons whose traces hold.
- **`check` (`-short`):** use traces after each change step, plus a seeded canary of a few percent of the skipped comparisons, run anyway. Decide with 057's gate whether the viewer sample is still needed on top of traces, or whether traces alone make every viewer affordable. Prefer every viewer if it fits under the time budget.
- **`verify`:** the full matrix as now, plus the cross-check. For every comparison the traces would have skipped, the responses (status, `Link`, body) must be byte-identical to the previous step's. A failure names the comparison, the step and the trace input that missed it.
- A test that shows the cross-check catching an untraced input, for example by temporarily bypassing the clock wrapper, as `TestTraceMissesTheGoClock` does.
- **Docs:** how traces work, what makes a trace incomplete, and how a new non-SQL input must be added. Put it in [api-agreement.md](../../docs/api-agreement.md) and [projection.md](../../docs/state.md).
- **Writes later:** a sentence on how the same machinery serves API writes ([writes-and-webhooks](../backlog/writes-and-webhooks.md)).

## Out of scope

- Using traces anywhere but the agreement tests, and tracing git on disk. Refs should live in SQL, and objects are content-addressed.

## Done when

- [ ] Change-step requests fall by about 75% or more in `-short`, with counts (057's counter) and timings in the Outcome. **Not met as written:** −53% against 059's sampled `-short`, while comparing every viewer instead of a sample; −82% against the same matrix untraced. See the Outcome.
- [x] `verify`'s cross-check passes on the full matrix, and the bypass test shows it failing on an untraced input.
- [x] `mise run mutants` passes. `check` kills every mutant `verify` kills, at 20 seeds.

## Outcome

Done 2026-12-03. After each change step, `check` now skips each comparison whose read traces still hold, and `verify` proves the skip by cross-checking every comparison it would have skipped. That made every viewer affordable, so the viewer sample is gone: `check` compares every viewer at every step. Under `-short`, change-step requests fell from 56,624 to 26,437 (−53%), at the same `check` time. That misses the card's 75%, which assumed the sample's matrix. On the same every-viewer matrix untraced (`verify`'s 147,758), the fall is −82%.

`verify`'s cross-check passes on the full matrix and on the exhaustive one. The bypass test, `TestCrossCheckCatchesAnUntracedInput`, shows it failing on an untraced clock input. `mise run mutants` passes, and `check` kills every mutant `verify` kills (27 realistic, 2 adversarial) at every one of the 200 seeds scored. See [api-agreement.md](../../docs/api-agreement.md#read-traces), [projection.md](../../docs/state.md#read-traces) and [mutation.md](../../docs/mutation.md).

**How traces work.**

- **SQL** (`internal/projection/trace.go`, `conn.go`, `stmts.go`).
  - The read path's statement cache marks each statement's context. The connection then wraps the driver's rows, below `database/sql`.
  - Each row is hashed as `Next` returns it (FNV-128 of the typed values). On `Close`, the statement text, its arguments, the row hashes and whether the rows were read to the end go into the request's trace. This is 062's layer, so nothing runs twice, and a `QueryRow` records one row.
  - Anything else that happens while a request is traced makes its trace incomplete: a statement outside `Projection.Read`, a write other than the read clock's, a failed statement, or events applied by `Read`.
  - `Projection.Rows` runs one statement as the read path does and hashes every row, which is what a trace is verified against.
  - When no trace is set, a statement costs one atomic load more.
- **The memo dependency** (062). `prproj.Memo` lives in the request's context. A comment it answers the second time therefore came from rows that the same request's trace already holds. `TestTraceRecordsTheCommentMemo` shows this: a comment read twice records the same statements as one read, and an edit to the comment stops the trace holding.
- **Go-side inputs** (`internal/twin/trace.go`).
  - The server reaches the clock and budgets only through `twin.Clock` and `twin.Limits`. A forbidigo rule bans `clock.Clock` and `ratelimit.Limiter`/`Clocked` methods in `internal/github` and `internal/server` (tests excluded). Each read is recorded as a condition:
    - `Clock.Before(at)` as "now is before at" (REST's version selection now asks that);
    - `Clock.Now()` as "now is exactly this";
    - `Covers` and `Spend` as "the caller has that much left".
  - `budget.Meter` reads `Covers` first and the budget's numbers only on a refusal.
  - These make the trace incomplete:
    - a matched fault rule (`MatchFault`);
    - a budget refusal;
    - a budget shown in the body (`GET /rate_limit`, GraphQL's `rateLimit`, via `Reported`);
    - one statement returning different rows within the request.
- **Verifying** (`Twin.Verify`). Under the twin's lock, each condition is asked again and each statement runs again through a `readtrace.Seen`: the rows of each statement in one state of one pool, shared by every cell. Verdicts are cached per trace and state.
- **The harness** (`internal/github/agreement/traces.go`).
  - A cell (one viewer, subject and part) keeps the requests it asked. Each request has its trace, a SHA-256 of its status, `Link` and body, and the memo entry with the bytes. The cell also keeps what it asked of the cast (whether a name is an organisation).
  - Each change test starts with a "before the changes" pass over the base world's state, which records every cell. It costs no requests, because every pool in a process shares the base world's memo (`baseMemo`).
  - After a step:
    - if a cell's traces all hold, `check` skips it, unless the canary picks it (1 in 32, `cellfile.Canary`, from a hash of the seed and the cell);
    - if a cell runs, `check` answers each read whose own trace holds from the record (`carry`);
    - `verify` and exhaustive send everything. They cross-check skipped cells (same requests, byte-identical answers) and carried reads (same answer as the record).
  - Records evolve as `check`'s do in every tier, so the cell file's `Skip` flags are `check`'s real decisions.

**Skip rate per step** (`-short`, cells skipped / cells; held includes the canary's cells):

| Test | Step | Cells | Held | Skipped | Carried reads | Requests |
| --- | --- | --- | --- | --- | --- | --- |
| SameClock | 1 scheduled | 7,489 | 94% | 91% | 0 | 1,481 |
| SameClock | 3 at the time | 7,489 | 86% | 83% | 468 | 2,114 |
| UnderChange | 1 repository created | 7,249 | 87% | 84% | 456 | 1,839 |
| UnderChange | 2 public → private | 7,249 | 53% | 51% | 486 | 5,436 |
| UnderChange | 3 grant | 7,249 | 94% | 91% | 15 | 1,361 |
| UnderChange | 4 collaborator leaves | 7,249 | 94% | 91% | 6 | 1,287 |
| UnderChange | 5 base permission → none | 7,249 | 77% | 75% | 328 | 2,712 |
| UnderChange | 6 someone joins | 7,405 | 72% | 70% | 176 | 3,869 |
| UnderChange | 7 org profile | 7,405 | 92% | 90% | 293 | 1,162 |
| UnderChange | 8 fork | 7,657 | 93% | 90% | 315 | 1,232 |
| UnderChange | 9 PR from the fork | 7,861 | 82% | 79% | 98 | 2,992 |
| UnderChange | 10 archived | 7,861 | 97% | 94% | 9 | 948 |
| all |  | 89,412 | 85% | 83% | 2,650 | 26,437 (+15 for SameClock's `thenOnly` step 2) |

**Why requests fell less than cells.**

- **The canary costs about 5,200 requests.** A skipped cell's reads aren't in the state's memo, so a canary cell pays for all of them. A run with the canary off sent 21,224 change-step requests (−62.5%).
- **Most of the rest is precision, not real change.** I classified every request `check` sent in a dirty cell against the cell's record:
  - about 13,600 answered byte-identically, but their trace didn't hold;
  - about 5,100 really changed;
  - about 200 were new.

  The top reasons:
  - repository rows with columns the answer doesn't show (~6,300);
  - actor rows (~3,500);
  - `prproj`'s association sets, a repository's whole member set (~2,500) and collaborator set (~1,000), read whole and then looked up by author.

  Only finer reads would win those back: per-author membership queries, or column-level hashing. That is outside this card's scope.

- **400s are coarse.** A REST version error reads `Clock.Now()` for its message, so it's dirty after any clock move.

**Requests** (`AGREEMENT_STATS`, summed over the nine packages; "before" is main at a4f838b on this branch):

| Run | Requests | REST | GraphQL | Control | Memo | Change steps |
| --- | --- | --- | --- | --- | --- | --- |
| full, before | 205,826 |  |  |  |  | 147,759 |
| full, 060 | 205,846 | 124,185 | 80,643 | 1,018 | 106,270 | 147,758 |
| `-short`, before (viewer sample) | 114,691 | 74,608 | 39,093 | 990 | 34,815 | 56,624 |
| `-short`, 060 (every viewer) | 84,525 | 57,531 | 25,983 | 1,011 | 63,365 | 26,437 |

- Full asks for what it did. The extra 31,740 memo hits are the "before the changes" passes, answered by the base world's memo.
- The base-world requests that `-short` and full attribute to `TestBaseWorldAgrees` move partly to whichever change test asks first (`baseMemo`). The totals of base world plus step 0 are unchanged.
- **Duplicate verification across shards.** Per step, the processes together ran 143,817 statements to verify, of which 57,880 are distinct: each statement runs 2.5 times, once in each shard that needs it. A statement re-run is about 5% of a shard's CPU (the profile below), so sharing a record across processes isn't worth it.

**Timings.**

- The agreement packages alone, back to back at load 2 to 10 (wall, CPU):
  - main: `-short` 5.31 s and 5.27 s (57.7 s CPU), full 7.06 s and 7.19 s (84 s);
  - 060: `-short` 5.44 s and 5.48 s (59 s), full 8.33 s and 8.48 s (98.5 s).
- So `check`'s agreement time is unchanged while it compares every viewer, and `verify`'s is 18% longer for verifying and cross-checking.
- Serial cost per shard (`-cpu 1 -parallel 1`, full / `-short`): org 7.1 / 3.2, pulls 5.5 / 3.8, pull 6.5 / 3.0, reviews 6.6 / 2.8, reviewcomments 6.7 / 3.3, comments 7.0 / 3.0, issues 6.2 / 3.3, pullparts 7.1 / 3.3, the whole-suite package 2.3 / 1.5.
  - Full is about 38% dearer per shard than 059's numbers, and `-short` is about the same.
  - The spread is as even as 059 dealt it (full 5.5 to 7.1; `-short` 2.8 to 3.8, where the top is `pulls`, which is alone and can't be split).
  - So I didn't re-deal the shards. The comments in `shards.go` carry the new numbers.
- A CPU profile of a full shard shows `runtime.madvise` (heap growth) up from 1.1 s to 1.9 s of 5.7 s. Traces, records and memos are held for the whole test. Freeing a state's records once every entity has passed it would win some of that back.

**`bench.sh`** (rows in `bench-results.txt`, label "060 branch", run once). The instructions ran 18 minutes after the mutants run, starting at load 1.4. Each `load` is the 1-minute average at the end of a step, mostly from the run itself. To compare like with like, I also ran a scratch copy of the script, which writes to the scratchpad and restores from a saved copy, against a scratch copy of main and of this branch, back to back, each starting at load below 4:

|  | 059 branch (its Outcome) | main a4f838b, scratch | 060 branch (official) | 060, scratch |
| --- | --- | --- | --- | --- |
| `go test ./...` after edit | 10.2 s | 13.1 s | 13.8 s | 13.8 s |
| `go test -short ./...` after edit | 9.5 s | 11.1 s | 10.8 s | 10.6 s |
| agreement packages, full | 8.1 s | 8.2 s | 9.6 s | 10.7 s |
| `mise run check` | 11.3 s | 12.7 s | 14.6 s | 12.3 s |
| `go test ./...`, no change | 1.1 s | 1.2 s | 1.3 s | 1.2 s |

`check` and `-short` are the same as main within noise. The full agreement packages are 1.4 to 2.5 s slower.

**`mise run mutants`** (−j 2, 12m57s at load up to 36; each run took 41 to 63 s, against 059's 29 to 32 s):

```
The exhaustive matrix is 309268 cells. Requests after a change, by tier (the base world, 55045, runs whole in every tier):
  exhaustive 726325, verify 196963, check at seed 1 32444
After a change check compares verify's cells but the 76125 of 89412 whose read traces held, of which the canary compares 2321 at seed 1.

Killed of 30 realistic: exhaustive 27, verify 27, check at seed 1 27, check over 200 seeds 27.0 expected
Killed of 3 adversarial: exhaustive 3, verify 2, check at seed 1 2, check over 200 seeds 2.0 expected
```

- Every mutant's row (exhaustive, verify, check at seed 1, the 200-seed rate) is 059's. `check`'s requests after a change in the scorer's terms fell from 66,124 to 32,444, while it compares every viewer.
- The notes changed: many mutants now also fail in a change test's "before the changes" pass. That pass is outside the matrix and runs in every tier.
- **How mutants interact with traces.**
  - The scorer counts a cell as `check`'s:
    - always at step 0;
    - after a step, if it isn't skipped and didn't fail only in a carried read's cross-check (`Missed`);
    - if it is skipped, only when the canary picks it at that seed (`Canary(seed, key)`).
  - A skipped cell is marked, not counted as a kill.
  - A mutant changes code, not inputs. The request path stays deterministic in its rows and conditions, and the mutant's own traces decide the skips. So a mutant's failure in a skipped cell is one where `check` last ran the cell, or one the cross-check finds.
  - So `check` can only miss what `verify` kills through the cross-check. That is scored as `verify`'s alone, and the gate would fail on it.
  - In the mutants' runs, 6,084 skipped cells failed (20 mutants), each a failure carried from where `check` last ran the cell. No cross-check failed in any run (no "read traces held, but" message in any `.out`), and no cell is `Missed`. The per-seed check gives 100% at all 200 seeds, so at seeds 1 to 20 as well.

**The sample.** The gate shows `check` kills everything `verify` kills with every viewer, and `-short` costs the same time as the sample did. So the sample and its tests are gone:

- `sampleViewers`, `step.actors`, `-agreement.samples`, `KindSample` and `recordSamples`;
- `TestSampleCoversEveryViewerAndStep` and `TestStepActorsAreWhoTheEventsName`.

The seed now draws the canary. The scorer reads `Skip`, `Carried` and `Missed` from the cell files.

**The cross-check and the bypass.**

- `verify` and the exhaustive matrix pass with the cross-check on every step.
- `TestCrossCheckCatchesAnUntracedInput`:
  - The setup: `GET /repos/acme/api` with REST 2026-03-10 answers 400 at the epoch, and its trace records "the clock is before 2026-03-10". The test strips the trace's conditions, as a handler reading the clock behind the twin's back would leave it, then advances the clock 70 days.
  - The real trace no longer holds. The stripped one holds, every statement returning the same rows.
  - `check`'s carry answers the stale 400 from the record.
  - Sent again, the request answers 200, and the cross-check names the request and says its trace held.
- Tests at each layer:
  - `internal/readtrace` (conditions, partial reads, merging, incompleteness, `Seen`);
  - `internal/projection` (rows recorded, each incomplete case, untraced reads);
  - `internal/twin` (each Go-side input, each incomplete input);
  - `TestDriverIsModerncs` (the traced statement forwards what `database/sql` reads).

**What makes a trace incomplete**, so its cell always runs:

- a matched fault rule;
- a write during the request, other than the read clock's;
- a statement outside `Projection.Read`, or one that failed;
- events applied during the request;
- one statement giving different rows twice in a request;
- a budget refusal;
- a budget's numbers in the body.

A request with no trace (the control plane) and a changed cast answer aren't skipped either.

**Caveats.**

- **The 75% target is missed.** −53% against the old sampled `-short`, because traces are row-granular (above) and the canary is about 3%.
- **A hidden input that no step changes is still unseen.** The full matrix doesn't catch it either.
- **Each pool-state's `Seen` and the chain's records live for the whole test.** That costs heap: `verify` is 18% slower, and the mutants run took 13 minutes instead of 8½.
- **`baseMemo` is shared by every pool's state 0.** That is sound because every pool builds its twins from the same base world on the same clock (`newEnvFor`). A change test that began from another state would need its own.
- **Cell keys for the canary use the viewer kind**, as the cell file does.
