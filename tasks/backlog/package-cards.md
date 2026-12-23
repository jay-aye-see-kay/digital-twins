# Package cards

Milestone 8's cards, in order, for the main session to number. [Packages](../../docs/packages.md) is the design each builds and updates: a card turns its part from "will" to "does", and says there what it found otherwise. [199](../ready/199-scope-packages-milestone.md) scopes the milestone and can run beside card 1 or 19.

Every card also: takes its refusals from the design's open questions by number, adds nothing to the binary's dependencies that the design doesn't name, and ends with `mise run verify`. New concurrent code is run once with `-race`, scoped by `-run`.

```mermaid
flowchart LR
    c1[1 blobs] --> c2[2 model] --> c4[4 access] --> c6[6 sign in]
    c1 --> c3[3 origins] --> c6
    c2 --> c5[5 images] --> c8[8 pulls]
    c6 --> c8 --> c10[10 pushes] --> c12[12 faults] --> c14[14 docker]
    c4 --> c7[7 REST reads] --> c9[9 deletes] --> c14
    c5 --> c7
    c7 --> c11[11 webhook]
    c9 --> c13[13 npm model] --> c15[15 npm reads] --> c16[16 npm publish] --> c18[18 npm client]
    c8 --> c15
    c11 --> c17[17 npm elsewhere]
    c13 --> c17 --> c18
```

**Pairs that share no files** but the lists every card appends to: 1 with 199, 2 with 3, 4 with 5, 6 with 7, 8 with 9, 10 with 11, 12 with 13, 14 with 15, 16 with 17. 19 goes with any, and best first: its answers settle questions that 6, 8 and 15 would otherwise refuse.

## The container slice

### 1. The blob store

Depends on: none.

`internal/blob`: write a stream under its digest, open, stat, inline up to 64 KiB, `uploads/` per process. `opencontainers/go-digest` joins `go.mod`. `-blob-dir`. `GET /_twin/blobs`, and `GET` and `PUT /_twin/blobs/{digest}`, streamed without the lock. The type an event names a blob with (`digest`, `size`, `data`), and how a domain asks whether the store has one: `domains.All` keeps its signature and knows inline blobs only, and the twin builds its domains with the store.

Done when: a 1 GB blob goes in and out with memory in use bounded by a test; a wrong digest, a wrong size and a cut stream leave nothing under a digest; [server](../../docs/server.md) has the flag and the endpoints. The rules for a load are tested in 2, which has the first event.

### 2. The package model

Depends on: 1.

`pkgdomain` and `pkgproj`: `container_manifest_pushed`; packages, versions, tags, what a manifest names; labels and annotations, and the link they make; `package_linked`, `package_unlinked`. `image-spec`'s types. Reads through a `pkgproj.Reader`. Visibility is a column, always private so far, and only the owner reads.

Done when: a seed of a tagged image, an index and a moved tag projects, rebuilds the same and saves to the same bytes; a load that lacks blobs names every one.

### 3. Registry origins

Depends on: 1.

`-container-addr`, `-npm-addr`, the URLs and the TLS pair; listeners that start and stop with the server; the two-step request (decide under the lock, stream without it); each registry's error shape and its 501; its constant headers. Every path is a 501 but npm's `/-/ping`. No projection.

Done when: a slow client that is halfway through a long answer doesn't hold up an API request; both origins stop cleanly with a transfer in progress; [server](../../docs/server.md) has the flags, and its concurrency section the new rule.

### 4. Package access

Depends on: 2.

Roles from every row of the design's table; grants, inheritance, visibility and `org_package_settings_changed`; what a credential narrows, an installation's reach included, as one function that all origins and REST call. Each list and lookup binds the credential's `AccessKey`.

Done when: a table test has every base-world viewer against a private, internal, public, inherited and granted package, for read, write and admin.

### 5. Images in the story builder

Depends on: 2.

`Package(…).Image`, `.Index`, `.Tag`; a story, `packages`, with an organisation's private, inherited and public images and a user's. The base world doesn't change, so no ID moves. Card 4's verbs (`Grant`, `Public`) are added by whichever of the two lands second.

Done when: the story is generated, checked for staleness as the others are, and in [base world](../../docs/base-world.md).

### 6. Signing in to the container registry

Depends on: 3, 4.

The challenge, `/token` and the bearer, as the design's table; the credential and access checked again on each request; `docker login`'s sequence. go-containerregistry joins `go.mod` for tests, with the `depguard` rule.

Done when: each viewer kind has its answer for a private, a public and a missing package, and those for private and missing are the same bytes; a revoked token, an expired installation token and a package made private each stop a client that is signed in.

### 7. Packages over REST: reads

Depends on: 4, 5.

The twelve `GET`s, both versions, their `optable` rows; `state=deleted` is empty so far. Contract examples and a workflow test: list, get, page through versions, find a tag's digest.

