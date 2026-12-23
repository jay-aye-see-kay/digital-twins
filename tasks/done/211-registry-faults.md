# 211: Registry faults

Depends on: 209.

In parallel with: 212.

## Goal

Registry faults, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`registry` in a rule; `too_many_requests`, `bad_gateway`, `service_unavailable`, `cut_off`.

## Out of scope

What the design gives to another card.

## Done when

- [x] Go-containerregistry's own retry gets an image through a scripted 503, and a layer cut off halfway fails its digest; an existing rule never counts a registry's request; [faults](../../docs/faults.md) has the effects.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A fault rule with `registry` (`container` or `npm`) fails that registry's requests: `too_many_requests`, `bad_gateway`, `service_unavailable` and `cut_off`. How rules match and what each effect answers is in [faults](../../docs/faults.md#registries). The code is `internal/github/registry/faults.go`, and the match is in `Origin.Front`, holding the twin.

**The two rule spaces** are one comparison in `Rule.Matches`: the rule's `registry` is the request's, and the API's is empty. `TestARuleIsOfOneOrigin` scripts `/**` on the API, the container registry and npm at once, and each rule counts only its own origin's requests.

**What go-containerregistry did**, unmodified. Its waits between tries are set to nothing in the test, with `remote.WithRetryBackoff`; the twin has no timer.

- One failure at each step (a push's `HEAD`, `POST`, `PATCH` and manifest `PUT`, then a pull's token, manifest, redirect and blob) is retried, and the push and the pull end well. A 502 that doesn't end is its `transport.Error`, until the rules are cleared.
- A layer cut off half way is an `unexpected EOF` after half its bytes, as the whole length was promised, so before its digest is checked. The next pull is whole.
- An upload cut off is begun again, in another session: this client never resumes. The image is whole and is one event. A client written in the test asks the offset, and goes on.

**Decided here**

- `cut_off` needs `bytes`, 0 included. A body no longer than that isn't cut, though the rule has fired. So a rule to cut a layer names `/_blobs/*`: `/v2/…/blobs/<digest>` is the redirect, with no body.
- Whether a request or its answer is cut is whether the request has a body.
- The handlers know nothing of faults: a cut is a failed read or write to them, and the connection is closed once they have returned, so an upload's session has its offset by then.
- A 502 and a 503 keep the registry's constant headers (believed). K18 now asks for that, and for `Retry-After` on a 429.

**For 213**: `docker` waits in real time between tries, so script few failures (`times`). Whether it resumes an upload isn't tried. Over TLS a cut ends the HTTP/2 stream, not the connection.

**For 214 and 215**: npm's origin has every effect already, on paths that are a 501 today. Its 429 is `{"error":"too many requests"}`, believed. `path` is matched decoded, so `/@acme%2fweb` is `/@acme/web`. A tarball is cut on `/_blobs/*`, and a publish on its `PUT`.

**For 219**: no 429, 502 or 503 is to be provoked; K18 is settled only if one comes by itself.

The new concurrent code passed with `-race`, three times. What the agreement suite selects, samples or skips didn't change. `mise run verify` passes, and fidelity has 0 unexplained.
