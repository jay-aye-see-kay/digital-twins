# 427: GraphQL asks each thing once

Depends on: 426, 428

Branch: `follow-ups`.

## Goal

The field gate asks what 75 resolvers asked, and a count reads no page.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- The write gate in the field gate. An App without the permission may so hear FORBIDDEN before NOT_IMPLEMENTED: Jack, 2026-12-31, says yes.
- No page where only `totalCount` is selected.
- A selection's fields one after the other, with no goroutines, by the `gen` step after gqlgen, if that is sound.
- GitHub's schema parsed when first asked for.
- One mapping of refusals, shared with REST as far as that is less. One helper for what a node ID names.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, but as said above, IDs and determinism.

## Done when

- [x] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [x] `mise run verify` passes on `follow-ups`.

## Outcome

**A mutation says less, and a query takes a tenth to two thirds less time.** Without tests and generated code, 1,918 lines out and 1,477 in, of which some 420 are fields of the refusals that begin with a capital now; tests, 29 out and 306 in. The generated server is 7,800 lines shorter.

| In ms, the least of four runs                                    | Before | After |
| ---------------------------------------------------------------- | ------ | ----- |
| `gh pr view`                                                     | 1.72   | 1.24  |
| `gh pr list`                                                     | 1.73   | 1.48  |
| 12 pull requests with their reviews, threads, comments and files | 9.7    | 6.8   |
| Four counts of each of 12 pull requests                          | 7.5    | 2.3   |
| gh's 243 queries                                                 | 110    | 96    |
| `{ viewer { login } }`                                           | 0.09   | 0.09  |
| The example world, to its first answer over REST                 | 414    | 396   |

"Before" has [428](428-reads-that-remember.md) in it. Processor time falls alike.

### What changed

- **The write gate is asked by the field gate**, once for every mutation, where 75 calls were. **An answer changes, as Jack said yes to**: an App without the permission hears `FORBIDDEN` where it heard `NOT_IMPLEMENTED` of its input ([where it is said](../../docs/writes.md#writes)). `TestTheGateAsksOfEveryMutation`.
- **A mutation's name comes with its context** (`fieldName`, `mutationName`), so some 80 constants and a parameter of most helpers went. Those that a `viewerCan…` field asks too, for the mutation it speaks for, are still told it.
- **A refusal is answered by one type for both APIs**, `orgdomain.Refusals`, with `Of`. The enum of kinds and its classifier went, as only this used them. GraphQL's `commandWrite` is a `commandAll` of one, as REST's.
- **What a node ID names**: `nodeFail` and `nodeIn` in the place of some 50 copies of the message and a dozen of the check of its repository. An issue or a pull request that a mutation names is found by one function, and not by a second one to lock it.
- **A count reads no page**, but for a timeline's `pageCount` and `filteredCount`, which are of the page. No test had those two alone, and a first version answered 0. `TestACountReadsNoPage` has.
- **`gen` edits gqlgen's server** ([how](../../docs/graphql-codegen.md#the-edits-of-the-server)): the schema is parsed when it is first asked for (25 ms and 10 MB of heap of every program and test with the package), and fields are resolved in order, with no goroutines. `inorder` is 60 lines, compared with gqlgen's own functions for each thing that a resolver may do. An edit that doesn't apply fails `gen`, and the second may simply go. The gate's lock stays, so `prdb.Memo` can rely on one field at a time whatever gqlgen does.
- **`@defer` is refused, a second answer that changes** (the main session's yes, 2026-12-31): the twin took it as gqlparser gives it to every schema, answered null without an error, and read the state in a goroutine after the request had let the twin go. Believed, as GitHub's published schema has none.

### How we know

108,000 random queries and mutations to the binary from before and to this one, on ten seeds, by seven people and three App tokens: status, headers, body and the number of the last write are the same, but for 212 mutations of Apps with the gate's change. On each seed of 15,000, 46 to 56 of the 112 mutations were taken at least once; five sixths of the answers have an error in them. Not compared: REST, whose refusals changed only their type, and which its tests, the agreement suite and `internal/server`'s hold. GraphQL's tests pass with `-race`.

### Dropped, and why

- **gqlgen's cache of queries**: nothing to be seen but on the smallest query.
- **`adminRepo`, `ownedOrg` and `socialRepo` by the same helper as the rest**: they answer an ID that doesn't decode with a full stop, and the others without one, as captured. Which is right for these isn't known.
- **The `"Mutation." + field` of the messages**: a helper would be no shorter.
- **The sort of an answer's errors** stays: they come in order now, but for a fragment that is defined away from where it is spread. `TestErrorsAreInDocumentOrder` has that, as nothing did.

### For later cards

- **429**: `requireReach`, `withReached` and `reachUnchecked` in `mutation.go` are as they were. The gate is in `gate.refusal`.
- **An upgrade of gqlgen**: if `gen` says that the server isn't as it was, `ordered` says what may go.
