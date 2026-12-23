# 189: The deliveries API and redelivery

Depends on: 183

## Goal

An App that was down finds what it missed and asks for it again, as GitHub's own example script does.

## Context

GitHub never retries, so recovery is the App's work: [time and failure](../../docs/webhooks.md#time-and-failure), and [GitHub's script](https://docs.github.com/en/webhooks/using-webhooks/automatically-redelivering-failed-deliveries-for-a-github-app-webhook), which groups the list by GUID and redelivers each with no `OK`.

## In scope

- `apps/list-webhook-deliveries` (`per_page`, `cursor` with a `Link` header, `status`), `apps/get-webhook-delivery` (the request and response, headers and payload) and `apps/redeliver-webhook-delivery` (202), with the App's JWT, in both versions.
- `webhook_redelivery_requested` by the App, and by it through `/_twin/events`: a new delivery, the same GUID and body, `redelivery` true, sent by the usual driver. A redelivery can be redelivered. The original may be `past`.
- 3 days by the simulated clock: older ones aren't listed.
- Refused by name (501), each logged with its open question: an answer that would need a timeout's or a 3xx's `status_code` (W3, W4), and redelivering one too old or whose hook has changed since (W10). The control plane's `GET /_twin/webhooks` still shows them.

## Out of scope

The same operations for repository and organisation hooks.

## Done when

- [ ] A workflow test is GitHub's script, in Go: the consumer is down for three deliveries, comes back, lists by pages, groups by GUID, redelivers, and all have an `OK`. A second run redelivers nothing.
- [ ] The list and the bodies are the same after a replay, which calls nobody.
- [ ] Another App's JWT can't see them; an installation token and a user are refused.
- [ ] Registered in `cmd/contracts/main.go`.
- [ ] `docs/webhooks.md` "Configuration" and "Time and failure".
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 186 or 187.
