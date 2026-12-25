# The capture library can't capture a registry

> To build before [218](../ready/218-probe-public-registries.md) or [219](../ready/219-capture-private-packages.md) is run. Needs no account: it is the scripts and their dry run.

Found by [card 280](../done/280-registry-replay.md), which made the replay take a registry's exchanges ([what a capture has to write](../../docs/fidelity.md#a-registrys-exchanges)). `scripts/capture/lib.sh` still knows the API's origin only:

- It sends to `api.github.com` and has no way to name the container registry's or npm's origin for a step.
- It sends JSON, and saves a request's body parsed. A manifest's digest is of its exact bytes, so a parsed body can't be replayed: the body has to be kept as sent.
- It doesn't follow a blob's redirect, so the bytes behind it are never compared (the replay doesn't compare a redirect's host).
- `scripts/capture/dry-run.sh` starts a twin with no registry origins, so a registry script can't be rehearsed.

Also for 219: the lab's seed for a registry scenario holds invented packages (`internal/fidelity/lab/packages.go`), to be replaced with what the org really holds, and no App persona in it has the `packages` permission. 218's captures of public packages can be normalised but not replayed: the seed has no such packages, and a blob over 64 KiB can't be put in it.