Done when: every viewer kind and scope is tested over each of the three owner forms, and the agreement suite's REST-only list says why there is no GraphQL side.

### 8. Pulling an image

Depends on: 5, 6.

Manifests, blobs with the redirect and `Range`, `HEAD`, tags and their pages, referrers as ghcr answers.

Done when: go-containerregistry pulls, validates and lists the story's private image as someone who may, and is refused as someone who may not; a pull that has begun ends well though the package is deleted.

### 9. Deleting and restoring

Depends on: 7.

The four events, twelve operations, the 30 days, `package_downloads_recorded` and the 5,000 rule.

Done when: a workflow deletes a version, sees it under `state=deleted`, restores it with its tag, and can't once the clock has moved 30 days; who may do each is tested by role and scope.

### 10. Pushing an image

Depends on: 8.

Upload sessions in both forms, cancel, mounts, manifests by tag and digest, `DELETE`'s 405. A first push makes the package.

Done when: go-containerregistry pushes an image and an index in parallel uploads and pulls them back the same; the saved log and blob directory load as the same world; a refused push appends nothing; a 1 GB layer streams with memory bounded, and a 10 GB one in a test that runs on request.

### 11. The `registry_package` webhook

Depends on: 7.

The family for `published`, its permission, and `withheld` for K6 and K17. `package` stays with the other hooks.

Done when: an App with `packages: read` is told of a push to a package of a repository it reaches, and one without isn't; [webhooks](../../docs/webhooks.md) has the row.

### 12. Registry faults

Depends on: 10.

`registry` in a rule; `too_many_requests`, `bad_gateway`, `service_unavailable`, `cut_off`.

Done when: go-containerregistry's own retry gets an image through a scripted 503, and a layer cut off halfway fails its digest; an existing rule never counts a registry's request; [faults](../../docs/faults.md) has the effects.

### 14. A real `docker`

Depends on: 9, 10, 12.

A test that runs `docker` against the twin (login, push, pull, an index), skipped without a daemon; the certificate path, with `curl` as its client; a section on how to run it, for a daemon on the machine, Docker Desktop, a container beside the twin, and `ghcr.io` names; the Docker image's documentation of the ports.

Done when: each way in the design's table has been tried, or says it wasn't.

## The npm slice

### 13. The npm package model

Depends on: 9 (both add events to `pkgdomain`), 5.

`npm_version_published`, `npm_tag_set`, `npm_tag_removed`; the `repository` link; the builder's `NPM(…).Publish` and an npm package or two in the story; the reader that takes a publish's JSON as a stream and sends the tarball to the store as it is decoded.

Done when: a 200 MB publish body is read with memory bounded, whatever order its members come in; the story's tarballs are ones `npm` and `tar` unpack.

### 15. Installing from npm's registry

Depends on: 3, 8 (the redirect), 13.

The bearer, the packument, tarballs, dist-tags to read.

Done when: a client written in the test resolves a range, follows the tarball's URL and checks its `integrity`; a package the caller can't read answers as one that isn't there.

### 16. Publishing to npm's registry

Depends on: 15.

`PUT`, dist-tags to write, the refusals of names, sizes and existing versions.

Done when: what `libnpmpublish` sends, kept as a fixture, publishes and installs back the same; a refused publish appends nothing.

### 17. npm over REST and webhooks

Depends on: 11, 13.

npm's half of the REST objects, its deletes and restores, and `registry_package` with `npm_metadata`.

Done when: 7's, 9's and 11's tests have npm rows.

### 18. A real `npm`

Depends on: 16, 17.

`nodejs` joins the flake. `npm publish`, `install`, `dist-tag`, `view`, with the version pinned as [gh's](../../docs/tools-and-shipping.md) is; `cut_off` against its retry.

Done when: it runs in `mise run check`, with outbound access closed.

## Evidence

### 19. Probe the public registries

Depends on: none. Needs no account and no credential.

A capture script of anonymous `GET` and `HEAD` requests, a couple of dozen, to one public image and one public npm package: K7, K9, K10, K11, K13 and K16. It never asks for a push scope and never sends another method. Kept as raw captures, with ticket and token values redacted; no replay yet, as the lab world has no such package. Someone says yes before it is run.

Done when: the design's rules it settles say captured, with the step.

### 20. Capture private packages

Needs test org: Jack's tokens with `read:packages`, `write:packages` and `delete:packages`, an App with `packages: write`, and an admin that isn't flagged.

Depends on: 14 for the container half, 18 for npm's, so that a dry run against the twin comes first.

Every question 19 can't settle, in a run that makes, reads, deletes and restores small packages in the lab, as each persona, and removes them. K12 (a layer over 10 GB) isn't worth asking.

### 21. The milestone's check

Depends on: 20.

As [148](../ready/148-milestone-five-check.md): what still diverges, each with an owner.
