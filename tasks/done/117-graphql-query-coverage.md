# 117: GraphQL query coverage

`mise run fidelity` counts GraphQL scope by implemented fields (`fields.txt` against `docs/scope/graphql.txt`), not by recorded queries, so a milestone could read MET with a field never recorded. Parse each recorded query with gqlparser, resolve its selections against the schema, and report the in-scope fields and mutations no recording selects, the way the REST side reports operations with no recorded call. Then add it to the MET condition.

## Outcome

The report counts fields and mutations implemented, selected by validated recorded operations, and returned with attributable non-null data. MET requires selection, not a non-null value for every optional field. `MILESTONE=4 go run ./cmd/fidelity graphql-coverage` separates the two gap lists. The CLI also reports whole requests, including those the replay prunes; the full replay test checks a reviewed baseline of unsupported steps. See [fidelity](../../docs/fidelity.md#whole-requests-and-regressions).

Initial run: 3,991/5,257 exact whole requests, 4,454 including allowed differences; 326 unsupported or pruned. The 93.5% value score answers a different question. The stricter gate does not declare any milestone complete.
