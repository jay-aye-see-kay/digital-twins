# 242: HEAD on REST routes

Depends on: none.

## Goal

`HEAD` on a REST `GET` route answers as the `GET` would, with its status and headers and no body, so a client that probes a URL works.

## Context

GitHub's REST API answers `HEAD` on its `GET` routes (believed: HTTP's rule, and what clients that probe a URL rely on). The twin's route table has only the methods in GitHub's description, so `HEAD` is a 404 on every route. `scripts/capture/root.sh` recorded `HEAD /` for each persona and a bad token (card [040](../done/040-rest-api-root.md)): that capture is the evidence for one route's headers and cost. Everything else is believed.

## In scope

- Route `HEAD` to the `GET` operation: the same status, headers (`Link`, ETag, rate-limit headers, `Content-Type`; `Content-Length` as the capture has it), no body. A route that is "not implemented" for `GET` is so for `HEAD`. A path with no `GET` keeps its answer.
- The rate-limit budget: as the capture of `HEAD /` shows; say which.
- Conditional requests (`If-None-Match`) and faults apply as for the `GET`.
- The fidelity replay counts any method but `GET` as a write and skips it. Make a recorded `HEAD` a read, and replay the recorded `HEAD /` steps if a recording has them. Don't edit a recording.
- GraphQL's endpoint and the registries are out: say what they answer today in the doc and leave them.

## Out of scope

`OPTIONS`. Recording more routes.

## Done when

- [ ] `HEAD` is tested on the root, a list with a `Link` header, a 404, a 304 and a "not implemented" route, in both API versions.
- [ ] The doc for REST quirks says what is captured (the root) and what is believed.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
