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

- [ ] A workflow test in `internal/server`: the App reads its config with its JWT, changes URL and secret, reads them back in both versions, and a replay agrees. An installation token, a user and another App are refused.
- [ ] Every refusal has a test that names it, and leaves the log unchanged.
- [ ] Registered in `cmd/contracts/main.go`.
- [ ] `docs/webhooks.md` "Configuration" says it is built; [server](../../docs/server.md#apps) links to it.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained (the recorded Apps' `events` still agree).

Parallel: with 180.
