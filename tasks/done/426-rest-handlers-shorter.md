# 426: REST says less for each operation, and faster

Depends on: none

Branch: `follow-ups`.

## Goal

A handler has only what is its own, and a body is encoded once.

## Context

Ten reviews looked for what one state ([394](../done/394-engine-and-npm.md) to [422](../done/422-read-traces.md)) makes possible now, by area and by profile. Jack, 2026-12-31: all that is good goes to main.

## In scope

- The write gate in one middleware.
- The generated types of answers refuse a key that they don't have, those of requests don't, and the round trip goes.
- A repository's body once for each answer. Helpers for the commonest ends of a handler, `commandWrite` as `commandAll` of one, a raw body read once.
- An item of the events feed has one body.

Each only if it proves right and simpler or faster; what doesn't is dropped, with the reason in the Outcome.

## Out of scope

- What an API answers, IDs and determinism.

## Done when

- [x] What was done, its lines and its times before and after are in the Outcome, and so is what was dropped and why.
- [ ] `mise run verify` passes on `follow-ups`.

## Outcome

**A handler has less to say, and REST's answers take a third to two thirds less time.** 1,198 lines of code out and 443 in; tests 127 out and 292 in; and no answer changed.

| In ms, the least of four runs                 | Before | After |
| --------------------------------------------- | ------ | ----- |
| A repository                                  | 0.47   | 0.25  |
| A pull request                                | 1.14   | 0.60  |
| Every pull request of a world of 4,000 writes | 10.1   | 3.5   |
| Its issues                                    | 3.0    | 2.1   |
| 100 commits                                   | 21.5   | 13.5  |
| A comment, with webhooks and the events feed  | 1.39   | 1.19  |

### What changed

- **The write gate is ogen's middleware** (`writeGate`), which runs between the decoder and the handler, where the 100 calls were. It asks of every operation whose row says how it treats an App, so a handler can't forget, and `errUngated` went. An anonymous `DELETE /installation/token` keeps its own 401, and a job's token its way to packages. `TestEveryWritePassesTheWriteGate` now sends each write as nobody too: until now an App's was mostly refused before the gate.
- **ogen's types check a body, and the round trip went** ([how](../../docs/rest-codegen.md#the-trimmed-description)). `gen` closes the schemas that only answers reach, so the decoder refuses a key that the type lacks, by name.
  - **Three schemas are a request's too** (`app-permissions`, `webhook-config`, `actions-fork-pr-contributor-approval`). They keep what else they are given, so an answer can't lose a key and a client's extra one is no error. Who used one's encoding had to say so: a token request ignores names that the description lacks, and `/__control/apps` still refuses them. `TestRequestsAreOpen` and `TestKeysTheDescriptionLacks` hold that.
  - **Answers' strings have no `format`**, so Go can't write a time or an address another way. That was a table of exceptions before (`localTimes`).
- **A branch's repository is made once for an answer**, where a list of pull requests made it twice for each, with its stars and forks counted.
- **Ends of a handler**: `bodyOf`, `represented` (there already, for Actions) and `decodeEach`, at 95 places. `commandWrite` is `commandAll` of one, so refusals are mapped in one place. `bodyFields` and `setBody` read and replace a raw body, for the four rules that look at one.
- **An item of the events feed is kept once**, in its own row, and the latest version's lack of an issue's `assignee` is `json_remove` as it is read.
- **Plain texts, numbers and nulls are written without `json.Marshal`**, 15 lines, and `marshalEach` went.

### How we know

145,000 random requests to the binary from before and to this one, on ten seeds: bodies, headers and webhooks the same to the byte. 341 of REST's 515 operations answered with success among them. Not among them: an App's JWT, and an organisation's webhooks, which tests have.

### Dropped, and why

- **The digest of the alternative patch** (`perf-reads-startup-1`): with closed types there is nothing left to compare.
- **A list of commits still reads its repository and the authors for each commit**, a third of its time. That is `prdb`'s: 428's one `env` for a request mends it, or `PreloadCommits` with SHAs in place of suites.

### For later cards

- **427**: GraphQL's `commandWrite` and `writeAll` are the same pair that REST's were. Some refusals answer with no error, so there may be no write: `commandWrite` has to allow for it.
- **Five request bodies refuse a key they lack** with a 501, as GitHub's description closes them: an environment's, a webhook's and its config's, and an issue's two, in a field's value. It was so before, and nobody has asked GitHub.
