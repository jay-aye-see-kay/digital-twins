# 302: Buildkite: who there is, and tokens

Depends on: 297, 298

## Goal and scope

`cmd/buildkite-twin` and `internal/buildkite`: organisations, users, membership, API tokens with scopes, as events, a projection and a story builder. `GET /v2/user`, `/v2/access-token`, `/v2/organizations`. Bearer tokens only; a missing scope's 403; `Link` pagination; both rate limits' headers and the 429.

The 32 MB cap on a body is in `internal/server`, not in the shared control plane: the second twin needs one too.

## Context

Card K2 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] A token without `read_user` is refused in Buildkite's shape.
- [x] A seed loads and saves to the same bytes.
- [x] `/_twin` works as the GitHub twin's does.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**`buildkite-twin` runs.** It serves `GET /v2/user`, `GET` and `DELETE /v2/access-token`, `GET /v2/organizations` and `GET /v2/organizations/{org.slug}`. Two of these weren't in the card's list: the revocation, which is the first write and sets its pattern, and one organisation, where the documented 404 shows. Every other endpoint answers a 501 by name. What there is, the rules and how sure each is: [what is built](../../docs/buildkite.md#what-is-built).

**The conditions, by test**

- A token without `read_user` gets `{"message":"Forbidden"}`: `TestRefusalsAndTheirOrder`. The 403 is documented; that its words are these for a scope is believed.
- `TestSeedSavesToTheSameBytes`, with a story that has every event type, all past and partly scheduled.
- `TestControlPlane` tells a story through `/_twin` alone, moves the clock, and makes the twin again from what it saved. "As the GitHub twin's does" is taken as the engine's half and `/_twin/limits`. Faults, consistency, webhooks and blobs aren't there: each is a later card's.
- A log or a seed of v0.0.8 loads as before: only GitHub's twin had one, and nothing of its events changed. So `docs/releases/v0.0.9.md` has no line of this card.

**Decisions**

- **An actor is a user's email address**, as Buildkite's users have no login.
- **Only the operations of `served.txt` are generated**, as GitHub's are from its table, so a listed one that isn't written doesn't compile. Generating all of the description was the other way, and one can't then tell an unwritten operation from a fault without a list anyway.
- **The trim drops query parameters, refusals and headers whole**, not loosened: `branch` and `branch[]` stay two names in the query as sent, and an operation returns its body or an error.
- **An administrator is the only role**; `member` is refused by name, as the design's refusals say.
- **Rate limits are an event** (`rate_limits_set`, `/_twin/limits`). Not in the design: on a step clock a consumer that polls would be refused after 50 reads and wait for a minute that never comes. Buildkite varies them by organisation too.
- **A UUID is the event's milliseconds and a hash** of its sequence and the thing's place in it. The random seed has no part, so IDs don't change with it, and the command has no `-random-seed`.
- **No base world.** Tests tell small stories. One is worth making once there are builds to put in it.

**In the engine, two things**, both small: `control.LimitBody`, the 32 MB cap moved from `internal/server` in a file of its own; and `internal/seedfile` counts as the engine's in the lint rule. `internal/server` uses the first, its tests unchanged but for two constants' home. Kept in Buildkite's own packages though GitHub's twin has the like: the clock's `Date` on answers, the buffered answer, the story builder's cursor, and the command's clock flags and shutdown. They are the candidates if the shared part grows.

**Pages.** The four REST pages, B6, B10 and four new ones (B56 to B59) were read on 2026-12-27. What they settled: the scope is asked before what a token reaches; a revoked token is a 401; a slug's letters. A test's avatar is the pages' own example, which is the MD5 of the address beside it. New questions: K23 to K25.

**For later cards**

- [Serving an operation](../../docs/buildkite.md#serving-an-operation) is the recipe. The token, its scopes and the path's organisation are checked before a method runs.
- K3: the first write with a body has to decide what a body the decoder refuses is answered with; today it would be the twin's 500. The first list with more than one page is K3's too: `Link` is tested by a table, as a token has one organisation. And the first `env` needs GitHub's `sortmaps` step, which has to move out of `internal/github` for that.
- K5: ogen refuses a build number that isn't a number before the handler, which is a 500 until it is made a 404.
- K6: an agent's `job` can't be null in the generated type, and an agent needs a form of actor. The blob store (`-blob-dir`) comes with logs.
- K9: on a wall clock nothing wakes the twin by itself; what is due waits for a request.
- GraphQL would want `authenticate` and the limits out of `rest`.

**To ship it**: a second binary in `scripts/release/build.sh` and its archive, a Dockerfile and a workflow job beside `github-twin`'s, a smoke test of its `-version`, and a seed to put in the image. `main.version` is there for `-ldflags`.

`mise run verify` exit 0, `mise run gen:check` exit 0, `mise run contracts` 209 of 209. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: pages of `buildkite.com/docs` only.

### After the review

An independent review found the shape sound and these to fix, each now with a test that failed before:

- **Asking for the rate limits was counted and refused**, which two pages rule out. The operation is marked `x-uncounted`, held against the page. It still answers its 501: its body has GraphQL's and MCP's limits, which the twin has nothing to say of.
- **`GET /_twin/events` had the machine's `Date`.** GitHub's `dated` moved to `internal/engine/dated`, and both twins use it.
- **`GET /` needs no token**, as its own example has none. The comparison with the pages now sees an example that sends none.
- **A token expiring past the year 9999** in UTC is refused, as is such a `-clock-start`. `/_twin/clock` takes one still ([backlog](../backlog/saved-log-wont-load.md)).
- **A path isn't cleaned**: `organizations//builds` was a redirect to the organisation `builds`.
- **A body sent slowly held the twin**, in both twins and on `POST /_twin/events` too. `control.LimitBody` became `control.ReadBody`, which reads it first; one helper, so GitHub's twin is fixed here as well.
- **A list's or a nested body is checked once**, as a rule: what builds a part gives an `object`.
- Changes that no test noticed (an address stored unfolded, the check that a statement changed a row, one limit clearing the other, a broken twin's status, `X-Forwarded-Proto`) are now seen.
- **Not fixed**: a scheduled event that a live one made invalid leaves a log that doesn't load. It is the engine's: [backlog](../backlog/saved-log-wont-load.md).

In place of what is said above of the engine: it gained `control.ReadBody`, `engine/dated` and `control/controltest`, and `Date` is no longer Buildkite's own.
