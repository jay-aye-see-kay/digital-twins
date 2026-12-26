# 297: The engine takes its domains

Depends on: none

## Goal and scope

The lock, the append function, the clock's control, the schedule's release and the generic half of `/_twin` (status, events, clock, dropped, blobs, faults, consistency), in a package that imports no domain of GitHub's. `internal/twin` becomes GitHub's use of it and keeps its callers. The harness's actor comes out of `orgdomain`. A lint rule: the engine imports no twin, `internal/buildkite` nothing of GitHub's, and the reverse.

Files it is likely to touch: `internal/twin`, `internal/server` (`control*.go`), `faultdomain`, `consistdomain`, `hookdomain`, `.golangci.yml`, `docs/server.md`, `docs/event-log.md`.

## Context

Card E1 of [Buildkite cards](../backlog/buildkite-cards.md), and seam 1 of [the CI plan](../../docs/ci-plan.md#what-would-be-one-piece-of-engine). An npm twin would stand on it too. Needs no account.

## Done when

- [x] A test builds a twin of one toy domain on the shell, appends, moves the clock and reads `/_twin/status`.
- [x] No test of the GitHub twin changes.
- [x] The lint rule fails on a deliberate import.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**`internal/engine` is the shell, and `internal/twin` is GitHub's use of it.** What each has, and what a twin gives, is in [the server doc](../../docs/server.md#the-engine). `internal/engine/control` is the `/_twin` every twin has; `internal/server/control*.go` keeps GitHub's faults, consistency, limits and webhooks. The callers of `internal/twin` didn't change.

**The toy** (`internal/engine/control/toy_test.go`) is a doorbell service with nothing of GitHub's: a domain with a deadline, a projection, an API that writes, a fault rule, a setting, and something owed beside the projection. It appends both ways, moves the clock, has a scheduled event released and one dropped, reads `/_twin/status`, and its saved log loads to the same bytes.

**Decisions**

- `engine.New` returns the `Shell`, for anybody, and `Held`, for the package that makes the twin: the append function and the lock can't be reached through the twin.
- The engine has the endpoints of faults and consistency (`control.Causes`, `Clears`, `Reads`), not a rule's or a setting's words. `faultdomain`, `consistdomain` and their projections stay GitHub's: their effects and delays are.
- The harness's actor is one constant, `eventlog.HarnessActor`, not a parameter as the plan had it: no twin needs another. `orgdomain.HarnessActor` is now the same constant, left for its many users and for cards in flight.
- That only the twin records an event is the payload's to say (`eventlog.SelfRecorded`), so the engine needn't know webhooks.
- Images (`twin.Image`) and read traces' SQL and clock moved with the shell. The rate-limit budgets, the random draws, the fault counts, `Deliver`, `KeepDelivering` and `Wait` didn't.

**The lint rule** is three depguard lists. Each was tried by a deliberate import and failed it: the engine (a file and a test) importing `faultdomain` and `ratelimit`, `eventlog` importing `ids`, `internal/buildkite` importing `orgdomain` and `internal/github/urls`, and `internal/domains` importing `internal/buildkite`. The probes were removed. `internal/projection`'s own tests are left out, as they use `orgdomain`.

**Tests.** No expectation changed. Edited for the move or for lint: `blobs_test.go` moved with its code and uses a payload of its own in place of `UserCreated`; `image_test.go` calls `Events()`; one handler in `server_test.go` names its context. Four `nolint`s in the registries were no longer needed, and are gone.

**Wording that changed**, in no test: the refusal of an event only the twin records, and of an image of a twin that has more than its log.

**No rule of GitHub's or Buildkite's was added**, so there was no page to read and no label to give. Nothing changes what the agreement suite selects, samples or skips.

**For later cards**

- E2: the outbox plugs in by `Around`, `Admit` and `Held`. The wall clock's goroutine is still `KeepDelivering`, so a twin without an outbox releases what is due only at a request.
- E3: a rule's window and counts (`faultdomain.Rule`, `faultproj.Counts`) are still GitHub's. Runner rules are their second user, and the time to share them.
- K1 and K2: `internal/buildkite` and `cmd/buildkite-twin` may import the engine and `internal/genfile`, and nothing else of the module. A command that serves both twins needs its own exception in `.golangci.yml`.
- K2: the 32 MB cap on a body is the server's (`limitBody`), not the control plane's.
