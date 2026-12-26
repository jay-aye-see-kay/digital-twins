# 297: The engine takes its domains

Depends on: none

## Goal and scope

The lock, the append function, the clock's control, the schedule's release and the generic half of `/_twin` (status, events, clock, dropped, blobs, faults, consistency), in a package that imports no domain of GitHub's. `internal/twin` becomes GitHub's use of it and keeps its callers. The harness's actor comes out of `orgdomain`. A lint rule: the engine imports no twin, `internal/buildkite` nothing of GitHub's, and the reverse.

Files it is likely to touch: `internal/twin`, `internal/server` (`control*.go`), `faultdomain`, `consistdomain`, `hookdomain`, `.golangci.yml`, `docs/server.md`, `docs/event-log.md`.

## Context

Card E1 of [Buildkite cards](../backlog/buildkite-cards.md), and seam 1 of [the CI plan](../../docs/ci-plan.md#what-would-be-one-piece-of-engine). An npm twin would stand on it too. Needs no account.

## Done when

- [ ] A test builds a twin of one toy domain on the shell, appends, moves the clock and reads `/_twin/status`.
- [ ] No test of the GitHub twin changes.
- [ ] The lint rule fails on a deliberate import.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
