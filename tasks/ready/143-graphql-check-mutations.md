# 143: Check mutations over GraphQL

Depends on: 142

## Goal

An App can do over GraphQL what card 140 and 141 let it do over REST: `createCheckRun`, `updateCheckRun`, `createCheckSuite`, `rerequestCheckSuite` and `updateCheckSuitePreferences`, through the same commands.

## Context

GraphQL mutations share the REST handlers' rules ([event log: writes](../../docs/event-log.md#writes); precedent cards 122 to 125). A user's token is refused as GitHub refuses it (`FORBIDDEN`, believed); the inputs' `CheckRunOutput`, `CheckAnnotationData`, `CheckRunAction` and `CheckSuiteAutoTriggerPreference` map to the events' fields.

## In scope

- The five mutations and their payloads, permitted and refused (a user, an App without `checks:write`, another App's run, a missing repository or SHA); `actions` kept in the event and not read (webhooks milestone).
- Tests that the REST and GraphQL writes make the same event.

## Out of scope

Anything REST can't do either.

## Done when

- [ ] Workflow test `TestConsumerReportsChecksOverGraphQL` (an App reports a run through GraphQL and a consumer reads it over REST and the rollup), registered in `cmd/contracts`.
- [ ] Docs: `docs/checks.md`; milestones row 5.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained.
