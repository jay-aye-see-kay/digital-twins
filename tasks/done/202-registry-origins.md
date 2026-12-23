# 202: Registry origins

Depends on: 200.

In parallel with: 201.

## Goal

Registry origins, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`-container-addr`, `-npm-addr`, the URLs and the TLS pair; listeners that start and stop with the server; the two-step request (decide under the lock, stream without it); each registry's error shape and its 501; its constant headers. Every path is a 501 but npm's `/-/ping`. No projection.

## Out of scope

What the design gives to another card.

## Done when

- [x] A slow client that is halfway through a long answer doesn't hold up an API request; both origins stop cleanly with a transfer in progress; [server](../../docs/server.md) has the flags, and its concurrency section the new rule.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Both registries are origins of the binary, off unless given an address: every path is a 501 in the registry's own shape, but for npm's `GET /-/ping`. The rules are in [packages](../../docs/packages.md#origins), the flags and the concurrency rule in [server](../../docs/server.md#concurrency). Nothing was added to `go.mod`.

**For 205, 207, 209, 211 and 214**, in `internal/github/registry`:

```go
o.Run(w, r, func(r *http.Request) (registry.Answer, error) { // holds the twin
	// who, whether, what: read or write the twin, open a blob
	return registry.Blob(store, digest, header) // or any func(w, r)
}) // the Answer runs here, without the twin
```

- `Decide` has no `ResponseWriter` and its request's body gives `ErrBody`, so it can't wait for a client. Its error is the twin's own (a 500); a refusal is an `Answer`. It mustn't call `Run` itself: that deadlocks.
- An `Answer` may call `Run` again. That is a push: decide who, take the bytes with `Store.Upload` (`defer u.Cancel()`), then `Run` to append. A small body, a manifest's, is read before `Run`.
- `registry.Blob` opens the blob in the `Decide`, so a delete afterwards doesn't end the pull. It serves `Range`; a range that can't be met is net/http's 416 in plain text, which 207 may want in the registry's shape.
- `Origin.URL(r)` is the root for the realm, `Location` and tarball URLs (`-container-url`, `-npm-url`). Nothing uses it yet, so those two flags change no answer.
- `Origin.Front` wraps each registry's handler. It counts the request holding the twin, where 211 matches its rules, and sets the constant headers, which a handler can delete (205: a repository's 401 and the bad bearer's 403 lack two).
- Routes go in `container` and `npm`. Neither uses `http.ServeMux`, which answers an unclean path with a redirect of its own and can't match a container's name, as that has slashes.

**Decided here**

- Stopping cuts a registry's transfers at once, with no grace: 5 s is no use to a 10 GB layer. The API keeps its 5 s. The command now waits for every handler to return, the API's too, before it closes the twin and the blob store; before, one that outlived the 5 s could use them closed.
- A failure of one server stops them all.

**Tests.** `TestASlowPullHoldsNothingUp` reads 1,000 bytes of a 32 MiB answer, far more than the sockets hold, then has the API read and write, then reads the rest. `TestASlowPushHoldsNothingUp` stops half way through a body, on a pipe. `TestStopWithTransfersInProgress` stops the command's own servers with a pull and a push open on each, over HTTP and HTTPS (HTTP/2), and checks that no handler runs, no upload is left and nothing waited. As no route transfers anything yet, all three put a handler of their own on the origin. Each was seen to fail with its rule broken: the answer run under the lock, and the wait for handlers taken out.

**Found in the design**

- It observed `X-GitHub-Edge-Region` and `Strict-Transport-Security` without noting their values. The first isn't sent; the second has the API's value (believed). 218's probe should save whole headers, and the content type of ghcr's errors.

**New backlog idea:** [the Date header is the machine's](../backlog/date-header-clock.md). It made `TestAnonymousCache`, which this card doesn't touch, fail in one run of `verify`, when a second passed between its two reads.

`mise run verify` passes, on the run after that one; fidelity has 0 unexplained. The new concurrent code passed once with `-race`. What the agreement suite selects, samples or skips didn't change.
