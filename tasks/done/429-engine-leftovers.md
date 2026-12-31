# 429: What the engine no longer needs

Depends on: 423, 424, 426, 428

Branch: `follow-ups`.

## Goal

One type is the state as asked, and nothing is there for nobody.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- `State.Read` gives a `DB`; the five interfaces and `keptOf` go.
- Then readers with no errors that can only be faults, package by package.
- `Paginate` counts only where the page doesn't say.
- The build is known by Go's build ID, by a hash where there is none.
- Dead code: column types, `twin`'s delivery wrappers. Comments that are no longer so.
- A token's narrowing seen by a write's check, if it is simpler and no less safe.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [x] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [x] `mise run verify` passes on `follow-ups`.

## Outcome

**One type is the state as asked, and a read's error is an answer.** Without tests, 5,766 lines of Go out and 2,446 in; tests, 522 out and 459 in. Of 7,791 checks of an error, 956 are gone.

**1. `State.Read` gives a `DB`.** `ReadDB`, the `Querier`s, both `rowQuerier`s, `keptOf`, `orgdb`'s `now`, and `prdb`'s `queryAll` and `one` are gone. `statedb.All` is the one reader of rows, and `Paginate`, `KeptBy`, `consistency.Load` and `faults.Rules` ask a `DB` too. A context that nobody read any more went with them.

**2. A build is known by Go's build ID** (`command.Build`), by a hash of the executable where there is none. Tests have both. By hand, a binary linked with no build ID refused another's snapshot and took its own.

**3. `Paginate` counts only where the page doesn't say**: one query fewer for a list that fits its first page. Also gone: the column types and `Ping` of the driver's wrapper, `twin`'s delivery wrappers, `control.Tokens`' error, and comments that were no longer so. The rules of `updated_at` are GitHub's (`orgdb.BumpRule`), no longer the engine's. Runners' own query for the last write was gone already.

**4. Readers lose the errors that can only be a fault**, in `orgdb`, `pkgdb` and `prdb`, and whoever calls them. A program that knows the types did most of it, and I read what it made. `ErrInconsistent`, which was only ever a fault, is a panic. It stops at the handlers: what is left there is `ErrNotFound`, a refusal or the exchange's own.

| Least of 14 rounds of 60                     | before          | after           |
| -------------------------------------------- | --------------- | --------------- |
| A comment, a label made                      | 1,483, 580 µs   | 1,411, 557 µs   |
| A pull request, a list of them               | 730, 3,122 µs   | 705, 3,054 µs   |
| A list of issues; GraphQL's of pull requests | 2,516, 2,198 µs | 2,383, 2,163 µs |
| `GET /__control/snapshot`                    | 86 ms           | 11 ms           |

**What shows that nothing changed**

- `TestAFailedQueryIsAFault` takes a table away in each way in: REST's viewer, a read, a list and a write, the payload of a webhook, a GraphQL field and mutation, `/__control`, git, and both registries. Each is a 500, and leaves nothing. `TestAFailedQueryEndsTheBackground`: the sender of webhooks ends with an error, and the twin goes on answering.
- 530,000 random requests to GitHub's binary from before and to this one, on 120 seeds, gave the same status, headers and body, and the same webhooks at the end: people, Apps with whole and narrowed tokens, clock moves, pushes, faults, delays. 304 of REST's 515 operations and 67 of the 110 mutations had success. The same with a different clock step differs at once. 30,000 each to Buildkite's (40 operations with success) and npm's (8) are the same too.
- All test packages, the replay among them, and `-race` on GraphQL, the engine, the outbox, webhooks and the server's concurrency.

**Dropped**

- **A token's narrowing in a write's check.** It would be more, not less. What each API asks of the token has to stay, as GitHub tells of reach before most else, so only the 50 lines of `requireReach` would go, for a new field of every write and a second case in `InRepo` and `Grant`. And it would change answers: a token narrowed off `administration` would be refused at a branch's rule as anybody, where the twin now says by name that it doesn't know (B13).
- **Column names and types, which the SQLite driver reads for each query** (425's profile). `modernc.org/sqlite` does it as it makes the rows (`newRows`), whether anybody asks or not, with no option against it. Ours only forwarded them, so taking that away saves lines and no time. The mend is upstream: do it when first asked.
- **The `errors.Is(err, ErrNotFound)` and then `err != nil` of handlers.** Most could be one check now, but it is the same two lines for whoever reads them, and holds if a reader refuses something more.

**For later**: a status on a test merge is a 500, as it was before (fixed since: `TestConsumerReportsOnTestMerge`).
