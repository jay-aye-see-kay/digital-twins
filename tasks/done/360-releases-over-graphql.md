# 360: Releases over GraphQL

Depends on: 357, 358

## Goal

A repository's releases and their assets read the same over GraphQL as over REST, and gh's own release commands work against the twin.

## Context

The releases domain was REST only ([releases](../../docs/domain-releases.md)). gh lists releases and finds drafts over GraphQL, so `gh release list` and `view` of a draft needed it.

## In scope

- `Repository.release(tagName:)`, `releases`, `latestRelease`; `Release` and `ReleaseAsset` with their connections; `node(id:)`.
- `immutable`, which gh asks of every release it lists.
- The agreement suite's entities, and gh's commands as a contract.

## Out of scope

The settings of immutable releases, reactions, the HTML fields.

## Done when

- [x] Each served field of `Release` and `ReleaseAsset` is compared with REST's, or listed with why not.
- [x] `gh release create`, `upload`, `download`, `view`, `list`, `edit` and `delete` work against the twin.
- [x] `mise run verify` passes.

## Outcome

**Built.** `Repository.release`, `releases` and `latestRelease`, 19 fields of `Release`, 11 of `ReleaseAsset`, their connections, and `node(id:)` for `RE_` and `RA_`: [GraphQL](../../docs/domain-releases.md#graphql). In code: `resolver_release.go`, `prproj.Reader.ReleaseNamed`, `Release.PageName`. Contracts: "Release with gh".

**Decisions**

- **`immutable` is `false`, over both APIs.** gh asks `Release.immutable`, a `Boolean!`, of every release it lists, so the list was null without it. No release of the twin's can be immutable while the settings are refused, so `false` is what is true here, and the doc says so. The settings are [a backlog card](../backlog/immutable-release-settings.md). **For Jack**: this is the one field of the domain that is served without a model behind it.
- **`release(tagName:)` finds a draft** for who can push, as gh needs, where REST's by-tag never does.
- **`releases` with no `orderBy` is oldest first** (believed, RL22).
- **`downloadUrl` is on the twin's origin**, as REST's `browser_download_url`: `graphql.New` takes the API's origin now (`graphql.WithAPIURL`), the first field of GraphQL's that needs one.
- **A bot's `author` and `uploadedBy` are refused by name**: the schema says `User`.
- **`ReleaseAsset.url` isn't served**: API address or download, no page says.

**Assertions changed.** REST's release and the webhook's have `immutable`, so its two lines left `omitted.txt`. `prproj.Reader.ReleaseAssets` takes a name. The hidden-things test asks `Repository.release` by tag, and `zqrelease` and `zqasset` are no longer words GraphQL has nothing of. Milestone 1 has three fewer fields `later`, and milestone 10 has 52 in.

**The agreement suite**: six new entities in the checks shard (`release`, `releases`, `latest release`, `release by tag`, `release assets`, `release asset`), told by a fixture of their own (`tellReleases`); the six reads left the unmatched list, and three GraphQL fields with no REST counterpart joined theirs. This changes what the suite selects: the main session's next mutation run should include it. No mutants were run.

**Least sure of**: the default order of `releases`, and a draft's `tag`.

**Checked**: `mise run verify` exits 0, fidelity 0 unexplained, no recording changed.
