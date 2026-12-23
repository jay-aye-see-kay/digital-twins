# 183: Send deliveries

Depends on: 182

## Goal

On a manual or step clock, `POST /_twin/webhooks/deliver` sends what is owed to a real HTTP server, one at a time with the twin unlocked, records each answer, and says when all is settled.

## Context

The heart of [the design](../../docs/webhooks.md#sending-and-settling), and the twin's first outbound call. `Twin.Exclusive` is one mutex; `internal/server`'s `exclusive` holds it for a whole API request, so this handler must not run inside it.

## In scope

- `webhook_delivery_attempted` in a new harness domain, `internal/eventlog/hookdomain`, `Unstepped`: the delivery, `status`, `status_code` when there is one, `duration`, response headers and body (up to 1 MiB; a longer one is marked as cut). It can't be scheduled. One naming a delivery that doesn't exist fails the load by name, as does a second for the same delivery.
- The sender: lock, take the oldest due and mark it in flight, unlock, POST, lock, append. Client cancelled: the delivery goes back to `owed`, nothing recorded.
- [The request](../../docs/webhooks.md#the-request) exactly: headers, both signatures over the sent body, `json` and `form`, the 25 MB cap. `X-GitHub-Hook-Installation-Target-Type` is left out (W1).
- [Outbound access](../../docs/webhooks.md#outbound-access): loopback after resolving, checked at the dial, `-webhook-allow` and its variable, no proxy, no redirect; `blocked`.
- `deliver` with `max` and `from_sequence`, its 409s, `settled`, `next_due`; the `attempted`, `in_flight` and `blocked` states.
- `status` and `status_code` for 2xx, 4xx, 5xx, refused and unresolved ([time and failure](../../docs/webhooks.md#time-and-failure)).

## Out of scope

The wall clock and `wait` (188: until then `deliver` on a wall clock is refused by name), the deliveries API (189), faults (190).

## Done when

- [ ] A workflow test with an `httptest` consumer that checks the signature with its own code and, **inside its handler**, makes an installation token and calls the API; one `deliver` ends settled. It uses `installation` events only, unless 184 has landed.
- [ ] A handler that causes another delivery (through `/_twin/events` until 184 lands, since no API write causes an `installation` event): the new one is sent by the same `deliver`, after it. An App that always causes another stops at `max`, `settled` false.
- [ ] Replaying the saved log calls nobody (the consumer fails the test if called) and gives the same `GET /_twin/webhooks`; `from_sequence` calls it again for what had no attempt.
- [ ] Refused, 500, cancelled, and a target not allowed (no packet sent) each have a test. The published signature example is one. `go test -race` on these passes.
- [ ] Registered in `cmd/contracts/main.go`.
- [ ] `docs/webhooks.md`, and [server](../../docs/server.md)'s control plane, flags and "One mutex".
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 184, 185, 186 or 187 (this card is the sender, theirs the payloads).
