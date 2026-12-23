# 242: HEAD on REST routes

Depends on: none.

## Goal

`HEAD` on a REST `GET` route answers as the `GET` would, with its status and headers and no body, so a client that probes a URL works.

## Context

GitHub's REST API answers `HEAD` on its `GET` routes (believed: HTTP's rule, and what clients that probe a URL rely on). The twin's route table has only the methods in GitHub's description, so `HEAD` is a 404 on every route. `scripts/capture/root.sh` recorded `HEAD /` for each persona and a bad token (card [040](040-rest-api-root.md)): that capture is the evidence for one route's headers and cost. Everything else is believed.

## In scope

- Route `HEAD` to the `GET` operation: the same status, headers (`Link`, ETag, rate-limit headers, `Content-Type`; `Content-Length` as the capture has it), no body. A route that is "not implemented" for `GET` is so for `HEAD`. A path with no `GET` keeps its answer.
- The rate-limit budget: as the capture of `HEAD /` shows; say which.
- Conditional requests (`If-None-Match`) and faults apply as for the `GET`.
- The fidelity replay counts any method but `GET` as a write and skips it. Make a recorded `HEAD` a read, and replay the recorded `HEAD /` steps if a recording has them. Don't edit a recording.
- GraphQL's endpoint and the registries are out: say what they answer today in the doc and leave them.

## Out of scope

`OPTIONS`. Recording more routes.

## Done when

- [x] `HEAD` is tested on the root, a list with a `Link` header, a 404, a 304 and a "not implemented" route, in both API versions.
- [x] The doc for REST quirks says what is captured (the root) and what is believed.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

**The Context was out of date.** Card [044](044-record-api-root.md) already routed `HEAD` to the `GET` operation when it recorded the root (3 December), and the replay has counted `HEAD` as a read since card 020: the five recorded `HEAD /` steps (`root` 007, 014, 021, 028, 031) were already replayed. The backlog idea wasn't taken out then. So the replay's method handling is unchanged, and this card closed what was still wrong:

- **By-ID and alias URLs were a 404.** `HEAD` of a `rel="next"` link (`/organizations/{id}/repos`), of `git/refs` and of `contents` matched on the request's own method. `ServeHTTP` now turns a `HEAD` into its `GET` before any routing.
- **No `Content-Length` on a longer body.** Over HTTP, net/http gives it only for a body that fits its 2 KB buffer, so the root's 2262 was missing. The replay doesn't compare that header, so it didn't show. The server now sets it (`buffer.dropBody`).
- **The anonymous shared cache ignored `HEAD`**, so with it on, a `HEAD` and a `GET` of one URL could disagree. A kept `GET` now answers a `HEAD`; a `HEAD` is never kept (believed).

**Captured** (root only) and **believed** (everything else) are in [REST codegen](../../docs/rest-codegen.md#head). The capture settles the budget: one `core` request, anonymously and with a token.

**Tests** (`internal/server/head_test.go`) compare each `HEAD` with its `GET`, status and every header, over HTTP and in both versions: the root, a list with a `Link`, a 404, a 204, a 304, a 501, a bad token, a path with only a `POST`, a search and `/rate_limit`; also a by-ID link, a fault, the shared cache and GraphQL's endpoint.

**Decision.** A fault rule with `"method": "GET"` still doesn't match a `HEAD`, as `TestFaultWindowsAndMatching` had it; a rule with no method does.

**Fidelity.** `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`, as on main: the `HEAD` steps were already in the count, and none of them diverges.

What the agreement suite selects, samples and skips is unchanged. Nothing for the backlog.
