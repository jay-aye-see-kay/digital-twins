# 321: What a third twin shares

Depends on: 302, 315

## Goal and scope

Into the engine: the two steps of an origin that streams, and a blob's answer (`registry.go`); the buffered answer and the routing past `/_twin` (Buildkite's `server.go`); a command's clock and seed flags, and its shutdown; the story builder's cursor. Buildkite's `restdesc` moves to where another twin may import it.

## Context

Card 2 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [ ] Both twins use them, and their tests change only in import paths.
- [x] The engine's toy twin has an origin that streams a blob while its lock is free.
- [x] The lint rule has three twins, and fails on a deliberate import between any two.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**What npm's twin will stand on is in the engine, and both twins stand on it now.** What there is: [the engine](../../docs/server.md#the-engine), [answering](../../docs/server.md#answering), [a twin's command](../../docs/server.md#a-twins-command); what npm's twin does with each piece: [its design](../../docs/npm.md#what-a-third-twin-shares). `restdesc` is `internal/restdesc`, beside the engine as `genfile` is.

Shared too, as they were the same in two or more places: the signed address (GitHub's registries, Actions' logs and Buildkite's artifacts), `blob.Content` (cards 316 and 317 each had it), the root of an answer's addresses, and the words of a twin's own 500.

**The first box isn't ticked, for two reasons**

- Not both twins use every piece. `control.Beside`, `Origin.Holding` and `restdesc` are Buildkite's and the toy's. GitHub's API is routed by an `http.ServeMux`, which cleans a path first, and its wrapper adds headers, faults and the shared cache while it holds the twin: making either the same would have changed answers or taken callbacks. It shares the `Buffer` under it.
- Tests changed in more than import paths, though in no expectation. `cmd/github-twin`'s name the fields of `command.Seeded` and `command.Server`; `TestNewClock` and `TestSeedEnd` moved to `engine/command` with their tables; Buildkite's comparison of its description with the pages moved to `rest/docpages`, as `restdesc` may not import it.

**Held byte for byte.** A throwaway program (not committed), written before anything moved, runs both binaries and writes down each answer as it came over the wire: 65,000 requests. Every route of both APIs by several callers, with `HEAD`, conditional, ranged and malformed requests; both registries over the packages' story, with uploads, publishes, tickets and faults; Actions' and Buildkite's logs and links; `/_twin`; git and GraphQL; flags, bad seeds, and a stop with a request in progress. Two runs of main were the same. It was made for the main this card began on, and again for the one with cards 316 and 317. Three deliberate faults (a `HEAD`'s length, a key's name, what a stop interrupts) were each seen. What differs from main:

- `buildkite-twin -h` has `github-twin`'s fuller words for `-clock-start` and `-clock-step`;
- `buildkite-twin` says on stderr when it cuts connections off after its 5 seconds, as `github-twin` does. It also waits for its handlers to return before it closes the twin.

Two things it doesn't show: a file missing from Buildkite's blob directory is still a 500 of the twin's, whose words now have `open a blob:` in them; and Buildkite's story builder refuses a negative `Wait` or `Step` as it is called, not at the next event.

**Decisions**

- **`Server.Interrupts`**, a flag. GitHub's requests in progress are told to give up at the stop, so that a wait for a webhook ends; Buildkite's are finished. Making them one would have turned a Buildkite answer into a 500.
- **`Run` is for what streams, `Holding` for what fits in memory**, and `origin.Later` joins them, for a log behind a generated server (card 316's `x.after`). Actions' logs use `Run` in place of a copy of it.
- **A signature is compared as it is written**, as cards 316 and 317 have it. When it ends and how that is written stay each service's.
- **Not shared**: the logs' readers (317 says why); `gitserve`'s buffer, which can be cut; `github-twin` stops at a seed's line in its own words where `buildkite-twin` leaves it to the log; `/_twin/blobs`' own streaming, whose error would have changed.

**The lint rule** has three twins, and `npmdoc` and `restdesc` are any twin's. Tried by deliberate imports: each twin importing each other, by package and by command, and the engine, `restdesc` and `npmdoc` importing each, were refused; what each may import wasn't. `internal/npm` was made for that and removed.

**No rule of a service's was added**, so no page was read again and no label changed. No saved log or seed stops loading, so `v0.0.9.md` has nothing of this. Nothing changes what the agreement suite selects, samples or skips, and no mutants were run.

**For later cards**

- npm 3: `restdesc.Load`; a description that isn't ours has no `x-page`, which reads as "". npm 4: two `command.Server`s, and `internal/npm` and `cmd/npm-twin` are the names the lint rule knows; `scripts/release/twins.txt` needs its line. npm 5: `control.ReadBody` can't be around a publish, as it holds 32 MB at most: put it around the rest.
- 323: once Buildkite's twin has `/_twin/webhooks/wait`, its server wants `Interrupts`, or a wait holds the stop for 5 seconds.
- An operation done by hand in Buildkite's REST leaves an `origin.Answer` in `x.after`; `rest.Later` is gone.

**Checked.** `mise run verify`, `gen:check` and `contracts` (228 of 228) exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on the engine, both commands, Buildkite's server and the registries. On `internal/server`'s log and `HEAD` tests it found no race, and `TestLogMemoryIsBounded` allocates more than its bound under it, as it does on main. Network: none but `gen:specs`.
