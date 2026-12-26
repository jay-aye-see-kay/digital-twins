# 286: The registries answer as the probe saw

Depends on: 218

## Goal

A client that GitHub's registries refuse is refused by the twin too, in GitHub's words, wherever [card 218](../done/218-probe-public-registries.md)'s capture shows it.

## Context

[The list](../backlog/registry-probe-behaviour.md) has nine differences, each with its step in `captures/20261225T053648Z-registries` and the code to change. Needs no account and no request to GitHub.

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

- [ ] A test for each captured case compares the twin's status, headers and body with the capture's file, not with a copy of its words.
- [ ] What stays refused by name has a test, and a bad token doesn't tell a private package from one that isn't there.
- [ ] go-containerregistry's client, and `npm` and `docker` where they are installed, still push and pull.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
