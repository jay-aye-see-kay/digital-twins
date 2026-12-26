# 312: Design the npm twin

Depends on: 302

## Goal

A design for a twin of npm's registry that its cards can be built from, as [the Buildkite twin's](../../docs/buildkite.md) was, and the cards.

## Context

[The note](../backlog/npm-twin.md) has what the owner wants: publishing, and asking about packages (metadata, versions, history, download statistics), as a backend or a dashboard does. Installing a project isn't a main use, and what isn't there is npm's own 404. What there is to reuse is `internal/github/registry/npm` and its model; the engine and `buildkite-twin` show a second twin's shape.

## In scope

- `docs/npm.md`: the surfaces (`registry.npmjs.org`, `api.npmjs.org`, search, tokens and accounts, access, provenance), causes and derived state, who may do what, refusals and their order, what is documented, observed and believed, the open questions, and the decisions with a recommendation each. The owner accepted the direction; decide the rest as recommended, and mark what is truly his.
- Evidence from npm's public endpoints, reading only and with no account: at most 80 `GET`s of `registry.npmjs.org` and `api.npmjs.org`, planned first, of a few packages chosen for what they show (a scoped one, one deprecated, one unpublished, many versions, dist-tags, provenance, a name that doesn't exist, a bad range of dates, abbreviated and full, conditional requests). Kept reduced as card [299](299-observe-public-ci.md)'s are, with people taken out.
- What moves out of GitHub's registry to be shared, by file, with no answer of GitHub's changing.
- `tasks/backlog/npm-cards.md`: the cards in order, each with its conditions, and the first slice: publish, reads, dist-tags, tokens and `whoami` with the real npm client, and download counts.

## Out of scope

- Code of the twin. Any write or credential. GitHub's registries. Mirroring npm's packages.

## Done when

- [x] Each rule says how sure it is and where it comes from, and each surface what is served, refused by name or left for later.
- [x] Download counts have a cause in the log (who says a package was downloaded, and how a harness tells a year of them cheaply), as statistics are a main use.
- [x] The evidence passes the repository's checks for captures and secrets, and isn't counted by fidelity.
- [x] `mise run verify` passes; `mise run fidelity`'s total is unmoved.

## Outcome

**The design is [the npm twin](../../docs/npm.md)**, its evidence [what npm's public registry shows](../../docs/public-npm.md), and the 17 cards that build it are [npm cards](../backlog/npm-cards.md), 1 to 8 being the first slice. No code of the twin, and nothing of GitHub's changed.

- **Sources**: npm's own OpenAPI description, found on `api-docs.npmjs.com` (the main session allowed that host), 33 operations and MIT by its own `info.license`, so a card may copy it; npm's documentation, its registry's repository and its client's source, each at a commit the design names.
- **Evidence**: 78 of the 80 `GET`s, no credential, no limit met, reduced by a new `scripts/capture/public-npm.sh` and `public-npm.jq`, which use `lib.sh`'s exchange, notes and redaction. Tests check the script (people taken out, no credential, its stops) and the files (anonymous, `GET`, 80 at most, no address or person, no recording made).
- **Downloads have a cause**: a run of days, shared among versions, in one event, so a year is one line of 365 numbers. The twin counts the tarballs it serves too.

**One slip**: two calls of the script overlapped for nine requests, so some were one second apart and one pair less. No limit followed. The script now takes a lock. The two calls had also shared numbers, so those files were renumbered by question before anything was committed.

**Surprises**

- Direct publishing with a granular token, a main use here, is to end in January 2027. Staging and trusted publishing take its place, so they are the second slice.
- The versions' download counts add up to the package's exactly, so the event can't tell one without the other.
- `scope:` in a search finds nothing; search's downloads differ from the downloads API's; a future end of a range is tomorrow.
- A plain read and one that npm's client makes before a write gave two revisions of one package.
- npm serves a tarball itself, with no redirect, and has five shapes of error and an empty one.
- npm's description is wrong where it could be compared: who may ask for collaborators and packages, and `read-write` for `write`.

**The owner's**, each with a recommendation: what the twin does once direct publishing ends, an npm account for captures, and whether his backends follow npm's change feed.

**Not found**: a package unpublished whole (four names tried). What is left of one is an open question.

**For other cards**: [card 311](../ready/311-script-runner-rules.md) takes a rule's window and hits out of GitHub's faults, and npm's card 17 would be the third user. The pinned `npm` is 11.19.1, and dist-tags by a trusted publisher need 11.21.

No existing assertion was changed, nor what the agreement suite selects, samples or skips.

`mise run verify` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed, and no mutants were run. Network: the 78 `GET`s, one of `api-docs.npmjs.com`, and anonymous clones of three of npm's repositories.
