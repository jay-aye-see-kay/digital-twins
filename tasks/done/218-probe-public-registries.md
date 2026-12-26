# 218: Probe the public registries

Depends on: none. Needs no account and no credential.

## Goal

Probe the public registries, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

A capture script of anonymous `GET` and `HEAD` requests, a couple of dozen, to one public image and one public npm package: K7, K9, K10, K11, K13 and K16. It never asks for a push scope and never sends another method. Kept as raw captures, with ticket and token values redacted; no replay yet, as the lab world has no such package. Someone says yes before it is run.

## Out of scope

What the design gives to another card.

## Done when

- [x] The design's rules it settles say captured, with the step.

## Outcome

**Built**: the capture library reaches both registries, reading only, and `scripts/capture/registries.sh` is the probe. How they work, what they refuse and what they redact is in [raw captures](../../docs/raw-captures.md#running). `scripts/capture/registries_test.go` runs the probe offline against an invented GitHub, and `dry-run.sh` gives its twin the registries.

**Captured**: `captures/20261225T053648Z-registries`, 26 requests in one run, after Jack's yes. The npm package was to be `@github/local-action`, which had no package page, so it was changed before the run to `@github/mini-throttle`, which GitHub lists as public. One expectation in the test still had the old name during the run, so the test failed then; the script wasn't affected. It passes now.

**Checked in the files**: no token, no signed URL's signature and no personal data. The manifest holds Homebrew's sigstore attestations, whose signatures are public. The manifest and the config have the digests GitHub gave. The index has it once the first four parts of four Command Line Tools versions are put back, which the IPv4 redaction had taken for addresses. The capture is left as it is, and the redaction is in [the library's note](../backlog/capture-library-registries.md).

**Settled**, in [packages](../../docs/packages.md#open-questions):

- K7: a blob's `GET` is a 307 and its `HEAD` a 200.
- K10, for OCI's types: a manifest whose type `Accept` doesn't name is a 404, for `*/*` and no `Accept` too.
- K11, with no token and with one to pull: a 401.
- K16, for a public package's packument: a 401 with no token, and one in other words with a token nobody issued.

**Still open**:

- K9: a token was good after 332 s, and nothing says when it ends.
- K13: npm showed nobody a packument.
- K25: seven tags came whole, which shows no limit.
- What is left of K7, K10, K11 and K16 is in their rows.

**Contradicts the twin**: K10, K11 and K16, and five smaller things. This card changes no behaviour: what to change, by step and file, went to [card 286](286-registry-probe-behaviour.md).

**For 219**: K13, with a token that may read; the open parts above that take one; K25 with a package of many tags; and [what the library still lacks](../backlog/capture-library-registries.md).

The card doesn't change what the agreement suite selects, samples or skips.

`mise run verify` passes. `mise run fidelity`: total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording moved.
