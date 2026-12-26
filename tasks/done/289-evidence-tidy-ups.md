# 289: Two tidy-ups of the evidence

Depends on: 287

## Goal

A capture script's change is never hidden by a cached test, and no declaration explains what it wasn't written for.

## In scope

- **Cached capture tests**: a test that runs a script of the repository's is run again when that script, or a file it reads, changes. Look for every such test, not only the capture ones.
- **The `web-flow` declaration** ([note](../backlog/web-flow-account.md), its third point): `causeWebFlowAccount` goes, and the two values it still matches, `git-rest` 630 and 636, go to `causeOutsideAccount`, whose steps are named. If the report shows that it covers anything else, say what.
- The backlog notes lose what is done.

## Out of scope

- Any change to what the twin answers, any edit to a capture or recording, and the rest of the `web-flow` note.

## Done when

- [x] For each test found, a harmless edit to its script makes `mise run t` run it again, shown and then undone.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, with the same totals but for the values that change cause.

## Outcome

**Cached tests.** Go keys a test's result on what the test binary itself opens, so `internal/testinput` opens, in the test, what its script will read: `Files` for files and directories, and `Built` for the packages a script builds with `go` (from `go list -deps`). The rule is in [how the checks run](../../docs/tools-and-shipping.md#how-the-checks-run).

Every `exec` in a `_test.go` file, and every mention of `scripts/`, was read. Three test files run a script of the repository's:

| Tests | Now run again when these change |
| --- | --- |
| `scripts/capture/registries_test.go`, all 7 | anything in `scripts/capture/` or `config/`; `TestRegistryRedaction`, which runs jq alone, `registry.jq` |
| `scripts/capture/plans/plans_test.go`, all 4 | anything in `plans/`, `scripts/capture/` or `config/`; the three docs whose questions `list.sh` reads; for the rehearsal, `base.jsonl` and the Go code of the twin and `app-key`, which `dry-run.sh` builds |
| `TestGhDifferential` | `scripts/gh-differential.sh`, and the Go code of `cmd/fidelity` (the lab's seed) and of the twin, which it builds |

- **Shown** for each of the 12 tests, 25 edits in all (at least one of each kind of file above): `(cached)`, then a comment or a blank line appended and the test run, then undone and `(cached)` again. With the old test file, an edit to `gh-differential.sh` left `TestGhDifferential` cached.
- **Decided**: whole directories, not lists of files, so that a script sourced later is covered; the cost is that an edit to any script there runs those packages again (about 15 s). Go code that a script builds counts as a file it reads, so the rehearsal (about 8 s) and, for a change to `internal/fidelity`, `TestGhDifferential` (about 17 s) run again more often than before.
- `TestNoted` checks what is told to go test, not go's use of it.

**The declaration.** `causeWebFlowAccount` is gone. It covered nothing but `git-rest` 630 `body[2].committer` and 636 `body[0].committer`, both `helli33` for committer@example.com in the recording. 636 joined `causeOutsideAccount`'s steps; 630 has a declaration of its own, so that `body[2]` is explained at no other step. `anyGitHubCommit`, which the signature's declarations still use, no longer speaks of the account.

`mise run fidelity` before and after, in `git-rest` (values, then divergences):

| Cause                            | Before | After  |
| -------------------------------- | ------ | ------ |
| the account outside the test org | 114, 6 | 152, 8 |
| the web-flow account             | 38, 2  | none   |

The total is the same: 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained). As the new cause is one with nothing to fix, 38 values of the milestone that `git-rest` belongs to go from fixable (405 to 367) to nothing to fix (120 to 158). Declarations that name no steps: 20 to 19, of 174.

**Found**: [the example reviewer's test](../backlog/example-reviewer-cached.md) has the same gap for a Go program, not a script: left.

No existing assertion changed. The card doesn't change what the agreement suite selects, samples or skips.
