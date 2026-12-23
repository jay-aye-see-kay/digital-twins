# 212: The npm package model

Depends on: 208 (both add events to `pkgdomain`), 204.

In parallel with: 211.

## Goal

The npm package model, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`npm_version_published`, `npm_tag_set`, `npm_tag_removed`; the `repository` link; the builder's `NPM(…).Publish` and an npm package or two in the story; the reader that takes a publish's JSON as a stream and sends the tarball to the store as it is decoded.

## Out of scope

What the design gives to another card.

## Done when

- [x] A 200 MB publish body is read with memory bounded, whatever order its members come in; the story's tarballs are ones `npm` and `tar` unpack.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

npm's packages are in the log and the projection, told by the story builder, with the reader of a publish's body. No route serves them yet. The rules, how sure each is and what is refused are in [packages](../../docs/packages.md#npms-model).

**The events** are `npm_version_published`, `npm_tag_set` and `npm_tag_removed`, checked in `pkgdomain/events_npm.go` with `npm.go`. A refusal wraps `eventlog.ErrExists` (the version is there), `pkgdomain.ErrTooLarge` (256 MB), `ErrManifest` (the manifest isn't the version's, or its hashes aren't the tarball's), `blob.ErrMissing`, or `ErrDeclined` (an open question); a bad name, version or tag is `eventlog.ErrInvalid` alone.

**For 214**: `Twin.Packages().Packument(ctx, viewer, name)`, inside `Exclusive`.

- It has the `Package`, its `Tags` in byte order, and its `Versions`, oldest first, each with `Manifest` (JSON), `Tarball` (`Digest`, `Size`, `Shasum`, `Integrity`), `Publisher` and `PublishedAt`. The abbreviated form is the same manifests with fewer members; nothing works out `hasInstallScript` yet.
- `time.modified` is `Package.UpdatedAt`. A manifest's `dist.tarball` is the client's guess and has to be replaced.
- One tarball is `VersionByName(…).NPM`. Ask `Authorise` first: it refuses a public package without a token (K16), which the reads alone don't.
- A name is `pkgdomain.ParseName(pkgdomain.NPM, "@acme/web")`.

**For 215**: `npm.ReadPublish(body, store)` gives a `Publish`, whose `Event()` is the event to append.

- Call it without the lock, and append under it. The tarball is in the store by then, and stays if the append is refused, as an unnamed layer does.
- The caller compares `Name` with the URL's. `Members` has the rest of the document: `access` is `null` from npm 11 unless asked for, and nothing looks at it.
- Its errors are `ErrBody` (malformed), `blob.ErrCut` (the connection), and `pkgdomain`'s `ErrManifest`, `ErrTooLarge` and `ErrDeclined`.
- A body captured from npm 11.19.1 on loopback was read whole. It isn't kept: the fixture is 215's.

**For 216**: `Version` has the name, `description`, `license`, tags and times for npm too, and `NPM` in place of `Container`. `packageAccess` in `service_package.go` still answers 501 for npm. `versionObj` always writes `metadata.container`, which npm's doesn't have. The three events are in the webhook's `silent` list, under `registry_package`.

**Memory.** `TestLargePublish` reads a 200 MB tarball made as it is read: 150 KiB allocated with the tarball last, 108 KiB with it first, by the reader and the sender together. The bound is 2 MiB.

**The story** has two npm packages at its end, so no ID moved: `@acme/label` (three versions, `latest`, `next` and `stable`, public) and `@acme/pallet` (linked to `acme/depot`, depending on the label). `tar` unpacks every tarball, and npm installs the two from their files with no network and node runs them; each test is skipped where its tool is missing, and none was here. Digests are literals in the builder's and the story's tests.

**Where the design was wrong or silent**

- `npm_tag_removed` has no `version`: a request to remove a tag names none, and the log knows it.
- A tarball that isn't in its event isn't hashed by the domain, as reading 256 MB in a tick is too much. `ReadPublish` hashes it as it arrives; a hand-made seed with a wrong hash for a large one loads.
- **K34**: GitHub's guide and npm's policy disagree on whether a deleted version may be published again, so that is refused by name, after its package was deleted too. Containers keep 208's reading.
- **K35**: `latest` can't lose its version or be removed. So the newest version of most packages can't be deleted, which 216's deletes will meet: worth a capture.
- **K36**: what npm's client doesn't send, or nothing documents: build metadata, missing or other hashes, a `license` that isn't a string.
- A first version published under another tag gets `latest` too (believed): npm's registry says every package has it.
- **Access** by npm's row of the table is a container's, for every viewer and an App's tokens (`TestNPMAccess`), but for K16. No rule changed.
- No library was added for versions: their grammar is one regular expression.

The access tests now compare each package's versions and tags between the domain and the projection too, after every event.

The one new goroutine is a test's. The reader's tests passed with `-race`. What the agreement suite selects, samples or skips didn't change.

`mise run verify` passes, and fidelity has 0 unexplained.
