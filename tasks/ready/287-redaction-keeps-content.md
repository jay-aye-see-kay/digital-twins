# 287: Redaction leaves a registry's content alone

Depends on: 218

## Goal

What somebody pushed to a registry is captured by value, so that a digest in a capture can be checked against the body it names, and the capturing machine's address still never reaches a file.

## Context

The IPv4 redaction in `scripts/capture/redact.jq` changed the index that [card 218](../done/218-probe-public-registries.md) captured: it took the first four parts of four version numbers for addresses ([the note](../backlog/capture-library-registries.md)). [219](219-capture-private-packages.md) compares content by digest, so it needs this first. Needs no account and no request to GitHub.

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

- [ ] The tests above pass, and fail with the change taken out.
- [ ] `mise run verify` passes.
