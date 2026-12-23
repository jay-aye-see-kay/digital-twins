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

- [ ] A workflow test runs the real command on a wall clock with a consumer that answers 202 and works in the background: `wait` with `until`, then `settled`. No sleeps, no polling.
- [ ] A consumer that hangs is timed out and the next delivery is sent. The test injects a short limit rather than taking 10 s.
- [ ] Shutdown with one in flight leaves no goroutine, and the saved log owes nothing it shouldn't. `go test -race` passes.
- [ ] Registered in `cmd/contracts/main.go` (`cmd/github-twin:`).
- [ ] `docs/webhooks.md` "Driving it", and server's concurrency section.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 185, 186 or 187. Not with 189 or 190: all three change `internal/webhook`'s sender or outbox.
