# 182: Derive and render deliveries

Depends on: 181

## Goal

Every event says which deliveries it owes, each with its frozen payload, visible on the control plane. Nothing is sent. `installation`, `installation_repositories` and `ping` are the first events served.

## Context

[The decision](../../docs/webhooks.md#the-decision), [replay](../../docs/webhooks.md#replay), [payloads](../../docs/webhooks.md#payloads) and [events](../../docs/webhooks.md#events). This is the frame the payload cards (184 to 187) fill in, so its registration has to let two of them work at once.

What the code gives you:

- `eventlog`'s `admit` runs the observers before `domain.Apply` and before the event is in `l.events`. An observer that calls `Projection.Read` would call the bound release and re-enter the log. So add a pinned read: for the length of a function the projection reads at a given time and releases nothing.
- An observer subscribed **before** the projection still reads the old state, and one **after** it the new.
- `twin.New` rebuilds the projection in one go. With a hook configured, load event by event through the same two observers, so a `past` delivery has its payload.
- REST representations are unexported methods of `rest`'s `*service` and `*exchange`. Rendering lives in that package, behind an exported renderer the twin is given in its `Config` as an interface (`internal/twin` doesn't import `rest`). Its exchange has no request: the App's bot as viewer, version `2022-11-28`, and an API origin.
- The origin is `-api-url`, else the listening address, so `cmd/github-twin` must listen before it builds the twin.

## In scope

- `internal/webhook`: the outbox (a delivery's ID, GUID, cause, App, installation, event, action, hook config as it was, headers, body, due time, state and reason), a pure function of the log, the origin and where the load ended. `ids` gets the GUID.
- The catalogue: a row for every event type (deliveries, `withheld` with a reason, or none with a reason), **one file per webhook event family** and a one-line registration each. A test fails for a type with no row. Until their cards, the later families are `withheld`, "not built".
- Who gets a delivery: active, subscribed or automatic, installation reach and permission at the cause.
- The envelope, and the payloads of `installation` (`created`, `deleted`, `new_permissions_accepted`), `installation_repositories` (`added`, `removed`) and `ping`.
- Schemas: a gen step trims the served events' `x-webhooks` bodies and the schemas they reach, without descriptions and examples, from the pinned description into a committed file. It is about 650 kB for the whole slice, and less at first. The events come from a union-merged text list, which goes in the task's `sources`. A helper validates every payload rendered in any test, with the one list of left-out fields and reasons.
- `GET /_twin/webhooks`, with the states this card can make: `owed`, `past`, `withheld`.

## Out of scope

Sending (183), and every other payload. A twin with no App webhook must do no extra work: check the load time of the base world before and after.

## Done when

- [ ] A workflow test: install, change repositories, accept permissions and uninstall over the control plane; the owed deliveries have the right payloads, order and GUIDs, all valid against GitHub's schemas; a replay gives byte-identical ones, all `past`.
- [ ] A payload with old state (`installation` `deleted`) is right, and a late read still shows the moment of the cause.
- [ ] A type with no catalogue row, and a payload that breaks its schema, each fail a test: tried by breaking one.
- [ ] `docs/webhooks.md` updated where the build differs, with how to add an event; [event-log](../../docs/event-log.md) and [projection](../../docs/projection.md) link to the catalogue step and the pinned read.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

No contract yet: a consumer sees nothing until 183.
