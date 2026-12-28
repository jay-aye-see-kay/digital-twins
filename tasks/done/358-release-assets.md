# 358: Releases: assets, uploaded and downloaded

Depends on: 357

## Goal

A release has assets: uploaded to its `upload_url`, listed, renamed, deleted, and downloaded by the API and by their own address, with the bytes in the blob store.

## Context

The second card of [the releases domain](../../docs/domain-releases.md), numbered by the main session for Jack (2026-12-27). The Actions agent's end-to-end test uploads assets from a job, and waits on this. Nothing can be captured.

## In scope

- `repos/upload-release-asset`, `list-release-assets`, `get-release-asset`, `update-release-asset`, `delete-release-asset`, in both versions.
- The download: the API's redirect for `Accept: application/octet-stream`, `browser_download_url` and `releases/latest/download/`, a signed link, `download_count`.

## Out of scope

gh's own commands as contracts (they need GraphQL's `Release`), webhooks, GraphQL, uploads of more than the API's 32 MiB.

## Done when

- [x] An asset uploaded with a name, a label and a type reads back with its size and digest, in the release, in the list and alone; a name is taken once.
- [x] The bytes come back the same each way, to who may read the release, and each download is counted.
- [x] A draft's assets are its writers' alone.
- [x] The domain doc says each rule and how sure it is.
- [x] `mise run verify` passes.

## Outcome

**Built.** `repos/upload-release-asset`, `list-release-assets`, `get-release-asset`, `update-release-asset` and `delete-release-asset`, in both versions, and the downloads: the API's 302 for `Accept: application/octet-stream`, an asset's address at github.com's path (`/{owner}/{repo}/releases/download/{tag}/{name}` and `…/releases/latest/download/{name}`), and the signed link both lead to. The rules and how sure each is: [assets](../../docs/domain-releases.md#assets). In code: `events_release_asset.go` (`release_asset_uploaded`, `_edited`, `_deleted`, `_downloaded`), `apply_release_asset.go`, `service_release_asset.go`, `internal/github/releaseasset` (the links), `internal/server/release_assets.go`. A contract: "Publish a release's binaries and install from them".

**Decisions**

- **The upload is on the API's origin**, at GitHub's path, where `upload_url` points: an API request like any other, with `Content-Type` kept as the asset's.
- **`browser_download_url` is on the twin's origin too**, at github.com's path, though the docs' rule is that web URLs are GitHub's: it is a link to follow, as a clone's is. `html_url` stays GitHub's. **For Jack**: say if it should be `https://github.com/…` with the twin serving the path for whoever points github.com at it.
- **A download is an event**, `release_asset_downloaded`, by the harness and unstepped, as npm's twin counts a tarball: the one event of this domain that nobody is known to have caused (`TestHarnessIsNoActor` says so).
- **A twin without a blob store takes what fits in an event** (64 KiB), and refuses the rest and every download by name.
- **32 MiB an upload**, the twin's cap on any request body. GitHub's is 2 GiB. A larger one is told by an event whose bytes were put at `/_twin/blobs/{digest}`.
- **Only plain names** (letters, digits, `.`, `_`, `-`, no period at either end): GitHub renames the others, to what it doesn't say.

**Refused by name**: a name GitHub would rename, an upload without a name, a type or bytes, one over 32 MiB, the 1001st asset, `state` other than `uploaded`, and an asset's address asked with a credential for what nobody is shown.

**Assertions changed.** `TestHarnessIsNoActor` (`prdomain`) lets the download be the harness's, and asks that nobody else's is taken. `finish` and `serve` in REST each gave a part to a helper (`found`, `accepted`, `bodyType`); no answer changed. The hidden-things test has an asset on each release. The prproj story ends with assets, so no ID in it moved.

**The agreement suite**: two reads listed as unmatched until GraphQL's `ReleaseAsset`, one writes test (it compares an asset in its release, in the list and alone) and four bump cases. Nothing else it selects or samples changed. No mutants were run.

**For later cards**: gh's `release create`, `upload`, `download`, `view`, `list` and `delete` as contracts, once GraphQL has `Release` (gh lists and finds drafts through it); a streamed upload past 32 MiB ([backlog](../backlog/large-release-assets.md)); RL16 to RL19 are new, with a step in [the capture](../backlog/capture-releases.md).

**Least sure of**: what counts as a download (RL17), and the address on github.com for anything private (RL18).

**Checked**: `mise run verify` exits 0, fidelity 0 unexplained, no recording changed.
