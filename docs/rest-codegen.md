# REST codegen

> How the twin's REST API is generated from GitHub's OpenAPI descriptions: ogen for the operations we implement, a generated route table for the rest, and why.

## Decision

- **Route table for all of GitHub's REST API.** `internal/github/rest/routes_gen.go` lists every operation in GitHub's description (1,281 at the pinned commit) with its method, path template, `operationId` and documentation URL. Every request is matched against it first. A path GitHub doesn't have gets GitHub's 404, and any operation the twin doesn't serve gets "not implemented".
- **ogen only for the operations we implement.** The [operations table](../internal/github/optable/optable.go) has a row for each, by `operationId`. A generator (`internal/github/rest/gen`) trims GitHub's description to those operations and the components they reach, and ogen generates a typed server from that (`internal/github/rest/oas`). All of it is committed, so a clone builds and `go install` works without fetching specs.
- **Generated from the 2022-11-28 description.** It's the default version. The two versions have the same operations (the generator fails if that changes). 2026-03-10's differences are served without duplicating handlers: the generator makes a field that 2026-03-10 removes optional, and a handler sets it only for 2022-11-28 ([REST organisation domain](rest-organisation.md#rest-api-versions)).

```mermaid
flowchart LR
  req[Request] --> rt{Route table}
  rt -- no match --> nf[404, GitHub's body]
  rt -- match --> v{X-GitHub-Api-Version}
  v -- unknown --> e400[400]
  v -- retired at the clock's now --> e410[410]
  v -- ok --> g{In the operations table?}
  g -- no --> ni[501 not implemented]
  g -- yes --> m{Accept a media type it serves?}
  m -- no --> nm[501 not implemented: media type]
  m -- yes --> ogen[ogen server] --> h[Handler, or 501 until implemented]
```

## Evidence

Measured 2026-11-29 on the 2022-11-28 description at the pinned commit, ogen v1.25.0, Go 1.27.4.

|  | Whole description, server only | Implemented operations (20) |
| --- | --- | --- |
| Generates as published | No: fails on the first schema it can't handle | Yes |
| Preparation needed | 33 parameter schemas hoisted to named schemas (name collisions), 3 `oneOf` merges patched (actions policies, rulesets), 1 component renamed (code scanning), 1 field renamed (`validate` clashes with ogen's `Validate()`) | Query parameters loosened (below); no patches |
| Operations ogen skips | 101 of 1,281 (complex `anyOf`, discriminators, same-name sum types, nested arrays in form parameters), none of them v1 reads | none |
| Generated code | 1.27M lines, 36 MB | 53k lines, 1.4 MB (33k lines, 0.8 MB after the served schemas were cut to `fields.txt`) |
| Generation | 4 s | 2 s |
| Cold build | 29 s (97 s CPU) | 6 s; cold build plus the package's tests 8 s |
| Binary | 9.6 MB | 6.3 MB |

Generating the whole description would still not give "everything returns not implemented", because of the 101 skipped operations, and 36 MB of generated code is too much to commit. The route table gives every operation the same answer at a fraction of the cost. oapi-codegen wasn't tried: ogen works, and the sandbox refused an unpinned `go run …@latest`. Pin it as a tool to compare if ogen becomes a problem.

## The trimmed description

`gen` writes `internal/github/rest/openapi.json` (committed, about 130 KB, readable in review):

- only the listed operations, with their path-level parameters, in route-table order
- only the components they reach, transitively, sorted by section and name
- no OpenAPI example maps (most of the description's size; ogen ignores them)
- **a path parameter that is a number or a name made a string** (`workflow_id`, by `idOrName`): the handler tells them apart, as ogen can't.
- **query parameters loosened to optional plain strings.** GitHub ignores malformed or out-of-range query values (observed 2026-11-29: `per_page=abc`, `page=abc` and `type=bogus` return 200 with the defaults, and `per_page=1000` is capped at 100). ogen would reject them with a 400, so handlers parse query values and apply GitHub's defaults themselves.

Path parameters keep their types. One that doesn't decode (`pulls/abc`, a number past 64 bits) names nothing, so `apiError` answers the operation's 404, as GitHub does (captured: `media-types` 041), not ogen's decoding error.

Key order is kept from GitHub's description, so the generated types list fields in GitHub's order.

**Fields the twin doesn't model** are left out of responses, never zero-filled (see [domain.md](domain.md#unimplemented-fields-and-operations)). ogen makes required fields non-optional, so its encoder would write zeros. [`fields.txt`](../internal/github/rest/fields.txt) lists, per schema, the properties the twin serves, and `gen` cuts each listed schema down to them (and its `required` list to match), so the others aren't in the generated type at all. Besides that, for the properties it keeps:

- `default` is dropped, because ogen's decoder would fill a field the twin left out (`has_downloads: true`);
- a property that `2026-03-10` no longer has is made optional (`has_downloads`), so a handler can leave it out for that version.

**A body can be loosened by hand** where clients send more than the description allows: `checkRunBody`, and `protectionBody` (a branch protection `PUT`'s `contexts` optional, its switches nullable), each with its reason in `trim.go`.

**ogen sends what a handler built, or fails** (`bodiesAndAnswers`). A handler makes a body as a JSON object, `obj`, and has it decoded into the generated type (`decodeInto` in `rep.go`), which ogen encodes. So in every schema that only 2xx answers reach:

- `additionalProperties` is `false` unless GitHub's description says something of it. The decoder then refuses a key that isn't in the type, which would else be lost, and the request is a 500.
- A string has no `format`, as Go would write some values another way: `url.URL` escapes a URI template (`…/keys{/key_id}`), and `time.Time` drops the milliseconds and the offset that a few of GitHub's times have.

A client may send more than the description has. So a schema that a request body reaches refuses nothing, unless GitHub's own does, and one that answers have too (`app-permissions`, `webhook-config`) keeps what else it is given, in the type's `AdditionalProps`.

**Request bodies lose their defaults too** (also `bodiesAndAnswers`): every schema a served operation's request body reaches, inline or through a `$ref`, has `default` dropped. ogen's decoder would otherwise fill a property the body left out, so a handler couldn't tell "sent the default" from "not sent", and a PATCH (`repos/update`) would set every defaulted property it didn't mention. A handler applies GitHub's default itself where it needs one ([writes](writes.md#the-pieces-every-write-uses)). Query parameters are already plain strings, so theirs are gone.

`gen` fails if a listed property isn't in the schema, or if a schema that a 2xx response of a served operation reaches has properties but isn't listed. Two more forms: a dotted name (`pull-request.head`, `commit.commit.tree`, stepping into an array's items) cuts an inline object inside a schema the same way, and `gen` fails on a kept inline object that isn't listed; and a property ending in `?` is made nullable, for a field GitHub sends as `null` where its description says it can't be (a review comment's `line` once outdated, observed). A `$ref` to a component becomes an `allOf` of that one component with `nullable` (a pull request's `head.repo` once its fork is deleted, captured), so the component stays non-null everywhere else and ogen gives the property a `Nil<Type>`. An object schema without properties (`empty-object`) needs no listing. Adding a field is adding its name to `fields.txt` and setting it in the handler; a test pins each representation's keys.

### Overlay

A few properties GitHub sends aren't in its pinned description: `archived_at` on the labels inside an issue or a pull request (the label component has it), and `secret_scanning_validity_checks_enabled` on an owner's organisation. [`overlay.txt`](../internal/github/rest/overlay.txt) adds each to every version's description as `gen` loads it, before anything else reads it, with its schema and the property it follows, and cites the captures that show it. `fields.txt` then lists it like any other. `gen` fails if GitHub's description already has the property, so an entry can't outlive the gap. The reverse, `set property dropped-in=<version>`, takes out of that version's description a property GitHub doesn't send in it, so the trim makes it optional, as for a property a later version removes: `repo-search-result-item`'s `has_downloads` in 2026-03-10, which the description still requires (captured); `gen` fails if the property isn't there. It can also let a property be null that GitHub sends null and the description doesn't (`set property nullable`: a pull request's `auto_merge` texts).

## Bodies written past the encoder

Every implemented operation goes through ogen, which routes it, parses its parameters and calls its handler. A few bodies can't come from ogen's encoder, so the handler puts the body on the exchange and returns `errTextBody`, and the error handler writes it as given (`textBody` in `media.go`):

| Operation | Why not the encoder |
| --- | --- |
| A pull request's `diff` and `patch` | text in a media type the description doesn't list |
| `GET /zen` (`meta/get-zen`) | ogen's encoder writes `text/plain; charset=utf-8`; GitHub sends `text/plain;charset=utf-8` |
| `GET /octocat` (`meta/get-octocat`) | ogen's encoder would serve it, but it shares `/zen`'s path, which keeps the two plain-text operations' headers in one place |
| `GET /meta` (`meta/get`) | a pinned constant, sent byte for byte in GitHub's key order (`meta.json`); the test checks it fits `api-overview` |
| `GET /rate_limit` (`rate-limit/get`) | GitHub's body has resources the description lacks, in its own order ([rate limits](rate-limits.md)) |
| The star lists (`activity/list-stargazers-for-repo`, `list-repos-starred-by-user`, `list-repos-starred-by-authenticated-user`) with `application/vnd.github.star+json` | the description gives the star media type's body as a second content type or as an `anyOf` of the two arrays, which ogen can't generate ("complex anyOf"); `gen` drops it (`defaultMedia` in `trim.go`: any `*.star+json` content type, and an `anyOf` whose other branch is an array of `stargazer` or `starred-repository`, failing on any other `anyOf`), so ogen serves the default JSON and the handler writes the wrapped one |
| The four event operations (`issues/list-events`, `get-event`, `list-events-for-repo`, `list-events-for-timeline`) | the description's body is an anyOf of some thirty event shapes (and `issue-event` with an embedded issue the shapes lack); `gen` cuts it to any JSON (`anyResponses` in `trim.go`), so no event schema is generated or listed in `fields.txt`, and the handlers write the objects |
| The asynchronous merge (`pulls/merge-async`, `pulls/get-merge-async-result`) | the result's `details` is an anyOf of four objects ("complex anyOf"); `gen` cuts every response to any JSON (`asyncMergeResponses` in `trim.go`, which keeps merge-async's request body and cuts the 400 and 409 too, as they share the schema), and the handler writes the bodies |
| A branch's protection, its review and checks parts (`repos/get-` and `update-branch-protection`, `repos/get-` and `update-pull-request-review-protection`, `repos/get-status-checks-protection`, `repos/update-status-check-protection`), and who may push (`repos/get-access-restrictions` and its lists of users, teams and Apps) | the captured key order isn't the description's, and switches it marks optional are always there; `gen` cuts the 2xx body to any JSON (`anyResponses`), and one function writes the rule (`protectionObj` in `service_protection.go`) |
| A repository's rulesets (`repos/get-repo-rulesets`, `get-`, `create-` and `update-repo-ruleset`, a branch's rules and a ruleset's history) | the rules are a oneOf of some twenty-five objects, and which keys there are depends on who asks; `gen` cuts the 2xx body and the request to any JSON (`anyResponses`, `anyBodies`), one function writes a ruleset (`rulesetObj` in `service_ruleset.go`), and `TestRulesetSchemas` checks it against both descriptions |
| The events feed's five (`activity/list-public-events`, `list-repo-events` and the others of [the feed](events-feed.md)) | an event's `payload` is a oneOf of sixteen objects; `gen` cuts the 200 to any JSON |
| `GET /users/{u}/subscriptions` with nothing to show | GitHub answers 204 with no body (captured), which the description doesn't list; `textBody` with `status` 204 writes no body and no `Content-Type` |

`GET /zen` and `GET /octocat` are text from outside the API's conventions: no `X-GitHub-Media-Type`, no OAuth headers, no ETag or cache headers (captured: org-users). `GET /octocat` spends nothing and reports a budget with nothing used. The zen phrases are every one recorded across the captures, drawn from the twin's seeded source (`twin.Draws`); GitHub's own pick is a declared nothing-to-fix divergence (`causeGitHubRandom`).

## Routing

GitHub's behaviour, observed 2026-11-29, that the twin copies:

- The route is resolved before the version: an unknown path with a bad version is a 404.
- A method a path doesn't have is a 404, not a 405 ([`HEAD`](#head) aside).
- An unknown route's 404 has no `X-GitHub-Api-Version-Selected`. Every response from a known route has it, except the version errors.
- The 404 body is `{"message": "Not Found", "documentation_url": "https://docs.github.com/rest", "status": "404"}`.

Matching is by path segment: a literal beats a parameter, and a parameter matches one non-empty segment. `{path}`, `{ref}`, `{branch}` and `{basehead}` at the end of a template also span several segments when nothing narrower matches, because they can hold slashes (believed). A `{path}` tail also matches an empty last segment, so `contents/` (the repository's root) is `repos/get-content` (captured 2026-12-02: GitHub answers it as the root's contents). Version rules are in "REST API versions" in [domain.md](domain.md).

### HEAD

A `HEAD` is served as the `GET` of its path, aliases and by-ID URLs included, and answers with its status and headers and no body. A path GitHub has no `GET` on is a 404, and an operation the twin doesn't serve is a 501, as for the `GET`.

**Captured**, on `GET /` only (`captures/20261203T121724Z-root`, replayed as the `root` scenario):

- The headers are the `GET`'s, name for name, with the same ETag for each caller (steps 007, 014, 021, 028).
- `Content-Length` is the length the `GET`'s body has: 2262. The replay doesn't compare that header, so `TestHeadRootLength` pins it.
- It costs one `core` request: anonymously the count goes from 13 to 14 (006, 007), and charlie's opens a window with 1 used (028; its reset is an hour after the answer). Alpha's and admin's were counted on GitHub's [other counter](rate-limits.md#windows-observed), so they don't show a cost.
- A bad token's is the `GET`'s 401 (031). Neither has a `Content-Length` on GitHub; the twin sends one on both.

**Believed**, from HTTP's rule (RFC 9110, section 9.3.2):

- Every other route does the same: `Link`, a 404, a 501, a condition (`If-None-Match` with the current ETag is a 304, free for a token) and the cost.
- `Content-Length` is there on every answer but a 204 and a 304, also where GitHub streams the `GET` without one (a token's non-empty `pulls/list`).
- [The shared cache](consistency.md#the-shared-cache), when on, answers an anonymous `HEAD` with the `GET` it kept, and keeps nothing for a `HEAD`.

A [fault rule](faults.md) with no `method` counts a `HEAD`; one with `"method": "GET"` doesn't, since a rule's method is the one sent. GraphQL's endpoint has no `HEAD`: it answers 400 (`transport not supported`), as it does a `GET` (believed; GitHub's isn't captured). The [package registries](packages.md) route their own.

## Not implemented

```json
{
  "message": "not implemented",
  "documentation_url": "https://docs.github.com/rest/orgs/orgs#get-an-organization",
  "operation": "orgs/get",
  "status": "501"
}
```

501 is a status the real API doesn't return on these routes, so a consumer can't mistake it for GitHub. The same body comes from the route table (operations not generated) and from ogen's `UnimplementedHandler` (generated, not yet implemented). A GitHub media type in `Accept` that the operation doesn't serve gets it too, with the message `not implemented: media type <type>` ([media types](rest-pull-requests.md#media-types)).

## Regenerating

    mise run gen      # refresh.sh (fetch and verify the pinned specs), then each generator whose inputs changed
    mise run -f gen   # every generator, changed or not (mise's flags go before the task name)

- **Deterministic maps**: ogen encodes a schema's `additionalProperties` by ranging over a Go map, whose order is random, so one answer could be different bytes and ETags from read to read (an App's `permissions` beyond the five the description names). `go generate` runs `internal/genfile/sortmaps` after ogen, for Buildkite's server too, which rewrites each such loop in `oas_json_gen.go` to range over the sorted keys, and fails if a map loop is left unsorted.
- To implement an operation: add its row to the operations table (`internal/github/optable`, in its domain's file; `optable.go` says what each column means) and the fields of the schemas it returns to `fields.txt`, run `mise run gen`, and implement the method on the ogen `Handler` (`internal/github/rest/service.go`).
- To move the spec pins: `specs/github/refresh.sh update`, then `mise run gen`, and review the diff of `openapi.json` and `routes_gen.go`.
- `mise run verify` runs `gen` first, so the generated files can't drift from the pins and the operations table. The generator is byte-stable.
- ogen is pinned in `go.mod` as a `tool`. `ogen.yml` turns on only the server and the unimplemented handler, and doesn't skip unsupported features: an operation we list must generate, or generation fails.
- Generated Go files carry the `DO NOT EDIT` header, so lint skips them. `openapi.json` is excluded from oxfmt.

### Inputs

`mise run gen:rest` runs `go generate ./internal/github/rest/...` (`gen`, then ogen), and mise skips it while none of its `sources` in `mise.toml` has changed since it last succeeded:

| Input | Why |
| --- | --- |
| `specs/github/api.github.com.*.json` | GitHub's descriptions, one per API version, fetched by `refresh.sh` |
| `internal/github/optable/*.txt`, `internal/github/rest/fields.txt` | what is served |
| `internal/github/rest/overlay.txt` | properties GitHub sends that its description lacks |
| `internal/github/rest/gen/*.go`, `internal/genfile/*.go` | the trim, the route table and the omitted fields |
| `internal/genfile/sortmaps/*.go` | the order of a map's keys |
| `internal/github/rest/generate.go` | the `go:generate` lines and their flags |
| `internal/github/rest/ogen.yml` | ogen's configuration |
| `go.mod` | ogen's version, and Go's |
| `openapi.json`, `routes_gen.go`, `omitted_gen.go`, `oas/*.go` | what it generates, so a hand edit or a deleted file is regenerated |

**A new input to the generator needs adding to `sources`**, or a change to it won't regenerate. `gen` writes its three files only when their content changes; ogen's `-clean` rewrites `oas/`, which costs only a rebuild, since Go keys its caches on Go files' content. `mise run gen:check` shows that touching each input re-runs this generator and not gqlgen. How mise decides, and its blind spots (`mise run -f gen` covers them), are in [GraphQL codegen](graphql-codegen.md#inputs).
