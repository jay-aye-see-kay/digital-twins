# 119: Pull request metadata and sync workflow

Implement metadata supported by the model and exercise a sync using only public HTTP operations.

## Outcome

Twenty pull request, review and comment fields are served; [mapping assumptions](../../docs/graphql-pull-requests.md) are believed, with [116](../ready/116-capture-pr-metadata.md) ready for verification. The workflow test pages over 101 pulls, then reads populated nested review data. Partial GraphQL errors fail it. This is an offline regression test, not a substitute for a capture.
