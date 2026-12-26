# 287: Redaction leaves a registry's content alone

Depends on: 218

## Goal

What somebody pushed to a registry is captured by value, so that a digest in a capture can be checked against the body it names, and the capturing machine's address still never reaches a file.

## Context

The IPv4 redaction in `scripts/capture/redact.jq` changed the index that [card 218](218-probe-public-registries.md) captured: it took the first four parts of four version numbers for addresses ([the note](../backlog/capture-library-registries.md)). [219](../ready/219-capture-private-packages.md) compares content by digest, so it needs this first. Needs no account and no request to GitHub.

A body whose own bytes have the digest it was asked for by, or that its answer names, was fixed when it was pushed. It can't hold the address of whoever is reading it.

## In scope

- In a registry's exchange, a body whose exact bytes hash to that digest keeps its IPv4-shaped strings. The hash is computed, never taken from a header's word alone. Headers, URLs, and every other body are redacted as now.
- Tokens, signatures and known secrets are still redacted in such a body, and the last check before a file is written stays.
- Every other capture script saves what it saves today.
- Offline tests: a body with a version of four parts and more; an error that names the caller's address; a body whose digest header is false.
- [Raw captures](../../docs/raw-captures.md#redactions) says the rule, and the backlog note drops the item.

## Out of scope

- The capture already made, which isn't edited or made again.
- `GET /meta`'s addresses ([note](../backlog/meta-ipv4-ranges.md)), and the rest of what 219 needs.

## Done when

- [x] The tests above pass, and fail with the change taken out.
- [x] `mise run verify` passes.

## Outcome

**Built**: a registry's body whose exact bytes have the digest it goes by keeps its IPv4-shaped strings. `lib.sh` compares the hash it already computed with the digests that `registry.jq` finds in the URL and in `Docker-Content-Digest`, and tells `redact.jq` yes or no. The rule is in [raw captures](../../docs/raw-captures.md#what-was-pushed). The body stays in memory until it is redacted, and the search for secrets is of the same text as before.

**Decided here**:

- Only a 200 counts. An error that names a true digest of itself fits the card's rule as written, but it was made for its caller and may name their address, which the goal forbids.
- "Its answer names" is `Docker-Content-Digest`, not an `ETag`, which a server may compute from any body.
- SHA-256 only. The SHA-1 in an npm tarball's URL isn't looked at, and a packument has no digest, so both are redacted as before.
- A later run of `redact.jq` over a registry's saved files needs `--argjson pushed true`, or it takes the versions they kept.

**Tests**: three new ones in `scripts/capture/registries_test.go`, and none changed. They fail with the change taken out, and with each guard taken out alone: the comparison, the 200, the headers' redaction, the tokens' and the last search. Over every file in `captures/`, `redact.jq` as the other scripts call it writes what it wrote before, with emails redacted and without.

**Left for 219**: a body is still saved as parsed JSON, without its spacing, and a URL's query, a token and (if asked) an email are still redacted in it. Content that has one of those can't be checked against its digest from the file; the note of `CAPTURE_SHA256` can say it matched.

**Found**: the capture tests can pass from Go's cache when only a script changed ([card 289](289-evidence-tidy-ups.md)). The runs above were with `-count=1`.

The card doesn't change what the agreement suite selects, samples or skips.

`mise run verify` passes. `mise run fidelity`: total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), as before; no recording moved.
