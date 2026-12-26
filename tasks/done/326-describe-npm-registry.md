# 326: npm's API described, and a route for every endpoint

Depends on: 312, 321

## Goal and scope

`specs/npm`: npm's description as its page has it, pinned by the page's hash, with the [terms](../../docs/npm.md#the-description) and the MIT text; and a file of ours for what it lacks, each member naming its source or its evidence file. The generated route table for both origins, answering "not implemented". A refresh script that says what the page changed.

## Context

Card 3 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] Every endpoint of the description, and every one npm's client asks for, has a route or a line that says why not.
- [x] Both files validate, and where ours differs from npm's it says what was observed.
- [x] A test holds each answer in the evidence against the description of its endpoint.
- [ ] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**npm's API is described in two files, and each of its 72 endpoints, on both origins, has a route that answers "not implemented".** How it works is in [the design](../../docs/npm.md#the-description). No engine, no server and no command: those are npm 4's.

**The fourth box isn't ticked.** The design says what was built, and the labels of what this card touches were held against the sources, which are as card 312 left them: the page has the same hash, and npm's three repositories the same commits. The rules it doesn't touch (two-factor, unpublishing, who may do what) weren't read again; their cards do that. No saved log or seed stops loading, so `v0.0.9.md` has nothing of this.

**Built**

- `specs/npm/`: `npm.json`, `ours.yaml`, the licence as npm's page states it, `pins.env`, and `refresh.sh` (`diff` says what the page changed, `update` copies it).
- `internal/npm/route`: the table, its matcher and the 501; `internal/npm/spec`, the two files as one, for the generator and for tests; `internal/npm/seen`, the evidence as a test reads it.
- `internal/restdesc` takes `anyOf` and `oneOf`, a `pattern`, a schema with no type, and a value known to be there and not what. Buildkite's description has none of these, and its tests didn't change.
- `gen:npm`, and its lines in `gen-check.sh`. npm's lint list may import `testinput`.

**Tests.** `compare` goes both ways, over all 78 answers and what the pinned npm sends for each of its commands. `mistakes_test.go` has some 130 deliberate errors, among them each kind that got past [298's](298-describe-buildkite-rest.md) first tests, and it fails if anything is seen with no mistake made. They were chosen after a throwaway run that cut or changed every part of `ours.yaml` in turn, about 4,300 ways: at first 926 of the 3,060 that were still valid passed, and at the end 294, all but a few of them free text or a second source for what was seen. Those few are now in the list. No existing assertion of the repository changed.

**What it found that the design didn't have**, all corrected there:

- Access is `write` or `read`: npm's client turns them into the `read-write` and `read-only` of npm's description, so `read` is documented and not believed.
- Every answer of the downloads API has CORS headers and a `Request-Id`; a 404 for a scoped name lacks two headers that others have.
- A search result's publisher may have an `actor`; an `oidcConfigId` may begin with `oidc:`.
- That the abbreviated packument leaves out `directories` and `_hasShrinkwrap` rests on less than was said: the one package seen in both forms has neither in the full one. GitHub's twin isn't affected.
- npm's description differs from its client in five requests, not one: a publish, a stage, an access change, a team's package removed, a token.

**Decisions**

- Where both files have an endpoint, ours holds for the answers, body and parameters it has, and npm's for the rest. Each difference says what was seen, and a test holds that npm's own refuses it.
- npm's logo is left out of the copy: it is a trademark. The MIT statement is `info.license`, which OpenAPI has for "the exposed API": taking it for the description is a reading, which the design says.
- A path that no source has is a 501 in the twin's words, not npm's 404: what npm answers there wasn't seen.
- A scoped name with its slash unescaped is taken where it was seen, and nowhere else (Q22).

**For later cards**

- npm 4: `route.New(origin)` is a handler; put what is served before it. The IDs are npm's (`getsearch`, `publish`), so a table of what is served can go by them. `whoami`'s answer is `{"username"}`, from the client.
- npm 5: `spec.API.Check` holds an answer, and `seen.Read` has npm's. `Dist` requires `signatures`, as every version seen has them, so until npm 11 the twin's packuments need that one exception. `access` is `null` in a publish where nobody said.
- npm 6: the client reads nothing of what a tag's `PUT` or `DELETE` answers, so that is open (Q24). `PUT /{package}` has a third shape, npm 11's `npm star`.
- npm 7: a range with no package is documented and wasn't seen.
- npm 13: `npm team` asks at other addresses than npm's description has (Q23), and both have a route.
- npm 15: the pinned npm 11.19.1 doesn't know `read-write-stage-only`; npm 12 does.
- [npm cards](../backlog/npm-cards.md) still says that none is done: 1 to 3 are 315, 321 and this one.

**Network.** `api-docs.npmjs.com` three times, clones of `npm/cli`, `npm/registry` and `npm/documentation`, and a list of `npm/cli`'s tags. Nothing of `registry.npmjs.org` or `api.npmjs.org`; npm's client ran with everything but loopback closed to it.

**A test that isn't this card's failed once**, in one of three runs of verify, with the machine busy: `TestConsumerRehearsesACapture`, as `scripts/capture/plans/dry-run.sh` read `twin.log` before the twin it had just started had made it. It passed three times alone and in the next verify, and is left as it is.

`mise run verify` and `gen:check` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing changes what the agreement suite selects, samples or skips, and no mutants were run.
