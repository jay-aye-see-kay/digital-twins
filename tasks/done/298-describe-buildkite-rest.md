# 298: Buildkite's REST API described

Depends on: none

## Goal and scope

`specs/buildkite/rest.yaml`, written from the REST pages: an operation for each documented endpoint, and schemas for what slice 1 serves, each field with its page. The generated route table, answering "not implemented". `specs/buildkite/schema.graphql` pinned by commit, if K8 allows.

## Context

Card K1 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted. K8 there is the licence of the schema: read it, and pin the schema only if it allows. Needs no account.

## Done when

- [x] Every endpoint of the pages read has a route.
- [x] A test names a documented endpoint that has none.
- [x] The description validates.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

Buildkite's REST API is described, and every endpoint it documents has a route that answers "not implemented". No engine and no server: that is K2. How it works is in [the design](../../docs/buildkite.md#the-description).

**Built**

- `specs/buildkite/rest.yaml`: 296 operations on 199 paths, with schemas for slice 1. It was first drafted by a throwaway script from the pages' tables and examples, then corrected; it is a hand-edited file from here on, and the script isn't kept.
- `specs/buildkite/pages/`, `schema.graphql` and `LICENSE`, copied from `buildkite/docs` at `a3f5e1e0`, with `pins.env` and `refresh.sh` (verify is offline; `update` clones).
- `internal/buildkite/rest`: the route table, its matcher and `Unimplemented`; `gen`, `restdesc` (reads the description, validates it with ogen's parser, checks a body against a schema) and `docpages` (reads the pages).
- `gen:buildkite` in `mise.toml`, and its lines in `scripts/gen-check.sh` (run: exit 0).

**Tests.** The description is compared with the pages both ways, and broken on purpose in 66 ways, each of which is seen. What they see and what they don't is in [the design](../../docs/buildkite.md#the-description). No existing assertion of the repository changed.

**Decisions**

- K8: the documentation repository is MIT, checked at the pinned commit, so the schema and the pages are copied with the notice.
- A field seen only in an example is **not** made nullable, which changes the design's rule: a null needs evidence or a label.
- `required` is what every example has. Schemas are closed.
- The router is Buildkite's own, some sixty lines, not GitHub's shared: neither twin may import the other.

**The design doc** was read against the pages again, and corrected: `[skip ci]` makes no build (422, `ci_skip`); the scheduled-job expiry is the organisation's setting; a cancelled dependency isn't covered by `allow_dependency_failure`; a trigger step's creator is the last unblocker first; a blocked build whose `blocked_state` is `running` is cancelled at its lifetime, and one that passes or fails so sends no webhook; REST has `exit_status`; five job states were missing. K4, K12, K13, K14 and K16 are narrower, K2 is answered in part (its UUID observation is card 299's), and K17 to K22 are new, most from pages that contradict themselves.

**For later cards**

- K2: in a trial, ogen v1.25.0 generated the whole description and the result compiled, after [three changes](../../docs/buildkite.md#the-description) that K2's trim must make: the builds lists' `branch[]`, `commit[]` and `state[]`, an agent's `job`, and the default `{}`. The trial isn't a test. `go-faster/yaml` is now a direct dependency.
- K3: the slug rules are a partial the pages include (`platform/_deriving_a_pipeline_slug_from_the_pipelines_name.md`), not copied. `POST pipelines` and `POST queues` are each one operation for two sections of the pages.
- K4: `concurrency` can now be a map (`limit`, `group`, `method`, `cancel_in_progress`).
- K5: the shape of the IDs is in the design's "IDs" and K2.
- K6 and K8: jobs, logs, artifacts and annotations each have an address by job alone and one by build. A log also has `HEAD` and a suffix `Range`.
- [Buildkite cards](../backlog/buildkite-cards.md) still says none is done: K1 is this card.

**Network.** Two anonymous clones of `github.com/buildkite/docs`, and one `git fetch` of this repository. No API of GitHub's or Buildkite's.

`mise run verify` exit 0. Fidelity total unmoved by this card, 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed. Nothing the agreement suite selects, samples or skips changed, and no mutants were run.

### After the review

An independent review confirmed the paths, scopes, types and router, and found that the first version of this Outcome claimed more for the tests than they did: of its 22 deliberate errors 14 passed. Second commit:

- **Missing refusals**, documented in prose: queue metrics' 404, the three artifact lists' 422, the three GitHub webhook operations' 404, two bodies of a queue update's 422, and `No organization found` on every operation under an organisation.
- **A documented body refused**: `hostedAgents` now takes a recommendation's `macosVersion`.
- **Found by the new tests, not the review**: `queues/list-queue-recommendations` was described as a paginated list, and its page says it isn't one.
- **Added**: no token for the catalogue, the analytics description and `/v2/meta`; the rate-limit headers; the values, defaults and maximums the pages give parameters and requests. A `minimum: 1` on `page`, which no page has, is gone. A percent-encoded literal in a path matches.
- **Tests**: the kinds of error the review listed are all in `mistakes_test.go` (a parameter dropped, invented or retyped; `per_page`'s default and maximum; a field removed or retyped; a value replaced; `required` changed; a status added; an answer's schema removed; `Link` removed), with others. The review's own 22 weren't handed over, so these are rewritten from its list. Whether an operation is described no longer hangs on its 429: the slice's pages are listed.
