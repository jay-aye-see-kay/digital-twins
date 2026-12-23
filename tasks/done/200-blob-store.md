# 200: The blob store

Depends on: none.

In parallel with: 199.

## Goal

The blob store, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`internal/blob`: write a stream under its digest, open, stat, inline up to 64 KiB, `uploads/` per process. `opencontainers/go-digest` joins `go.mod`. `-blob-dir`. `GET /_twin/blobs`, and `GET` and `PUT /_twin/blobs/{digest}`, streamed without the lock. The type an event names a blob with (`digest`, `size`, `data`), and how a domain asks whether the store has one: `domains.All` keeps its signature and knows inline blobs only, and the twin builds its domains with the store.

## Out of scope

What the design gives to another card.

## Done when

- [x] A 1 GB blob goes in and out with memory in use bounded by a test; a wrong digest, a wrong size and a cut stream leave nothing under a digest; [server](../../docs/server.md) has the flag and the endpoints. The rules for a load are tested in 2, which has the first event.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Built `internal/blob` and joined it to the twin, the control plane and the command (`-blob-dir`). The rules are in [packages](../../docs/packages.md#the-blob-store), the flag and endpoints in [server](../../docs/server.md#control-plane). `AGENTS.md` has the two wording changes. `go-digest` is the one new dependency.

**For 201 and 202**

- An event names a blob with a `blob.Ref`: `{"digest", "size", "data"}`, `data` being base64 and only there at 64 KiB or less. `Store.Ref(digest)` makes one from what is stored, `blob.NewRef(bytes)` from bytes in hand. The payload has `Blobs() []blob.Ref` (`blob.Namer`), which `GET /_twin/blobs` and the storing of inline blobs go by.
- A domain asks `blob.Checker`'s `Check(ref)`. 201 names `domains.With`'s parameter, unused until then, and passes it to its domain. It wraps `blob.ErrMissing` in `eventlog.ErrReference` and the others in `ErrInvalid`, which the control plane answers with 422.
- `Twin.Blobs()` is the store, used outside `Exclusive`; `Store.Open` is an `*os.File`, so `http.ServeContent` streams it with `Range`. `Store.Upload` is an upload in pieces.

**Decided here**

- A small blob without its data is refused, as is a large one with it, so a log has one form. The design left open what happens to the first.
- The twin stores each recorded event's inline blobs before the projection sees it, so a reader opens any blob the same way. A scheduled event's are stored when it is due.
- A twin made without a store (most tests) takes inline blobs only, and answers `/_twin/blobs/{digest}` with 501.
- An upload directory's name comes from `os.MkdirTemp`, as the temporary `-git-dir`'s does: process IDs repeat between containers that share a directory. Nothing shows it.

**Size test.** `TestBlobMemoryIsBounded` puts and gets a generated blob over HTTP and bounds everything allocated, by twin and client together, at 4 MiB. `verify` runs it at 1 GiB (1.5 s, 199 KiB allocated), `check` (`-short`) at 64 MiB. On request, `TWIN_BLOB_GIB=10 mise run t -- ./internal/server -v -run TestBlobMemoryIsBounded`: 10 GiB took 16 s and 205 KiB. It needs the blob's size in free disk.

**Not covered**

- No event names a blob yet, so the list endpoint, the inline storing and the check at load are tested by their parts, with a payload of the tests' own. 201 tests them through the log.
- `eventlog.Load` stops at the first bad line. Listing every missing digest of the log, as the design asks, needs a pass of its own in 201.
- Files aren't synced, so a power cut can leave a bad one in a kept `-blob-dir`.

`mise run verify` fails on `TestOwnersAskedByLaterCauses` and `TestCodeOwnersAgree/later` alone, which fail on main without this card; fidelity has 0 unexplained. The new concurrent code passed once with `-race`. What the agreement suite selects, samples or skips didn't change.
