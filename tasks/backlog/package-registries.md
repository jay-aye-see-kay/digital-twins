# Package registries

Milestone 8 (decided 2026-12-21: after webhooks). GitHub Packages: the REST `packages` category (packages and versions for users and organisations, restore and delete) and the registries themselves, which are most of the work: the container registry (`ghcr.io`, the OCI distribution API) and npm, Maven, NuGet and RubyGems.

- Like git, serve the real protocol faithfully rather than emulating it; decide per registry what runtime dependency, if any, helps (to plan carefully, as with git and the Actions runner). Probably one registry at a time, container registry first.
- Visibility and permissions follow the repository or the package's own settings; the `package` and `registry_package` webhook events come with the milestone, since webhooks (milestone 7) come first.
- Nothing in the plan depends on packages, so this can move earlier if a consumer needs it.

## Scoped with Jack, 2026-12-23

- **General purpose**, not for one consumer: the domain is modelled from GitHub's specs and docs, as every other.
- **Order**: the container registry (`ghcr.io`) and the 27 REST `packages` operations first, then npm. Maven, NuGet, RubyGems, the legacy `docker.pkg.github.com`, GraphQL's package objects (every real type is deprecated there) and Actions' `GITHUB_TOKEN` are `later`, each with its reason.
- **Private packages are the point**: ghcr's token exchange, `read:packages`, `write:packages` and `delete:packages`, an installation's `packages` permission, private, internal and public visibility, a package linked to a repository, anonymous pulls of public ones.
- **Each registry is its own origin**, as on GitHub (`ghcr.io`, `npm.pkg.github.com`): a listener and a mux of its own in the one binary, with a flag for its address and one for its public URL. Not paths on the API's port: the registries' path spaces overlap each other's and git's, and the API's middleware (rate-limit headers, error bodies, the version header) isn't theirs.
- **No runtime dependency**: both protocols are HTTP and JSON, served by the twin. `docker`, `crane` and `npm` are test oracles, skipped when missing.
- **Blobs live outside the log**, in a content-addressed store beside it, and an event names them by digest and size. A package of 10 GB must work: uploads and downloads stream, nothing holds a blob in memory. A small blob may be inline in a seed's event so that a seed stays one file. A digest that the store lacks fails loudly at load. To design first: saving and moving a world, what an abandoned upload leaves, the threshold.
- **Evidence**: read-only probes of public `ghcr.io` images need no lab state; private captures need tokens with `write:packages`, which Jack makes.
- The `package` and `registry_package` webhooks and the registry faults (a pull that fails or is cut off, a 429) come with it.

Next: [the design](../../docs/packages.md).

The design's cards 1 to 21 are cards 200 to 220 (its number plus 199), most of them done: [milestones](../milestones.md) has what is left.
