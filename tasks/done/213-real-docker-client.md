# 213: A real `docker`

Depends on: 208, 209, 211.

In parallel with: 214.

## Goal

A real `docker`, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

A test that runs `docker` against the twin (login, push, pull, an index), skipped without a daemon; the certificate path, with `curl` as its client; a section on how to run it, for a daemon on the machine, Docker Desktop, a container beside the twin, and `ghcr.io` names; the Docker image's documentation of the ports.

## Out of scope

What the design gives to another card.

## Done when

- [x] Each way in the design's table has been tried, or says it wasn't.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

The machine's own `docker` (29.10.1, daemon 29.8.2, on OrbStack) signs in to the twin, pushes an image for each of two platforms and their index, and pulls them back: `TestRealDockerPushesAndPulls` in `internal/server`, on `dockertest`. REST has the three versions, and an App gets a `registry_package` for each. `TestCurlReachesGhcrOverTLS` in `cmd/github-twin` is the certificate path: curl signs in, pushes and pulls at `https://ghcr.io`, resolved to the twin, with a certificate openssl makes.

**Found, and fixed: `docker push` of a new package was refused.** The daemon asks `/token` for `pull` and for `pull,push` of the one package in the same request. The twin read them apart, and refused the first, of a package that isn't there. What is asked of one package now counts together ([signing in](../../docs/packages.md#signing-in)). go-containerregistry asks once, so its tests didn't show it. Nothing else had to change: the 405 to `POST /token`, the redirect of a blob and the 404 of the referrers are all things docker gets past.

**The ways to reach it** are in [a real docker](../../docs/packages.md#a-real-docker), each tried or said not to be. The design had one wrong for OrbStack: its daemon, in a VM, does reach a twin on the Mac's loopback. Not tried:

- a daemon on a Linux machine, and Docker Desktop: neither is here
- `docker` inside a container: no Linux `docker` was at hand, and nothing was to be fetched
- `insecure-registries`, and `ghcr.io` names or `hosts.toml` in a daemon: each changes the daemon's settings

**`docker` isn't in the flake**, and the test is skipped without a daemon, or with one that can't reach the twin, under `TWIN_GH_REQUIRED` too. `TWIN_DOCKER_REQUIRED` makes it fail ([tools and shipping](../../docs/tools-and-shipping.md#docker)). Without a daemon, both were tried; the unreachable daemon wasn't. A contract row can't be skipped, so it has none.

**docker's keychain**: a `docker login` with an empty `DOCKER_CONFIG` still wrote the twin's token to the Mac's keychain, once, by hand, before the test was written. It was removed with `docker logout`, and the test's configuration prevents it.

**The index** is made with `docker manifest` and with `buildx imagetools`, which need no builder. `buildx build` wasn't tried, as a builder may need an image to be pulled.

**The image** says its ports: `EXPOSE` has 8082 and 8083 too, and [releasing](../../docs/releasing.md#container-images) says what serves them. The image itself wasn't built, as its base would be fetched.

No open question is new. The new tests passed once with `-race`. What the agreement suite selects, samples or skips didn't change. `mise run verify` passes, and fidelity has 0 unexplained.
