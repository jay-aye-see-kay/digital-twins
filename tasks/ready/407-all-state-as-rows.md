# 407: All that affects an answer is a row

Depends on: 395

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

What the twins keep beside the database moves into it, so that the database is the whole world.

## Context

A snapshot must bring [everything back](../../docs/one-state.md#snapshots). In memory or on disk today: `internal/engine/outbox` (calls), `internal/feed`, `internal/ratelimit`, the counts of fault rules, the shared anonymous cache, uploads that aren't finished, `internal/blob`'s files, and where the random source stands.

## In scope

- Each as rows, written in the transaction or the request that changes it, for all three twins.
- Blobs in chunks, streamed in and out without holding the twin for as long as a client takes. Any size, and small ones no longer inline in the write that names them.
- The clock's time and mode, and the random seed and position.
- `-blob-dir`, `-git-dir` and `/_twin/blobs` go. git's bare repositories are a cache in a temporary directory, written again when asked for.

- A blob is kept in the write's transaction, after its check: `container` `TestManifestsRefused` and `server` `TestEventsThatNameBlobs` are red until then. `twin.Config.From` then takes any image, and the tests that build from a seed for want of it go back to images.

## Out of scope

- Serving a snapshot (410).

## Done when

- [ ] In a test for each twin: a busy world (webhooks owed, a budget half spent, a rule half used, an upload half done) dumped and loaded in process answers the next requests, and mints the next tokens, as the first does.
