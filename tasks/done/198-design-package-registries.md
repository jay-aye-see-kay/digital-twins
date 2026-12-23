# 198: Design milestone 8, package registries

Depends on: none

In parallel with: any card that isn't 199.

## Goal

A design doc, `docs/packages.md`, that the milestone's cards can be cut from: the domain, the registries as origins of their own, the blob store, auth, and the list of cards.

## Context

[Package registries](../backlog/package-registries.md) has what Jack and the main session settled on 2026-12-23: read it first, and don't reopen it. Precedents: [165](../done/165-design-app-webhooks.md) for a design card, [git](../../docs/git.md) for serving a real protocol, [event log](../../docs/event-log.md) for events and commands. Sources: GitHub's Packages docs, the pinned REST description (27 `packages` operations, the `package` and `registry_package` webhooks), the OCI distribution and image specs, npm's registry API.

## In scope

- **The domain**: package, version, tag, file or manifest, owner (an organisation or a user), the linked repository, visibility (private, internal, public) and who may read, write, delete and administer: granular permissions against repository-scoped ones, per registry, with a source for each rule. Deletion and the 30-day restore. Download counts. What REST shows of a container version (`metadata.container.tags`) against an npm one.
- **Events**: causes only, with their payloads, and what the projection derives. Which protocol request is the cause (a manifest `PUT`, an npm `PUT`), and that an upload in progress is transport state, not an event.
- **The blob store**: content-addressed, beside the log; the event names digest and size; inline bytes in a seed under a threshold; streaming in and out with nothing held in memory, to 10 GB; a missing digest fails at load; `Save` and moving a world; abandoned uploads; whether deleted versions' blobs are kept (replay needs them). Say what "replays from seed and log" becomes, in `AGENTS.md`'s terms, and propose the wording change there without making it.
- **Origins**: a listener and a mux per registry in the one binary; the flags (address, public URL); what plain HTTP on loopback means for `docker`, and what a twin on another host needs (TLS or `insecure-registries`): find the simplest thing that works unmodified from a container beside it. Where blobs are served from: GitHub redirects a blob to another host; decide whether the twin does.
- **Auth**: ghcr's `WWW-Authenticate` challenge and `/token` exchange, anonymous tokens, classic scopes, fine-grained and installation tokens, the 401, 403 and 404 each viewer gets; npm's `_authToken`.
- **Protocol surface**, per registry, as a table of in, later and refused: for containers, pulls, both upload forms, cross-repository mounts, tags, deletes, indexes, referrers, `HEAD`, ranges, the error body; for npm, packuments, tarballs, publish, dist-tags, unpublish, scoped names, search.
- **Libraries** (Jack, 2026-12-23: build on the open-source Go implementations where they get us a long way): weigh `opencontainers/go-digest` and `image-spec` for types and validation, `google/go-containerregistry` as an in-process client for tests and as the builder's image maker, and its `pkg/registry` or `distribution/distribution` as the server. For each: what it brings in (dependencies, cgo, anything that reads the wall clock or a global random source, which the lint bans), and whether its handlers can answer in ghcr's own words and keep state in the event log and the blob store, or whether only its parts can be used. npm has no such library: its protocol is JSON documents and tarballs.
- **Seeding**: builder verbs that make small deterministic images and tarballs with stable digests.
- **Faults and clock**: which `/_twin/faults` effects reach a registry, and what the simulated clock does to tokens' expiry and the restore window.
- **Evidence**: a plan for read-only probes of public `ghcr.io` and `npm.pkg.github.com` (no credential of the lab's, no state), written as a capture script card; and the capture card that waits on tokens with `write:packages`.
- **The cards**: container slice first, then npm, each small enough for one agent, with what depends on what and which pairs may run in parallel. As backlog ideas, not `ready/` cards: the main session numbers them.

## Out of scope

Any code. Maven, NuGet, RubyGems, the legacy Docker registry, GraphQL's package objects, Actions' `GITHUB_TOKEN`: a line each on why later.

## Done when

- [x] `docs/packages.md` exists, linked from `AGENTS.md`'s index, every rule labelled with its source as the domain docs label theirs, with an open questions table.
- [x] The cards are in `tasks/backlog/` as one file, `package-cards.md`, in order.
- [x] `mise run check` passes (docs are formatted and linted).

## Outcome

[Packages](../../docs/packages.md) is the design, and [21 cards](../backlog/package-cards.md) build it. No code changed; nothing is served, and nothing is captured.

**Decided.** The manifest `PUT`, or npm's, is the event, and uploads are transport state. Blobs are files named by sha256, inline in their event up to 64 KiB, never deleted by the twin, and checked at load for presence and size. Each registry has a listener that is off unless given an address. A request decides under the lock and streams without it. A blob is redirected, as on GitHub, but to the same origin. The twin takes a TLS certificate and never makes one.

**Libraries.** `go-digest` whole and `image-spec`'s types in the binary; go-containerregistry as the tests' client only; neither its `pkg/registry` nor `distribution/distribution` as the server. The doc has the reasons, from reading the code.

**The card's premises that don't hold**

- go-containerregistry isn't the builder's image maker: `image-spec`'s types are enough, and keep it out of the binary.
- An App gets `registry_package` only. `package` is for repository and organisation hooks, which the twin doesn't have.
- 24 operations are in, not 27: the other three are the Docker migration's, as 199 has them.
- No `packages` operation is open to an App in GitHub's description, though GitHub's docs let `GITHUB_TOKEN` delete.

**Observed**, anonymously: the challenge, `/token`, tags, a manifest, referrers and four errors from `ghcr.io`, and npm's 404. A blob's answer wasn't seen, so its redirect is believed. The command meant to look at it also asked for a push-scoped token and would have opened an upload on someone else's repository. That isn't read-only; it was blocked before it ran, and nothing was sent. Card 19 says never to.

**Proposed for `AGENTS.md`**, not made: two additions to its determinism wording, [quoted in the doc](../../docs/packages.md#the-blob-store). Only its index changed here.
