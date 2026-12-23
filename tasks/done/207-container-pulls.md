# 207: Pulling an image

Depends on: 204, 205.

In parallel with: 208.

## Goal

Pulling an image, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

Manifests, blobs with the redirect and `Range`, `HEAD`, tags and their pages, referrers as ghcr answers.

## Out of scope

What the design gives to another card.

## Done when

- [x] Go-containerregistry pulls, validates and lists the story's private image as someone who may, and is refused as someone who may not; a pull that has begun ends well though the package is deleted.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A container image is pulled from the twin as from ghcr.io: manifests by tag and digest, blobs through the redirect, tags in pages, and referrers' 404. The answers, and how sure each is, are in [packages](../../docs/packages.md#pulling). The code is `registry/container/pulls.go` and `registry/tickets.go`.

**For 209**

- `route` parses a path into a `target` (`repository`, `kind`, `reference`) and sends a `GET` or `HEAD` to `handler.pull`. Every other method passes `access` and is still a 501, a `DELETE` too. So is a `GET` of `blobs/uploads/<id>`, which `pull` answers after asking access for a `Pull`: an upload's offset may want `Publish`.
- `handler.blob` knows only blobs that a manifest of the package names. A layer uploaded or mounted and not named yet needs adding there, for the `HEAD` before a push.
- With a push's bearer, on a package that isn't there yet, a manifest, a blob and the tags are each their own 404.

**For 214**: `registry.Tickets` is shared, with a key for each registry's name; `handler.ticketed` is the few lines that serve one.

**Where the design was wrong or silent**

- go-containerregistry's full `validate` reads a layer only as gzip, and the story's layers are plain tars, which OCI allows. So the story's images are checked with its `Fast` mode, and by reading each layer against its digest and diff ID. A gzip image and its index, pushed as events in the test, pass the full validation.
- How many tags ghcr lists with no `n`, and the most it takes, isn't known: K25, for 218 to probe. The twin lists all.
- A ticket outlives its holder's access, as the design has it: whoever was redirected could have had the bytes then.
- K10's own observation, that `*/*` didn't return a manifest, disagrees with what the twin does until it is probed, which is to return it.

**The delete** isn't an event until 208. `TestAPullOutlivesItsPackage` stops reading a 32 MiB layer after 1,000 bytes, makes the package private, sees a new request refused, removes the layer's file from the store, and reads the rest. 208 can add its event there.

**Dependencies.** The client's `remote` package adds two indirect modules to `go.mod`, for tests: `google/go-cmp`, and `klauspost/compress` at v1.20.5. The client asks for v1.20.3; this was done offline, and the later one was in the module cache.

`mise run verify` passes, and fidelity has 0 unexplained. The new concurrent tests passed with `-race`. What the agreement suite selects, samples or skips didn't change.
