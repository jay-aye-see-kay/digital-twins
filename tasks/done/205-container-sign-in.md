# 205: Signing in to the container registry

Depends on: 202, 203.

In parallel with: 206.

## Goal

Signing in to the container registry, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

The challenge, `/token` and the bearer, as the design's table; the credential and access checked again on each request; `docker login`'s sequence. go-containerregistry joins `go.mod` for tests, with the `depguard` rule.

## Out of scope

What the design gives to another card.

## Done when

- [x] Each viewer kind has its answer for a private, a public and a missing package, and those for private and missing are the same bytes; a revoked token, an expired installation token and a package made private each stop a client that is signed in.
- [x] New concurrent code is run once with `-race`, scoped by `-run`. There is none; the registry's tests ran so once.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A client signs in to the container registry as it does to ghcr.io: the challenge, `/token`, and the bearer, checked again on each request. The rules, how sure each is and what each viewer gets are in [packages](../../docs/packages.md#signing-in). A request that may go on is a 501 until 207. The code is `registry/container`: `signin.go`, `tokens.go`, and the paths in `container.go`.

**For 207 and 209.** `route` already matches every path on a repository and asks `handler.access` before anything else. Replace the `notImplemented` it returns:

```go
cred, refused, err := h.access(r, repository, pkgproj.Pull) // inside every Decide, an upload's last too
if err != nil || refused != nil {
	return refused, err
}
```

- A bearer with `push` passes `access` for a `Pull` of a package that isn't there, if its holder may make it: a push does a `HEAD` first, which then wants the route's 404.
- A mount has to ask `access` for `from` too.
- A path with no digest after `blobs/`, ghcr's plain text 404, is still the twin's 501.

**The registry token** is an HMAC of the GitHub token and the scopes, under a key from `Rand().Fork(…)`, with what it stands for in a map used only while holding the twin. No event, no clock, and the same request gets the same token.

**The story.** The builder has `Public`, `Internal`, `Private`, `Grant`, `GrantTeam`, `Revoke`, `RevokeTeam` and `Inherit` on a package, and `PackageSettings` on an organisation, which no test tells yet. `packages` has four events more, at its end, so no ID moved: `acme/cli` is public, dana reads `acme/signer`, and `acme/handbook` is new and internal. `acme/depot/server` inherits already, so nothing was added. `TestPackagesStory` reads each package as every user of the base world, and as nobody.

**Where the design was wrong or silent**

- Following `/v2/`'s own challenge asks for `user/image`, which nobody has, and by the design's table that is a 403. A client that signs in by the challenge could then never do so. So a live credential gets a token for nothing (believed).
- "The same bytes" can't hold for a push by somebody who may make packages: a missing name is theirs to take, and a hidden one is refused. A pull says nothing.
- Only an internal package can be made private, as a public one stays public. That is the case tested.
- A push of a new package asks for `pull` too, which alone is refused there. Whoever may push gets both.
- `delete`, which go-containerregistry asks for before a delete, is refused by name (K8).

**For 218 and 219 to ask.** From memory, with no source read, so not built: that ghcr takes the base64 of a GitHub token as a bearer, and that a push without the scope is refused in other words (`permission_denied: …`).

`google/go-containerregistry` v0.22.1 is in `go.mod`, for tests: `depguard`'s `registry-client` rule refuses it elsewhere (tried), and the binary has none of its packages. `TestGoContainerRegistrySignsIn` is its client.

`mise run verify` passes, and fidelity has 0 unexplained. What the agreement suite selects, samples or skips didn't change.
