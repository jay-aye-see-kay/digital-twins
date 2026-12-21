# Package registries

Milestone 8 (decided 2026-12-21: after webhooks). GitHub Packages: the REST `packages` category (packages and versions for users and organisations, restore and delete) and the registries themselves, which are most of the work: the container registry (`ghcr.io`, the OCI distribution API) and npm, Maven, NuGet and RubyGems.

- Like git, serve the real protocol faithfully rather than emulating it; decide per registry what runtime dependency, if any, helps (to plan carefully, as with git and the Actions runner). Probably one registry at a time, container registry first.
- Visibility and permissions follow the repository or the package's own settings; the `package` and `registry_package` webhook events come with the milestone, since webhooks (milestone 7) come first.
- Nothing in the plan depends on packages, so this can move earlier if a consumer needs it.
