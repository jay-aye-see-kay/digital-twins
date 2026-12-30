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

- [x] In a test for each twin: a busy world (webhooks owed, a budget half spent, a rule half used, an upload half done) dumped and loaded in process answers the next requests, and mints the next tokens, as the first does.

## Outcome

An image of a twin is its whole world. `TestABusyWorldGoesOn` of each twin (`internal/npm/server`, `internal/twin`, `internal/buildkite/server`), with `TestAnUploadGoesOnFromAnImage` for GitHub's container registry, dumps a busy one and has both go on: the same answers, webhooks and tokens, and at the end the same rows.

**The shape**

- **One transaction for each request** (`Shell.Exclusive`, `Projection.Atomically`). It commits whatever the answer's status is, a fault rule's 5xx too. Only a fault of the twin's own rolls it back, and the clock with it. A write that is refused inside it leaves nothing.
- **`Held.UseUp`** is how rows change that requests use up: budgets, fault counts, stream positions, uploads, a call that is blocked. It has no actor and no number, and no check, change or system touches those tables. Its comment has the rule, and it has few callers.
- **`internal/engine/standing.go`** has the engine's own rows: `clock` (time, mode, step, seed), `streams`, `refused_own`, and the blobs. `engine.NewState` makes a state of them and a twin's modules, and `Shell.stand` reads them.
- **Blobs** (`internal/blob`) are `blobs` and `blob_chunks`, of 256 KiB. A write brings bytes of any size and the engine keeps them after its check, in its transaction, or it names a blob that is there. An upload is a blob with no digest yet, whose row says where its hash stands. **Nothing but a cancel removes one that is never ended**; before, a process took its own with it as it stopped.
- **The outbox** is the table `calls`, whose bodies are made with the write. In memory is only which one is being sent, and an image has that as owed.
- **GitHub's**: `feed_items`, `budgets`, `fault_hits`, and `internal/github/served` for counts of requests, the shared cache, and the container registry's uploads and tokens.

**For 410**

- `Shell.stand(nil, nil)` reads the clock and the source again, as the image has them. Then `Shell.clock`, `random`, `stood` and `own` are right, but the clock is another `*clock.Clock`: who was given the old one as it was made, such as GitHub's `rest.New`, has to be made again or ask the twin.
- **Keys drawn as a server is made go stale** when a running twin gets a state with another seed: `rest`'s signers of links in GitHub's `server.New` (`joblog`, `artifact`, `releaseasset`) and the container registry's `newTokens`. Buildkite's `Twin.Links` is made for each request.
- Also in memory, and to be let go: the outbox's `inFlight`, the container registry's `turns`, `Kept` values, the feed's `floor`, npm's `Tarballs` (by digest, so never wrong) and git's directory, which is by repository ID and would be another world's.
- **An on-disk database** needs nothing from here. The state is in memory now, blobs too, so a 10 GB layer needs 410's flag.

**What went**: `-blob-dir` of all three twins, `-git-dir`, `/_twin/blobs`, the file store, inline blobs and their 64 KiB, `Tx.OnCommit`, `Outbox.Loaded`, compressed bodies (`pack.go`), `Call.Make`, Buildkite's `webhook_attempts`, and the feed's, limits' and faults' maps. `engine.Config.Around` is a list.

**Tests**

- **No longer red**: `TestEventsThatNameBlobs`. **`TestManifestsRefused` still is**: a refused manifest would leave nothing now, but GitHub's package checks aren't there until 404, so it isn't refused. Nothing else changed colour.
- **Gone with what they tested**: those of the file store, of `/_twin/blobs`, of the two flags, of compressed bodies, and of a text over 64 KiB having to be put first.
- **Memory is measured as the peak of the heap** (`blobtest.Peak`), with 256 MiB where it was 1 GiB, as the state is in memory.
- The registries' tests start from an image, as they couldn't with a blob store.

**What is slower**: [408's list](../ready/408-delete-the-log.md#slow-for-now). SQLite took an index of every `state` for each question that names one, a scan for each write: so `calls` has none.
