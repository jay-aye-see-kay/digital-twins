# 215: Publishing to npm's registry

Depends on: 214.

In parallel with: 216.

## Goal

Publishing to npm's registry, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`PUT`, dist-tags to write, the refusals of names, sizes and existing versions.

## Out of scope

What the design gives to another card.

## Done when

- [x] What `libnpmpublish` sends, kept as a fixture, publishes and installs back the same; a refused publish appends nothing.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

npm's client publishes to the twin as to `npm.pkg.github.com`: a version with its tarball, and dist-tags to set and remove. The answers for each request and each caller, and how sure each is, are in [packages](../../docs/packages.md#publishing). The code is `registry/npm/publishes.go`; `handler.enter` in `installs.go` is what lets a request in, for a read and a write.

**The fixture**, `testdata/publish.body`, is the body npm 11.19.1 (node 24.22.3) sent to the twin on loopback for `npm publish` of `@acme/label@1.2.0`, with every byte as it came. It holds one version's manifest (with `readme`, `_nodeVersion` and `_npmVersion`), its 400-byte tarball in base64, `"access":null`, and a tarball address with that twin's port. Nothing in it is of the machine or a person. To take it again, run `TestNPMPublishes` with `TWIN_NPM_CAPTURE` set to a path.

**Real npm**, with everything outside closed (skipped where there is none):

- `npm publish`, `npm dist-tag add` and `rm`, and somebody else's `npm install` of what was published. A new package with `--tag next` gets `latest` too, as the domain has it.
- It refuses a version that exists by itself, from the packument; `--force` has it ask, and it shows the 409, the 403s and the 501s in the registry's words. It also read a 403 sent before it had finished a 20 MB body (tried by hand, not kept).
- `npm deprecate` sends the whole packument back, and `npm unpublish` a `PUT` or a `DELETE` to `/-rev/undefined`, as the twin's packument has no `_rev`. GitHub's guides mention neither command, so both are refused by name (K15).

**Memory.** `TestLargePublishByRoute` publishes 200 MB through the route: 2.6 MiB allocated by the twin and the client together, within a bound of 4 MiB. One of 256 MB is a 413 that leaves nothing.

**Decided here**

- `ReadPublish` takes the package that the URL names, so a body of another one is refused before its tarball is stored.
- A tarball stays in the store only where the publish was sound and the last step refused it: a version that exists, a visibility, an open question, or a caller who lost their access meanwhile.
- `--access` is refused by name where it isn't what the package is (**K39**), rather than ignored.
- What a write answers when it is done is **K40**: npm reads only the status.
- The words for a missing token, a role too low and an existing version are remembered, with no source read, as 214's are for a missing scope (K14).

**For 216**: a publish is one `npm_version_published`, appended in `handler.record`; a tag is `npm_tag_set` or `npm_tag_removed`, from `handler.tag`. A tag set where it is appends an event too. The three are still in the webhook's `silent` list. `newRegistry` has a `<login>-publishes` token for each user, and `writer-token`, an App's with `packages: write`, which may publish `@acme/pallet` alone (K5).

**For 217**: `TestNPMPublishes` and `TestNPMPublishesANewPackage` take `npm` from `PATH`, as 214's do. The fixture names its npm's version, so a flake with another one changes nothing until it is taken again.

The new concurrent code passed with `-race`. What the agreement suite selects, samples or skips didn't change. `mise run verify` passes, and fidelity has 0 unexplained.
