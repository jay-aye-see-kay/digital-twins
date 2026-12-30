# Package registries

Milestone 8. The container registry, npm's and the 27 REST operations are built ([the design](../../docs/packages.md), cards 200 to 219). [Milestones](../milestones.md) has what is left of those. Not begun, and scoped with Jack as `later` on 2026-12-23:

- **Maven, NuGet and RubyGems**, each served by its real protocol, on an origin of its own, one at a time, with its client as a test oracle.
- **The legacy `docker.pkg.github.com`**, and GraphQL's package objects, every real type of which is deprecated.
- **Private captures**, which need tokens with `write:packages`, which Jack makes ([219](../ready/219-capture-private-packages.md)).
