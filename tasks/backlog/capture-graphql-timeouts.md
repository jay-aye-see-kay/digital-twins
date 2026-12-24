# Capture: GraphQL timeouts and errors beside data

> What GitHub's GraphQL API answers when it gives up on a query, and when one field of it fails.

Card 244 answers `query_timeout` with a 200 (or 502), `data: null` and "Something went wrong while executing your query. This may be the result of a timeout...", and puts a `graphql_error` at any field in the shape of the one that is captured (`org-writes-graphql` 044, a mutation's own field). The rest is believed ([faults](../../docs/faults.md#graphql-errors)). None may be provoked on the test org, so this is only settled if one comes by itself.

- Have the capture scripts and the lab keep every GraphQL answer that is a 5xx, or a 200 whose message begins "Something went wrong", with its status, headers and body, rather than only retrying.
- From a timeout, take: the status (200, 502 or 504), whether `data` is `null` or absent, whether the error has a `type`, `path` or `locations`, the words, and whether the `X-RateLimit-*` headers are there and show the query as spent.
- From a `RATE_LIMITED` or `RESOURCE_LIMITS_EXCEEDED` beside partial data, take: the path, whether it is one error or one for each field, the words, and what `X-RateLimit-Remaining` is.
