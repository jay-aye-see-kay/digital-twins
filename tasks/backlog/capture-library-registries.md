# The capture library can't push to a registry

> To build before [219](../ready/219-capture-private-packages.md) is run. Needs no account: it is the scripts and their dry run.

`scripts/capture/lib.sh` asks the container and npm registries as nobody, and only reads ([how](../../docs/raw-captures.md#running)). What a capture writes down is in [fidelity](../../docs/fidelity.md#a-registrys-exchanges). Left for 219:

- **Writes**, whose bodies are kept as sent, as text or base64: a manifest's digest is of its exact bytes. `registry` refuses any method but `GET` and `HEAD`, and any token but to pull.
- **A persona's own token**: `Basic` at `/token`, `Bearer` at npm. `registry` takes `anon` and `invalid` alone.
- **Upload sessions**: their `Location` isn't a redirect, so `follow` doesn't take it, and only its query is redacted. The normaliser tells sessions apart by the ID in its path, so one stand-in for all of them won't do.
- **The lab's seed** for a registry scenario holds invented packages (`internal/fidelity/lab/packages.go`), to be replaced with what the org really holds, and no App persona in it has the `packages` permission.
- **The IPv4 redaction** (`redact.jq`) changes what somebody pushed: 218's capture of an index lost the first four parts of four Command Line Tools versions to it ([raw captures](../../docs/raw-captures.md#what-the-captures-show)). A body that a digest names should be kept by value, or a capture of one can't be compared.

218's captures of public packages can be normalised but not replayed: the seed has no such packages, and a blob over 64 KiB can't be put in it.
