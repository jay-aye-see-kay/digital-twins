# npm twin

> A twin of npm's own registry (`registry.npmjs.org`), from what the GitHub twin's npm registry already has. An idea of the owner's, 2026-12-26. Nothing designed.

**What there is to reuse.** `internal/github/registry/npm` is about 1,300 lines without its tests: reading a publish as a stream, both packuments, tarballs, dist-tags, `Accept`. The model is in `pkgdomain/npm.go` and `pkgproj/apply_npm.go`, the bytes in the blob store, and `npmtest` drives the real npm client. The protocol is npm's, so most of it carries over.

**What ties it to GitHub.** The registry package imports GitHub's `auth`, `orgproj` and `pkgproj`; a scope is a GitHub owner, access is a repository's or an organisation's, a public install needs a token, and an unscoped name is refused. So the reusable half (the body reader, the packuments, the names and versions) comes out first, with GitHub's twin its first user and no answer of its changed.

**What is new**, all to be read up: anonymous reads; unscoped names; users, organisations, teams and access; tokens and their kinds, two-factor; `whoami`, `login`, `deprecate`, `unpublish` and its time limits; search and download counts, on hosts or paths of their own; provenance, and trusted publishing from a CI job, which would meet [Actions](../../docs/actions.md).

**Evidence is the easiest of any twin**: npm's registry answers reads with no account. Only writes and refusals need one.

**What it is for** (the owner, 2026-12-26): publishing, and asking about packages: their metadata, versions, history and download statistics, as a backend or a dashboard does. Installing a project from it isn't a main use. So the statistics API (`api.npmjs.org`) and search are in the first slices, not the tail.

**What isn't there is what npm says of it**: a package nobody published is npm's 404. No falling through to the real registry, and no special way to seed a project's dependencies.

Depends on the engine's shell ([E1](buildkite-cards.md#e1-the-shell-takes-its-domains)). Then a design card, the extraction, and a first slice: publish, reads, dist-tags, tokens and `whoami` with the real client, and download counts.
