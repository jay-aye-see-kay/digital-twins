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

- [x] A workflow test: install, change repositories, accept permissions and uninstall over the control plane; the owed deliveries have the right payloads, order and GUIDs, all valid against GitHub's schemas; a replay gives byte-identical ones, all `past`.
- [x] A payload with old state (`installation` `deleted`) is right, and a late read still shows the moment of the cause.
- [x] A type with no catalogue row, and a payload that breaks its schema, each fail a test: tried by breaking one.
- [x] `docs/webhooks.md` updated where the build differs, with how to add an event; [event-log](../../docs/event-log.md) and [projection](../../docs/projection.md) link to the catalogue step and the pinned read.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

No contract yet: a consumer sees nothing until 183.

## Outcome

Every event now says what it owes each App's webhook, with its payload and signed request frozen, at `GET /_twin/webhooks`. Nothing is sent. Everything new is believed; how it works is in [webhooks](../../docs/webhooks.md), and how to build the next payload in [adding an event](../../docs/webhooks.md#adding-an-event).

**Built**

- `internal/webhook`: the outbox, the catalogue (a file for each of the 13 families, `silent.go` for the types no webhook announces), who gets a delivery, and the request. `twin.New` fails, naming the type, if one has no row.
- `rest.NewPayloads(origin)`: the renderer, with the envelope for events about a repository too (tested, used by none yet), and the payloads of `installation`, `installation_repositories` and `ping`.
- `internal/webhook/webhooktest`: the schemas (`gen:webhooks`), the validator, `omitted.txt`, and `Checked`, which validates what a test renders. A test fails if another test makes a renderer without it.
- `Projection.Pinned`, `ids.WebhookGUID`, `ids.InstallationNode`, `orgproj.Reader.InstallationCredential` and the reads beside it.
- `cmd/github-twin` listens before it builds the twin, whose address is in the payloads' URLs.

**Decisions**, each in the doc

- A rule has two halves, one on the world before its event and one after. A payload is rendered whole on one side; one rendered after can carry values read before.
- The validator is stricter than JSON Schema: a field the schema doesn't have fails, and so does an optional one that is missing and not in `omitted.txt`.
- A payload is read as the installation, not as the App's bot, which reaches all of its installations. So an installation of an App with a webhook has its own rows in `repo_permissions`, as a token does.
- A `past` delivery that couldn't have been made keeps its reason, and its state is `past`.
- An event whose actor is the harness is `withheld`: it has no `sender`.
- Withheld with new open questions: an installation that only loses permissions (W17), a change of selection that adds no repository (W18), a repository made or deleted under an installation (W19). They are in the [capture card](../backlog/capture-app-webhooks.md).
- `requester`, `installation.node_id` and the order of members follow published samples of real payloads ([sources](../../docs/webhooks.md#sources), S12), as neither the docs nor the schemas settle them.

**Load time of the base world** (`twin.New`, mean of 4 runs of 20): 127 ms before; 119 ms after without a renderer and 116 ms with one, as the command has. The seed is now applied event by event to the projection's own database, not to a second one that replaces it.

**Tried by breaking**: taking `reaction_added` out of the catalogue failed the tests of `internal/webhook` and `internal/twin`, naming it, and a `ping` with a wrong `name` and `app_id` failed the two workflow tests run that render one, naming both fields.

**Tests changed**: no expectation. `serveEvents`, a helper of `internal/server`'s tests, now gives its twin a checked renderer.

**Agreement suite**: nothing it selects, samples or skips changed.

**For card 183**

- [The request](../../docs/webhooks.md#the-request) is done: headers, both signatures, `form` and the 25 MB cap. Post `Delivery.Headers` and `Delivery.Body` as they are.
- `Outbox` has only `owed`, `past` and `withheld`. `from_sequence` must leave a `past` delivery with a `Reason` unsent.
- `webhook_delivery_attempted` needs a reason in `silent.go`. An attempt appended by the sender goes through both observers, as any event does.
- In `internal/server`'s tests, `serveEvents` puts the server's own address in the payloads, and `serveEventsAs` another's, for a replay to the byte.

**For cards 184 to 187, and 191**

- Files: `internal/webhook/family_<event>.go`, `internal/github/rest/payload_<event>.go`, `events.txt`, `omitted.txt`, the regenerated `schemas.json`, and a line in `payloadBuilders`. On a conflict in `schemas.json`, take either side and regenerate.
- The unbuilt families list every event type that may cause them, generously: an `issue_labeled` on a plain issue lists a withheld `pull_request`. Replace the list, don't trust it.
- A new event type (186's `check_run_action_requested`, and any the branch protection cards add) needs a row, or no twin starts.
- 185: a deleted comment rendered before the event has its issue as it was then, with the comment still counted. No document says which GitHub sends.
- 189: remove `webhook-ping.hook.deliveries_url` from `omitted.txt` when it is served.
