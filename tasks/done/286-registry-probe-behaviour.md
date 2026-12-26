# 286: The registries answer as the probe saw

Depends on: 218

## Goal

A client that GitHub's registries refuse is refused by the twin too, in GitHub's words, wherever [card 218](../done/218-probe-public-registries.md)'s capture shows it.

## Context

The list (`tasks/backlog/registry-probe-behaviour.md`, which this card removed) had nine differences, each with its step in `captures/20261225T053648Z-registries` and the code to change. Needs no account and no request to GitHub.

The capture shows few cases. This card says what to do beside each; what isn't captured is labelled believed or stays refused by name.

## In scope

- **A manifest and `Accept` (K10).** For OCI's index and manifest types: an `Accept` that names the type gets it, alone or among others (the latter believed). No `Accept`, `*/*`, and other types get the captured 404, in the index's words or the manifest's. A `HEAD` is refused as its `GET` is (believed). A partial wildcard, `application/*`, is refused by name. A manifest of a Docker type is served to an `Accept` that names it, and otherwise refused by name, for no `Accept` and `*/*` too. What isn't there stays `manifest unknown`.
- **The catalog (K11).** No token, and an anonymous token to pull, get their captured 401s, with the captured challenge and with or without the two headers. Any other token stays refused by name.
- **npm with no token (K16).** A public package's packument is the captured 401. Its tarball and dist-tags are too (believed: GitHub's guide asks for a token to install). A private package stays as one that isn't there.
- **npm with a token nobody issued (K16).** On a read of a public package, the captured 401 (captured for the packument, believed for the tarball and dist-tags). One that was revoked or has expired is the same (believed, as at the container registry). On a package that is private or isn't there, alike, and on a write, it stays refused by name.
- **Headers and bytes**: ghcr's `Strict-Transport-Security`; the blob 307's `Content-Type`; the newline that ends an error, the tags and `/token`'s answer (its length captured, the byte believed); `text/plain; charset=utf-8`, for `404 page not found` too (believed); no `Accept-Ranges` on a manifest or a blob's `HEAD`, where the redirect's target keeps it and its `Range`.
- The synthetic recording, made again. The [contracts](../../docs/contracts.md) and client tests that relied on the old answers.
- [Packages](../../docs/packages.md): the rules and open questions say what the twin does now. The backlog note goes, once what it says isn't evidenced is in the open questions.

## Out of scope

- A token's shape and life (K9), a ticket's life (K7), and a packument's form (K13).
- Any request to a real registry, and any edit to a capture or a recording of GitHub's.

## Done when

- [x] A test for each captured case compares the twin's status, headers and body with the capture's file, not with a copy of its words.
- [x] What stays refused by name has a test, and a bad token doesn't tell a private package from one that isn't there.
- [x] go-containerregistry's client, and `npm` and `docker` where they are installed, still push and pull.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

The twin now gives the captured answer to every one of the probe's 26 requests. The rules, and how sure we are of each, are in [packages](../../docs/packages.md#pulling).

**The capture as a test.** `TestTheProbesAnswers` (`internal/github/registry/captured_test.go`) reads the capture's files, makes a twin with public packages of the same names, sends it each request as it was sent and compares the status, every header with all its values (and that there is no other), the body and its `Content-Length`. Against the old code it fails on 25 of the 26: all but the redirected blob's bytes (021), which were right already. Not compared: the date, the request ID, the edge region, a token's own characters, what is inside the packages, a redirect's address beyond its digest, and, of the blob host's answer (021), all headers but `Content-Type` and `Accept-Ranges`.

**Decided here**, where the card left room:

- **A partial wildcard** is any but `*/*`: `text/*`, `*/json` and `application/*+json` too. What can't be read as a media type is refused by name like it, the manifest's own type with a broken parameter included. With the manifest's type beside either, the type counts; with `*/*`, it is still refused by name.
- **`q`** isn't weighed, as before, so a type with `q=0` is named. That is in K10.
- **The catalog**: a `HEAD` stays refused by name, as do an anonymous token for no scope, one nobody issued, and `Basic`.
- **`Range`** on a manifest or a blob's `HEAD` is ignored, and all of it is given: without `Accept-Ranges`, a 206 would be a promise the headers don't make (believed).
- **No newline** ends `/v2/`'s `{}`, `404 page not found` or npm's successes, which the card doesn't name and the capture doesn't show.
- **npm's 307** has no `Content-Type` still: the captured one is ghcr's.

**Access.** `Authorise` answers `ErrAnonymous`, not an open question, for a public npm package with no token. REST never gets that far: `Allows` refuses it a caller with no credential first. `TestNPMAccess` now checks over REST too, that every caller gets for each npm package what they get for a container alike. `TestABadTokenTellsNothing` has a token that nobody issued, a revoked one and an expired one read (`GET` and `HEAD`, four paths) and publish: private, inherited and missing packages are alike to the byte but for the name a request sent.

**Tests that relied on the old answers.** Clients name the manifest's type in `Accept`: the container tests' `with`, REST's two package workflows, `curl`'s, and the synthetic recording's three pulls. Expectations moved to the captured answers: the bodies' newline, `text/plain; charset=utf-8`, the catalog, and K16's rows and `npm view` (E401, not E501). `TestManifests`' table of `Accept`s is now `TestManifestsByAccept`, for all four types a manifest can have.

**The synthetic recording** was made again. It still asks for the catalog with a person's token, which is still refused by name.

**Real clients.** go-containerregistry and npm 11 push and pull in the suite. `TestRealDockerPushesAndPulls` is skipped by `verify` on this machine, as its rootless daemon can't reach the machine's loopback; run by hand in the daemon's own network (docker 26.1.5), it passes.

**Beside the domain doc**: [the v0.0.9 upgrade note](../../docs/releases/v0.0.9.md), as `curl` with no `Accept` stops getting a manifest, of Docker's types too, and so does `application/*`.

The card doesn't change what the agreement suite selects, samples or skips.

`mise run verify` passes. `mise run fidelity`: total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording of GitHub's moved.
