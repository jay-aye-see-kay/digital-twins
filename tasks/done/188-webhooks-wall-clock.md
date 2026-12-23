# 188: Deliver by itself on a wall clock, and wait

Depends on: 183

## Goal

`github-twin -clock wall` calls the App by itself, as GitHub does, so a developer can run an App against it; and a test in any mode can wait for quiet or for an event without sleeping.

## Context

[Driving it](../../docs/webhooks.md#driving-it). This is the twin's only goroutine, so [server](../../docs/server.md)'s "no goroutines of its own" changes. Timers are banned outside `internal/clock`.

## In scope

- One background sender on a wall clock, on 183's send step. It wakes when a delivery becomes due (an append, or a due time passing, which also releases scheduled events) and stops with the server: a delivery in flight at shutdown is cancelled and stays owed.
- The 10 second timeout, a real timer inside `internal/clock`, `timed out` with a duration of 10.
- `POST /_twin/webhooks/wait`: `settled`, or `until` an event type after a sequence; its own timeout; it holds no lock. On a manual or step clock it waits and sends nothing.
- `deliver` on a wall clock is a 409 that names `wait`.
- A broken twin ends both with its cause.

## Out of scope

Several deliveries in flight; a flag for the mode (there is none, by decision).

## Done when

- [x] A workflow test runs the real command on a wall clock with a consumer that answers 202 and works in the background: `wait` with `until`, then `settled`. No sleeps, no polling.
- [x] A consumer that hangs is timed out and the next delivery is sent. The test injects a short limit rather than taking 10 s.
- [x] Shutdown with one in flight leaves no goroutine, and the saved log owes nothing it shouldn't. `go test -race` passes.
- [x] Registered in `cmd/contracts/main.go` (`cmd/github-twin:`).
- [x] `docs/webhooks.md` "Driving it", and server's concurrency section.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 185, 186 or 187. Not with 189 or 190: all three change `internal/webhook`'s sender or outbox.

## Outcome

`github-twin -clock wall` calls the App by itself, and `POST /_twin/webhooks/wait` waits for quiet or for an event on any clock. Everything about GitHub here is believed. How it works is in [webhooks](../../docs/webhooks.md#driving-it), with commands to run an App against it, and [server](../../docs/server.md#concurrency).

**Built**

- `Twin.KeepDelivering` (`internal/twin/deliver.go`): 183's send step in a loop, asleep while nothing is due. The command runs it on a goroutine and waits for its end before it closes the twin. It wakes at every event, at one scheduled, and by a timer when the next delivery or scheduled event is due.
- `Twin.Wait` (`internal/twin/wait.go`) and its endpoint. It sleeps on the same signal (`changes` and `wake`) and doesn't poll.
- `internal/clock/timer.go`: `Timers`, which a test replaces through `twin.Config.Timers`, `Limit`, and `Clock.RealUntil`.
- `timed out` in `hookdomain`, with a duration of 10 and no status code. The control plane's reason names W3.
- `twintest.KeepDelivering`, which runs the sender in a test.

**Decisions**, each in [webhooks](../../docs/webhooks.md)

- `wait` for `settled` is a 409 as soon as a delivery is `blocked`, naming the target and `-webhook-allow`: it can never settle. A 200 would have to say `settled: false`, which a test may not look at, and a timeout would hide why. `until` isn't held up by one.
- `until` needs both `type` and `after`: a default of "from now" would miss what has just come. A type the log doesn't have is a 422, not a wait that can only time out.
- The 408 has the whole answer besides its message, as things stood then.
- A timeout's duration is always 10, not the clock's difference, which whole seconds can make 11. The log refuses another.
- An answer is whole or isn't one: a status whose body doesn't end in 10 seconds is a timeout.
- A delivery hung up on at shutdown has nothing recorded. In the saved log it is `past`, like any with no attempt. A wall clock has no `deliver`, so no `from_sequence`: there a redelivery (card 189) is the only way to send it.
- A twin that breaks ends the sender and is still served, to say so. Any other failure of the sender, of which none is known, stops the command.

**Tests**

- The command, for real: `TestConsumerReviewsOnAWallClock` (the contract) and `TestStoppingHangsUpOnTheApp`, which also covers a running `deliver` that SIGTERM ends, on a step clock, and looks for goroutines left behind.
- Against a real App server: `TestWebhookTimesOut` (the second contract), `TestStoppedInFlight`, `TestConcurrentDeliveries`, `TestWaitAnswers`. The 10 seconds are passed by the test by hand, not by a short limit: a short one could time out a healthy delivery on a busy machine. The test checks that 10 seconds were asked for.
- In `synctest` bubbles, where a leaked goroutine fails the test: `internal/twin/wait_test.go` and `internal/clock/timer_test.go`.

**Tests changed**: no expectation. `serveEventsAs` in `internal/server`'s tests is split, so that a test can give the clock. `deliver` on a wall clock was a 409 already; only its words changed.

**Agreement suite**: nothing it selects, samples or skips changed.

**For card 189**

- A redelivery needs nothing for its driver: the event that makes it owed wakes the sender and the waits.
- A timed-out attempt has a status, no code, no response, and a `Reason` that names W3.

**For card 190**

- The sender sleeps until `Outbox.NextDue`. If `Take` holds back a delivery that is due already, as `reorder` may, `NextDue` must not name it, or the sender spins.
- `delivery_timeout` can record `hookdomain.TimedOut`, whatever the clock says.
- `Settled` needs `dropped`, or a wait never ends.

**For card 192**

- On a wall clock: `seq` from `/_twin/status`, the change, `wait` `until` the event that ends the App's work, then `wait` for `settled`. An App that works before it answers must do so in 10 real seconds.
