# 244: GraphQL error faults

GraphQL `errors` inside a 200, with partial `data`, including `RATE_LIMITED`; and a size rule that times out any query whose result exceeds N nodes, computed from the data returned.

Card 021 built the fault control plane ([faults](../../docs/faults.md)) this extends: a new effect is a `faultdomain.Effect`, its shape goes in `internal/github/faults`. Its `primary_rate_limit` already answers a token's GraphQL call with a whole-request 200 and a `RATE_LIMITED` error and no `data`; what is left here is errors beside partial data, and the size rule. The GraphQL timeout that is a 200 with "Something went wrong while executing your query. This may be the result of a timeout..." (believed) belongs here too.

## Done when

- [x] A rule can put an error at a named path of one GraphQL operation's answer, with the rest of `data` served, and `RATE_LIMITED` beside partial data; an unsupported rule is refused by name.
- [x] The size rule counts nodes from the data returned and answers the timeout's shape at once, with no wait.
- [x] Every shape is labelled captured or believed in [faults](../../docs/faults.md), with a capture idea in `tasks/backlog/` for the believed ones.
- [x] A client workflow test pages through a connection, meets each fault and finishes with nothing lost or duplicated.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`.

## Outcome

Two effects, GraphQL's alone, and refused by name on anything else ([faults](../../docs/faults.md#graphql-errors)):

    {"operation": "Pulls", "after": 1, "times": 1, "effect": "graphql_error", "error": {"path": "repository.pullRequests", "type": "RATE_LIMITED"}}
    {"operation": "Pulls", "times": 1, "effect": "query_timeout"}
    {"path": "/graphql", "effect": "query_timeout", "over_nodes": 1000}

The rules are in `faultdomain`, the messages in `internal/github/faults`, and the error at a field and the counting of nodes in `internal/github/graphql/faults.go`.

**Decided here**

- The error is put before the field's resolver runs, in the field gate, so an error at a mutation's own field writes nothing, and gqlgen nulls the nearest nullable parent from the schema.
- A rule whose field the query didn't reach shows in `matched` and not in `fired`.
- A size rule matches only the queries over its size, once they have run. So `after` and `times` count those, and it never hides another rule. The other rules still match before the handler.
- Nodes are counted as `rateLimit.nodeCount` counts them, the items of connections, but from the answer.
- `query_timeout` is an effect of its own, not a status of `timeout`: the 502 and 504 in the words of GitHub's docs stay as they were.

**Evidence**: no recording or raw capture has a GraphQL timeout. The one error of these kinds is `org-writes-graphql` 044, a `RATE_LIMITED` at a mutation's own field, whose shape is reused. **Believed**: that shape at any other field, the messages the twin supplies, `RESOURCE_LIMITS_EXCEEDED`, and all of the timeout's shape. This was written offline, so what is said of GitHub's docs and of public issues wasn't read again. The capture idea is [capture-graphql-timeouts](../backlog/capture-graphql-timeouts.md).

**Tests**: `TestConsumerPagesThroughGraphQLErrors` (registered as a contract) reads 101 pull requests through each fault, each once. `graphql_faults_test.go` has each shape, the counting, the window and the mutations. They passed once with `-race`. What the agreement suite selects, samples or skips didn't change.
