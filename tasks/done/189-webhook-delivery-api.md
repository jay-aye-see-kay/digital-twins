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

- [x] A workflow test is GitHub's script, in Go: the consumer is down for three deliveries, comes back, lists by pages, groups by GUID, redelivers, and all have an `OK`. A second run redelivers nothing.
- [x] The list and the bodies are the same after a replay, which calls nobody.
- [x] Another App's JWT can't see them; an installation token and a user are refused.
- [x] Registered in `cmd/contracts/main.go`.
- [x] `docs/webhooks.md` "Configuration" and "Time and failure".
- [x] `mise run verify` passes and `mise run fidelity` has 0 unexplained.

Parallel: with 186 or 187.

## Outcome

An App that was down lists its deliveries and asks for the failed ones again, by GitHub's example script. Everything about GitHub here is believed. How it works is in [webhooks](../../docs/webhooks.md#the-deliveries-api).

**Built**

- The three operations (`rest/service_app_deliveries.go`), with the App's JWT, in both versions. `ping` now sends `deliveries_url`, which waited for them.
- `webhook_redelivery_requested` (`hookdomain`): the App's bot asks, over REST or `/_twin/events`, for now only. The outbox makes the new delivery (`webhook/redeliver.go`) and the drivers send it as any other.
- `redelivery_of` in `GET /_twin/webhooks`.

**Decisions**, each in [webhooks](../../docs/webhooks.md#the-deliveries-api)

- A redelivery is checked twice. That the delivery is there, is the App's and could be made is checked at a load too. That it is under 3 days old and its hook unchanged is checked only when it is asked for, so that a recorded log always loads. The check comes before the append, as an observer that refuses a live event breaks the twin.
- The list is newest first by attempt, which GitHub's script needs, and a cursor is the ID of the page's first delivery.
- The outbox isn't in the projection, so a request that reads it marks its read trace incomplete.

**Refused by name**: the list and `GET` of a delivery that timed out (W3), was redirected (W4) or was hung up on (W20); redelivering one over 3 days old or whose hook changed (W10). New questions: a cursor or `status` it doesn't know (W38), a delivery not sent yet and `GET` of one over 3 days old (W39), a response over 1 MiB, broken off or not text (W40). They are in the [capture card](../backlog/capture-app-webhooks.md) too.

**Tests**

- `TestAppRedeliversWhatItMissed` (the contract) is the script. The App's first answer to one redelivery is a 500, so it takes a second run, a redelivery of a redelivery, and the third asks for nothing. It then compares the list and every body with a replay's.
- `TestPastDeliveryRedelivered`: on a wall clock, a `past` delivery is sent by its redelivery.
- `TestDeliveriesRefusedByName`, `TestDeliveriesAreTheAppsOwn`, `TestRedeliveryRefusals`, `TestThreeDaysOfDeliveries`, `TestFormDelivery`; `TestALoadedRedelivery` in `internal/twin`; `TestWhoMayAskForARedelivery` in `hookdomain`; `TestAppRedeliveryReadsBack` in the agreement suite.

**Tests changed**: no expectation of an earlier behaviour, but for `webhooktest/omitted.txt`, which loses `deliveries_url` now that `ping` has it. `TestEveryWritePassesTheWriteGate` lists the redelivery among the operations that take only a JWT (401, not 403). `newWallTwin` is split, so that a test can give the log, and so is `TestAppWebhookReadsBack`'s JWT.

**Agreement suite**: `coverage_org_test.go` gains a reason for each of the two reads, which GraphQL doesn't have, and `newEnvFor` can be given a payload renderer. No entity, sample or skip changed.

**For card 180**: three lines in `internal/scope/rest.rules`, `1 in` with `viewers=app`, one for each operation. Milestone 1's REST counts go from 141 to 144 in, and from 128 to 125 later.

**For card 190**

- A redelivery is an ordinary delivery to the driver, with its own ID. A `dropped` or repeated one needs its own answer in `redeliverable`, which today takes `attempted`, and `past` with no reason.
- An attempt recorded without a code or as timed out makes every page that has it a 501.

**For card 192**

- An App that dies while it handles a delivery hangs up, and one that is too slow times out. Neither has a `status_code` that is known, so the page of the list that has it is a 501 for 3 days, and the script fails. To show recovery with the script, have the App down (refused connections) or answering 500. For a crash in mid-delivery, take the ID from `GET /_twin/webhooks` and redeliver that.
- A redelivery's GUID is the first one's, so an App that remembers GUIDs must remember only those it finished.
