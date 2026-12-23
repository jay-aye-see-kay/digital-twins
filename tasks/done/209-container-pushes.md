# 209: Pushing an image

Depends on: 207.

In parallel with: 210.

## Goal

Pushing an image, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

Upload sessions in both forms, cancel, mounts, manifests by tag and digest, `DELETE`'s 405. A first push makes the package.

## Out of scope

What the design gives to another card.

## Done when

- [x] Go-containerregistry pushes an image and an index in parallel uploads and pulls them back the same; the saved log and blob directory load as the same world; a refused push appends nothing; a 1 GB layer streams with memory bounded, and a 10 GB one in a test that runs on request.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

An image is pushed to the twin as to ghcr.io: blobs in one `PUT` or in chunks, mounts from another package, manifests by tag and digest, and the 405 of a `DELETE`. The answers, and how sure each is, are in [packages](../../docs/packages.md#pushing). The code is `registry/container/uploads.go` and `pushes.go`.

**For 210, 211 and 213**

- **210**: `handler.record` (`pushes.go`) is the one place a push appends, by `Writer().Append` with the caller's credential. The same manifest pushed again is an event too, which made no version (K6). A push by an index's client is an event for each platform, then one for the index.
- **211**: an upload's bytes are read in `handler.receive`, and a manifest's in `handler.push`, both without the twin. A body cut off keeps the session and what had come: `cut_off` on an upload, then a `GET` of the offset, is a resume.
- **213**: no real `docker` was tried. A `Location` has no query, an upload may come without a `Content-Length`, and a manifest with no `Content-Type` is refused by name. A blob's `Content-Type` isn't looked at.

**Decided here**

- A refused manifest is never a file. One over 64 KiB has to be in the store for the event's check, and nothing deletes a blob, so `Store.Offer` holds it in memory for the check and `Keep` stores it as the event is recorded.
- Requests at once on one upload wait for each other, without the twin. So a client that was cut off and asks for the offset gets the one the twin ended at, not one still moving.
- A session that is cut off stays, to be resumed; it stores no blob. A wrong digest, a body longer or shorter than its range, one over 10 GB and a caller who may no longer push end it and remove its file.
- "10 GB" is taken as 10 × 2³⁰ bytes, the larger reading ([K12](../../docs/packages.md#open-questions)).
- A layer that was uploaded and whose manifest never comes, or is refused, stays in the blob directory, as the design has nothing deleting a blob. It is served to nobody once the process ends.

**Where the design was wrong or silent**

- It had what a manifest's `sha512` digest gets as a refusal by name, and the domain said it was malformed. It is declined now.
- A `GET` of an upload asks for `push`, where every other `GET` asks for `pull`.

**Sizes.** `TestLargeLayer` pushes, names and pulls one layer through the redirect, and bounds all that twin and client allocate at 4 MiB. 1 GiB takes 1.9 s and 432 KiB; with `TWIN_BLOB_GIB=10`, 10 GiB takes 16 s and 465 KiB. The generated stream it shares with card 200's test is now `blob/blobtest`.

`mise run verify` passes, and fidelity has 0 unexplained. The new concurrent code passed with `-race`, three times. What the agreement suite selects, samples or skips didn't change.
