# 214: Installing from npm's registry

Depends on: 202, 207 (the redirect), 212.

In parallel with: 213.

## Goal

Installing from npm's registry, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

The bearer, the packument, tarballs, dist-tags to read.

## Out of scope

What the design gives to another card.

## Done when

- [x] A client written in the test resolves a range, follows the tarball's URL and checks its `integrity`; a package the caller can't read answers as one that isn't there.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

npm's client installs from the twin as from `npm.pkg.github.com`: the bearer, the packument in both forms, tarballs through the redirect, and dist-tags to read. The answers, and how sure each is, are in [packages](../../docs/packages.md#installing). The code is `registry/npm/installs.go` and `packument.go`.

**Real npm** (11.19.1, node 24), with npm's own registry and every proxy pointed at a closed port:

- `npm install @acme/pallet` brings `@acme/label@1.1.0` with it, the lockfile has the twin's URLs, and node runs both. `npm ci` from that lockfile gets past a scripted 503.
- `npm view`, `npm view @acme/label@next version` and `npm dist-tag ls` read what the story says. A hidden package is npm's `E404`, with GitHub's words.
- A tarball cut off halfway fails the install (`ECONNRESET`): npm doesn't ask again once a body has begun. The next `npm ci` is whole.
- It tries a 501 again, twice, waiting over a minute with its defaults. The tests set its waits to 1 ms.

`TestConsumerInstallsFromNPM`, a client of the test's own, runs everywhere, and is registered in `cmd/contracts`. The tests with `npm` are skipped where there is none.

**Decided here**

- **The design contradicted itself on the abbreviated form**: in scope in its table, and under K13 the full one always, or a refusal. The twin serves both, by npm's description. A client reads either, so what would show if GitHub has only the full one is a member that is missing (`time`). For the probe.
- A tarball redirects with the container's 307 and not GitHub's own status, which no docs page gives. The path's last part is the `shasum`.
- No `ETag`, as the design has none.
- `Basic` is refused by name: the new **K38**.
- 403's words for a missing scope are remembered, as K26's are.

**For 215**

- `handler.route` refuses every method but `GET` and `HEAD` first; the paths are regular expressions beside it. `handler.read` is a `Pull`: a publish wants its like, with `Publish`, asked before the body is read and again in the `Run` that appends. `handler.bearer` and `asked` are shared; `refusal` answers a read, so `ErrRole` and `ErrAnonymous` need answers there, or they are a 500.
- `TestNPMRefusals` has the `PUT`s that are a 501 today. `newRegistry`'s users have `read:packages` alone.
- npm asks for the packument before it publishes, so whoever may make a package gets its 404 first.

**For 217**: the tests take `npm` and `node` from `PATH`, which inside `nix develop` is still the machine's own. `consumer` in `client_test.go` is the environment with everything outside closed; it can be reused for a real publish.

**For 218 to ask**, anonymously: a public package's packument with and without the short `Accept` (K13, K16), and, if it is served, a tarball's status, `Location` and headers.

The new concurrent code passed with `-race`. What the agreement suite selects, samples or skips didn't change. `mise run verify` passes, and fidelity has 0 unexplained.
