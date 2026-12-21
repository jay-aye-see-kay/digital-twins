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

- [x] Workflow test `TestConsumerReportsChecksOverGraphQL` (an App reports a run through GraphQL and a consumer reads it over REST and the rollup), registered in `cmd/contracts`.
- [x] Docs: `docs/checks.md`; milestones row 5.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained.

## Outcome

GraphQL now serves `createCheckRun`, `updateCheckRun`, `createCheckSuite`, `rerequestCheckSuite` and `updateCheckSuitePreferences` ([mutation_check.go](../../internal/github/graphql/mutation_check.go)). They append the same events as REST's checks writes, through the same domain rules. Each input maps field by field: enums use REST's spelling, times are UTC, outputs carry annotations and images, and `appId` is the App's `A_` node ID. Requested actions are kept in the event but not read. Before appending, GraphQL refuses annotation paths REST couldn't render, so a run written over GraphQL still reads over REST. `createCheckSuite` returns an existing suite without appending, as REST's 200 does. An empty preferences list also appends nothing.

The refusals are believed, and nothing is appended before one:

- A user's run or suite write is `FORBIDDEN` with REST's wording.
- An App without `checks:write` (or `administration:write` for preferences), or another App rerequesting a suite, is `FORBIDDEN` "Resource not accessible by integration".
- A user without write or admin gets the usual mutation `FORBIDDEN`.
- An unknown node, another App's run, or a run or suite in another repository is `NOT_FOUND`.
- An unknown SHA is `UNPROCESSABLE` "No commit found for SHA: x".
- A completed run without a conclusion, a stale conclusion or more than 50 annotations is `UNPROCESSABLE`.
- The rest, including the domain's unmodelled cases, is `NOT_IMPLEMENTED` with the case named.

The full table is in [checks](../../docs/checks.md#check-mutations-over-graphql-card-143), and the domain model's errors section links to it. `mutationWrites` allows Apps (`checks:write`; `administration:write` for preferences). `rerequestCheckSuite` and `updateCheckSuitePreferences` need `repo` or `public_repo` for users (believed). `refusalCase` gained `detail`, as REST's has, so unmodelled refusals name their case.

Tests:

- [check_mutation_test.go](../../internal/github/graphql/check_mutation_test.go): payloads and exact events, updates appending annotations, suites, rerequest, preferences against a push, and 37 refusals.
- `TestCheckWritesAreTheSameEvent` (internal/server): REST and GraphQL send seven writes to twins with the same seed and clock. Their types, actors, payloads, sequences and times must match. A deliberately broken mapping fails it.
- `TestCheckMutationsReadBackAcrossAPIs` (agreement root package): sends all five mutations, so `everyWriteSent` covers the new `WriteEffects` lines, and compares the `check run`, `check run annotations` and suite entities.
- The contract `TestConsumerReportsChecksOverGraphQL` is registered in `cmd/contracts`.

The agreement suite's selection, sampling and skips are unchanged; the change adds only a writes test. Full verification and fidelity replay passed, with all five mutations implemented. Nothing is captured, so card 147 should record each mutation's success and refusals, including the wording above.
