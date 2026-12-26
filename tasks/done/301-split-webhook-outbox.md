# 301: The outbox apart from GitHub's payloads

Depends on: 297

## Goal and scope

`Outbox`, `Sender`, the attempt's event, faults on a delivery, and `/_twin/webhooks` with its `deliver` and `wait`, behind an interface a twin implements: which events owe which calls, to where, with what bytes and headers, and what a failure leads to. GitHub's families and catalogue are its implementation.

Files it is likely to touch: `internal/webhook`, `internal/twin/deliver.go`, `docs/webhooks.md`.

The engine's seam for it is `Config.Around`, `Config.Admit` and `Held` (card [297](../done/297-engine-takes-domains.md)).

## Context

Card E2 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Every webhook test passes unchanged.
- [x] A toy rule in a test owes a call with its own signature header, and its attempt is recorded and replayed.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**`internal/engine/outbox` is the generic half, and `internal/webhook` is GitHub's rules for it.** What each has, and what a twin gives, is in [the server doc](../../docs/server.md#the-outbox). The callers of `internal/twin` didn't change.

**The first box isn't ticked, as two test files were edited**: every webhook test passes and none expects anything else, but five tests touched what moved.

- `internal/webhook/sender_test.go` and `fault_test.go` build an `outbox.Call` where they built a `Delivery`, and a helper makes GitHub's attempt of the outcome. The statuses, codes, headers and bodies they want are the same.
- `TestReorderedTurns`, `TestOutboundAccess` and `TestParseTargetsRefuses` moved with their code, with the same tables. The first has fault rules of its own now, so `TestDisturb` is new, for GitHub's.
- `internal/server`'s tests decode `/_twin/webhooks` into types that were the server's and are now the tests' (`webhook_json_test.go`).

**Held byte for byte.** Beside the suite, a throwaway test (not committed) ran each of the ten stories with an App's, three repositories' and two organisation webhooks, all six fault effects, a delay, redeliveries, a blocked target, refused bodies, a replay and `from_sequence`, and wrote down every answer, saved log and request received, 72 MB. Before and after are the same but for one thing: the 400 for a body that isn't an object quotes a Go type's name, which was `server.deliverRequest` and is `outbox.deliverRequest` (and `waitRequest`). A twin made without a payload renderer, which no command makes, now answers 501 for a bad body too, where it was a 400 or 422.

**Decisions**

- The interface is two methods: `Rules.Owes(event)`, the calls an event causes, and `Rules.Attempt(call, outcome)`, the event that records one. Retries need no setting: an attempt is an event, and `Owes` is asked about it.
- The attempt's event is the twin's own type. `webhook_delivery_attempted` has GitHub's words and its 502, which another service's log shouldn't. The engine has an `Outcome` with neither, and knows the event by an interface that makes it self-recorded, unscheduled and unstepped.
- Attempts and redeliveries are now taken after the projection's tick, not before it. Neither event changes a table the outbox reads.
- The engine does what a fault's effect says; which calls it hits is the twin's rule. The six effects are named in `faultdomain` and in the outbox, and `TestDisturb` holds them together.
- `/_twin/webhooks` is one path for every twin, and one outbox holds all of a twin's kinds of calls.
- `Sender`'s `Lookup`, `Dial` and `Roots` are exported, for tests in other packages alone.

**The toy** (`internal/engine/control/toy_outbox_test.go`): the doorbells send a chime a webhook signed over a time and the body, and an API a call with a token; a chime that fails is tried once more, later. Its log replays to the same bytes and calls nobody. It runs on a step clock and on a wall clock, with rings from several goroutines.

**The lint rule** covers the package, as it is under `internal/engine`: importing `hookdomain` there was tried and refused.

**The race detector** passed on the engine, the outbox, `internal/twin`, `internal/webhook`, `cmd/github-twin` and `internal/server`'s webhook tests.

**No rule of GitHub's or Buildkite's was added**, so no page was read again and no label changed. No saved log or seed stops loading, so `v0.0.9.md` has nothing of this. Nothing changes what the agreement suite selects, samples or skips.

**For later cards**

- A3: GitHub's families, catalogue, `Tick` and `Owe` are where they were. `Outbox.after` is `Owes`.
- K9: declare the attempt's event with `AttemptOf`, and a domain that refuses a second attempt; the outbox refuses one that has no call. Each call needs `Due`. How long Buildkite waits for an answer isn't in its design: `Config.Timeout` needs a value and a label.
- K9 and the link: whether a new due time or an attempt follows a failure is one case in `Owes`. Settling two twins' outboxes at once is still the link's card.
- `-webhook-allow` is in the engine's message for a blocked target, so each twin's command should call its flag that.

**After a review**: an outbox without a timeout or a clock is refused (it recorded every call as timed out), and a call with no `User-Agent` is sent with none, where Go added its own. What Buildkite's statuses lack is in [its cards](../backlog/buildkite-cards.md#not-carded-and-why).
