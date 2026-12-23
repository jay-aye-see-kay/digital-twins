# 201: The package model

Depends on: 200.

In parallel with: 202.

## Goal

The package model, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`pkgdomain` and `pkgproj`: `container_manifest_pushed`; packages, versions, tags, what a manifest names; labels and annotations, and the link they make; `package_linked`, `package_unlinked`. `image-spec`'s types. Reads through a `pkgproj.Reader`. Visibility is a column, always private so far, and only the owner reads.

## Out of scope

What the design gives to another card.

## Done when

- [x] A seed of a tagged image, an index and a moved tag projects, rebuilds the same and saves to the same bytes; a load that lacks blobs names every one.
- [x] New concurrent code is run once with `-race`, scoped by `-run`. There is none.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Built `pkgdomain` and `pkgproj`, on the twin's blob store. The rules, tables and events are in [packages](../../docs/packages.md#as-built). `image-spec` is the one new dependency.

**For 203, 204 and 206**

- `Twin.Packages()` is the `pkgproj.Reader`, used inside `Exclusive`. A package is named by a `pkgdomain.Name` (`ParseName(kind, "acme/api/web")`, or `Package.FullName()`).

  | Method | Gives |
  | --- | --- |
  | `Package(ctx, v, name)` | One, with its owner, `RepoID`, version count, first publisher and times |
  | `Packages(ctx, v, owner, PackageQuery{Kind, Visibility, Page})` | An account's, oldest first |
  | `Versions(ctx, v, name, PageArgs)` | Newest first, each with its tags and, for a container, `Container` (digest, media type, size) |
  | `VersionByID`, `VersionByName`, `VersionByTag` | One version; a container's name is its digest |
  | `Tags(ctx, v, name, after, limit)` | In byte order, each with its version's name, and whether more follow |
  | `Blob(ctx, v, name, digest)` | A blob one of the package's images names |

  All answer `ErrNotFound` for what isn't there and what the viewer can't read, alike. The bytes are `Twin.Blobs()`'s, outside the lock.

- **203** widens two places: `readable` in `pkgproj/read.go` (SQL, already bound to `AccessKey`) and `writable` in `pkgdomain`. `packages.publisher_id` is the first publisher. There is no column for inheriting yet: a link made by a publish has it on, one by `package_linked` off.
- **204**: `pkgdomain/pkgtest` makes images and indexes for tests, small enough to replace with the builder. A platform's manifest is pushed before its index.
- **209**: a refused push wraps `pkgdomain.ErrDeclined` (501), `ErrManifest`, or `ErrManifestUnknown` or `blob.ErrMissing` (`MANIFEST_BLOB_UNKNOWN`).

**A load that lacks blobs** fails with the first line that needs one and then all of them: `line 10: event 10 (container_manifest_pushed): unknown reference: blob not found: sha256:…. The whole log lacks 3: sha256:… (65537 bytes), …`. A domain says what an event lacks (`eventlog.Completer`); scheduled events count too. A batch at `/_twin/events` names the first missing digest only.

**Where the design was wrong or silent**

- An index's annotation could never link a package: its platforms are pushed first, and the first publish was the only one that could. Now the label counts until the package has been linked once.
- An index's event has no `blobs`: what it names are versions of the package, which must be there.
- `blob.Checker` became `blob.Source`, with `Bytes`: a domain and the projection have to read manifests and configs, which can be over 64 KiB. Both are read whole, so over 4 MiB is refused by name.
- What isn't an image (a chart) takes its source from the manifest's annotations. Believed, from memory: the design has no source for it.
- A bad digest in an event at `/_twin/events` is a 422 like its other refusals; in a blob's path it stays a 400.

**Open, for 206 or 219**: GitHub's docs are remembered as limiting the description label to 512 characters and the licence to 256. That wasn't checked, as this was done offline, so the twin keeps both as sent. The order of `metadata.container.tags` and of the two listings is believed too.

`mise run verify` passes, and fidelity has 0 unexplained. What the agreement suite selects, samples or skips didn't change.
