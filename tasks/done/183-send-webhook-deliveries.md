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

- [x] A workflow test with an `httptest` consumer that checks the signature with its own code and, **inside its handler**, makes an installation token and calls the API; one `deliver` ends settled. It uses `installation` events only, unless 184 has landed.
- [x] A handler that causes another delivery (through `/_twin/events` until 184 lands, since no API write causes an `installation` event): the new one is sent by the same `deliver`, after it. An App that always causes another stops at `max`, `settled` false.
- [x] Replaying the saved log calls nobody (the consumer fails the test if called) and gives the same `GET /_twin/webhooks`; `from_sequence` calls it again for what had no attempt.
- [x] Refused, 500, cancelled, and a target not allowed (no packet sent) each have a test. The published signature example is one. `go test -race` on these passes.
- [x] Registered in `cmd/contracts/main.go`.
- [x] `docs/webhooks.md`, and [server](../../docs/server.md)'s control plane, flags and "One mutex".
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 184, 185, 186 or 187 (this card is the sender, theirs the payloads).

## Outcome

On a manual or step clock, `POST /_twin/webhooks/deliver` calls the App: what is due, one at a time, what its own handlers cause included, with the twin unlocked, each answer recorded as `webhook_delivery_attempted`. Everything new is believed or the twin's own choice; how it works is in [webhooks](../../docs/webhooks.md#sending-and-settling).

**Built**

- `internal/eventlog/hookdomain`: the event, `Unstepped` and a new marker, `eventlog.Unscheduled`: `Append` and `Load` refuse one dated after the clock's now. `internal/projection/hookproj` is its module, which keeps nothing, since every type needs one.
- `internal/webhook`: `sender.go` (the one outbound call), `target.go` (`-webhook-allow`), `sending.go` (`Take`, `PutBack`, `Block`, `OweFrom`, and an attempt put with its delivery), `Settled`.
- `internal/twin/deliver.go`: `Twin.Deliver`. `twin.Config.WebhookAllow`, the flag and its variable, and the control endpoint.
- Tests: six contracts; the sender's outcomes, certificates, 1 MiB cut and dial check with an injected resolver and dial; the load's refusals.

**Decisions**, each in [webhooks](../../docs/webhooks.md)

- Whether an attempt's delivery exists is known only to the outbox, so the outbox checks it as the log loads. Live, only the sender may record one: `POST /_twin/events` refuses it, as an observer's refusal would break the twin.
- `Date` is left out of the recorded response: it is the consumer's real clock, and would make every run's log differ.
- A 3xx is recorded with no `status` (W4). So is a connection that ends with no HTTP response or fails in an undocumented way, with no code either: a new question, **W20**, added to the [capture idea](../backlog/capture-app-webhooks.md).
- A certificate that can't be verified has the troubleshooting page's own words, which the design's list lacked; `insecure_ssl` turns the check off.
- The sender resolves the name, checks each address and connects to the one it checked. It uses a transport, not a client: no redirect, proxy, cookie, credential from the URL, reused connection or second try.
- A `blocked` delivery isn't tried again in the same twin. The cure is a restart from the saved events with the target allowed, and `from_sequence`.
- `delivered`, `withheld` and `blocked` in the answer leave out requests and responses, which `GET /_twin/webhooks` has.

**Tests changed**: `internal/domains`' `TestAllBuildsAFreshLogAndFreshStateEachTime` counts five domains, not four, as there is a new one. `cmd/github-twin`'s two option tests gained the new flag. The new event type is on the list of those reviewed against REST's constants (`rest/constants.go`), which a test asks for. No other expectation changed. The webhook configuration contract no longer says that nothing is delivered.

**Agreement suite**: nothing it selects, samples or skips changed.

**For card 188**

- `Twin.nextDelivery` and `Twin.send` are the send step, `startDelivering` and `stopDelivering` the claim on being the one sender. A background sender is their second caller; `ErrWallClockDelivers`' message should then name `wait`.
- `Sender.Send` fails with the context's cause when it ends. A timeout must become an attempt instead: add `timed out` to `hookdomain`'s statuses and to `validate`, with no `status_code` (W3).
- `Sender.Send` classifies nothing when the context has ended, so tell the 10 s limit from a shutdown by its cause.
- `blocked` deliveries leave `settled` false for good, so `wait` for `settled` would always time out: decide what it says.

**For card 189**

- `Delivery.Attempt` has the response, status, code, duration and time. `Delivery.Reason` on an attempted one names W4 or W20: refuse those by name, not only W3 and W4.
- The recorded response has no `Date`, which GitHub's `response.headers` surely shows: say so in the doc, or leave it out by name.
- `webhook_redelivery_requested` has the problem the attempt had: the domain can't tell that a delivery exists, and an observer's refusal breaks the twin. Check it against the outbox before the append, in `/_twin/events` too (`recordedOnly` in `Twin.Append` is where the attempt is refused).
- Deliveries must stay in the order of their IDs: `Outbox.find` searches by halves.

**For card 190**

- `Outbox.Take` sends by `Due`, then ID, so `delay` is a later `Due`. `reorder`'s "when nothing else is due" needs a rule there. `Settled` needs `dropped`.
- `connection_failed` can record what a refused connection does without calling `Send`.
