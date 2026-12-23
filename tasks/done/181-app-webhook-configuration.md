# 181: Give an App its webhook

Depends on: 165

## Goal

An App has a webhook (URL, secret, content type, active) and subscribed events, seeded with it and read and changed over `GET` and `PATCH /app/hook/config`. Nothing is delivered yet.

## Context

[Configuration](../../docs/webhooks.md#configuration) and [who gets a delivery](../../docs/webhooks.md#who-gets-a-delivery). Today `app_registered` (`internal/eventlog/orgdomain/events_app.go`) has neither, and REST sends `events: []` as a documented constant (`internal/github/rest/service_apps.go`, `appObj` and `installationObj`; the note in `rest/fields.txt`).

## In scope

- `app_registered` gains `webhook` and `events`, both optional: an existing seed line means the same as before. New events `app_webhook_configured` (the App, any of the four config fields) and `app_webhook_changed` (its owner: active, events).
- The table of webhook events the twin serves and the permission each needs, once, in `orgdomain`. Subscribing to one outside it, or without the permission, or to one that can't be subscribed to, is refused by name. Removing a permission later removes the subscriptions that need it (inferred: "[Modifying a GitHub App registration](https://docs.github.com/en/apps/maintaining-github-apps/modifying-a-github-app-registration)" says changing permissions may change what an App can subscribe to).
- The hook's own ID, projected with the config in `orgproj` as a feature of its own.
- REST: the two config operations with the App's JWT, in both versions: optable rows, the secret as `********`, `insecure_ssl` as GitHub's string or number. An App with no webhook: no document says what they answer, so 501 by name, added to the doc's open questions.
- `events` on the App and on its installations is the real list (subscribed and automatic), over REST.
- A story, `internal/world/stories/app-reviewer.jsonl`, built beside `appwriters.go`: `acme` with one private repository, an open pull request, two people with write, and an App `reviewer` with a webhook, `contents`, `pull_requests` and `checks` write and `issues` read, subscribed to every event it may have. Its URL is a parameter of the Go builder; the committed seed has a loopback one. `app-writers` stays as it is.

## Out of scope

Deriving, rendering or sending anything (182, 183); `/app/hook/deliveries` (189); repository and organisation hooks.

## Done when

- [x] A workflow test in `internal/server`: the App reads its config with its JWT, changes URL and secret, reads them back in both versions, and a replay agrees. An installation token, a user and another App are refused.
- [x] Every refusal has a test that names it, and leaves the log unchanged.
- [x] Registered in `cmd/contracts/main.go`.
- [x] `docs/webhooks.md` "Configuration" says it is built; [server](../../docs/server.md#apps) links to it.
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained (the recorded Apps' `events` still agree).

Parallel: with 180.

## Outcome

An App has a webhook and subscribed events, seeded with `app_registered` and read and changed over `GET` and `PATCH /app/hook/config`. All of it is believed; nothing is delivered. The rules are in [Configuration](../../docs/webhooks.md#configuration), with two new open questions, W15 and W16, added to the [capture idea](../backlog/capture-app-webhooks.md).

**Built**

- `orgdomain`: `app_registered`'s `webhook` and `events`, `app_webhook_configured`, `app_webhook_changed`, and `WebhookEvents`, the one table of events, permissions and which are automatic or can't be subscribed to.
- `orgproj`: a feature of its own (`app_webhook.go`), with `app_webhooks` and `app_webhook_events`. The hook's ID is `orgdomain.AppWebhookID`, a child of its App's sequence.
- REST: the two operations in both versions, and the real `events` on Apps (so inside check runs and suites) and installations.
- The `app-reviewer` story ([base world](../../docs/base-world.md#app-reviewer)); `world.AppReviewer(url)` takes the URL. `apptest.Issuer.JWT` signs as an App itself.

**Decisions**

- An App with no webhook has empty `events`, even with Checks: write: the card has existing seed lines mean what they did, and no document says what GitHub lists (W16). With a webhook, the automatic two are listed.
- An installation's `events` follow the permissions that installation holds.
- A subscription lost with its permission doesn't come back with it.
- GitHub documents only the 200s. So these are 501 by name: no webhook, no field given, an unknown `content_type`, `insecure_ssl` or URL scheme, an empty secret, and the mask sent back as the secret (W15).
- A webhook without a secret leaves `secret` out of the body, as the schema has it optional.
- Another App isn't refused as such: the JWT says whose hook it is, so one App can't name another's. With no webhook of its own it gets the 501, and the domain refuses its bot configuring another's.

**Changed outside the card's own files**

- `internal/scope/rest.rules` has two `1 in` lines and a comment, since an operation that is served must be in scope. **Card 180 must move both to milestone 7**, so its "milestones 1 to 6 keep their `in` lists" isn't quite right. Until then milestone 1's REST denominator is two operations larger, both unrecorded. `docs/milestones-scope.md`'s count row for milestone 1, which a test checks, went from 139 in and 150 later to 141 and 148.
- No existing expectation changed. `TestEveryWritePassesTheWriteGate` has the new `PATCH` answer an installation token as the access token operation does (401), and the lists of one event of every type, coverage reasons and bump cases have the new types and operation.

**Agreement suite**: nothing it selects, samples or skips changed. It gained two bump cases, a writes test and a reason for the REST-only read.

**For card 182**

- `Reader.AppWebhook(slug)` gives the hook with its real secret, active flag and ID. There is no read of every App that has one: add it.
- `Installation.Events` is what an installation gets by subscription, automatic events and permission. It ignores whether the hook is active, and leaves out `installation`, `installation_repositories` and `ping`: those are the table's `Unsubscribable` rows, for every App with a hook.
- The table says who gets an event, not which actions need more (`rerequested` needs Checks: write): that is 186's.
- A webhook comes only with `app_registered`, so `ping` has one cause.
