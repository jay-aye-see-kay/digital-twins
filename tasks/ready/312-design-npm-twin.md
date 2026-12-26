# 312: Design the npm twin

Depends on: 302

## Goal

A design for a twin of npm's registry that its cards can be built from, as [the Buildkite twin's](../../docs/buildkite.md) was, and the cards.

## Context

[The note](../backlog/npm-twin.md) has what the owner wants: publishing, and asking about packages (metadata, versions, history, download statistics), as a backend or a dashboard does. Installing a project isn't a main use, and what isn't there is npm's own 404. What there is to reuse is `internal/github/registry/npm` and its model; the engine and `buildkite-twin` show a second twin's shape.

## In scope

- `docs/npm.md`: the surfaces (`registry.npmjs.org`, `api.npmjs.org`, search, tokens and accounts, access, provenance), causes and derived state, who may do what, refusals and their order, what is documented, observed and believed, the open questions, and the decisions with a recommendation each. The owner accepted the direction; decide the rest as recommended, and mark what is truly his.
- Evidence from npm's public endpoints, reading only and with no account: at most 80 `GET`s of `registry.npmjs.org` and `api.npmjs.org`, planned first, of a few packages chosen for what they show (a scoped one, one deprecated, one unpublished, many versions, dist-tags, provenance, a name that doesn't exist, a bad range of dates, abbreviated and full, conditional requests). Kept reduced as card [299](../done/299-observe-public-ci.md)'s are, with people taken out.
- What moves out of GitHub's registry to be shared, by file, with no answer of GitHub's changing.
- `tasks/backlog/npm-cards.md`: the cards in order, each with its conditions, and the first slice: publish, reads, dist-tags, tokens and `whoami` with the real npm client, and download counts.

## Out of scope

- Code of the twin. Any write or credential. GitHub's registries. Mirroring npm's packages.

## Done when

- [ ] Each rule says how sure it is and where it comes from, and each surface what is served, refused by name or left for later.
- [ ] Download counts have a cause in the log (who says a package was downloaded, and how a harness tells a year of them cheaply), as statistics are a main use.
- [ ] The evidence passes the repository's checks for captures and secrets, and isn't counted by fidelity.
- [ ] `mise run verify` passes; `mise run fidelity`'s total is unmoved.
