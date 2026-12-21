# 149: Attest release archives and multi-platform images

Depends on: none

## Goal

Before running a download, consumers can verify that the expected GitHub-hosted workflow signed provenance for those exact bytes at a chosen source revision. No long-lived signing keys or extra repository secrets.

## Context

[Releasing](../../docs/releasing.md) describes the binary and GHCR pipelines. Checksums alone don't protect against replacing both archive and checksum. BuildKit provenance and SBOMs describe the image but don't authenticate the workflow. Keep both and add [GitHub artifact attestations](https://docs.github.com/en/actions/concepts/security/artifact-attestations) using [actions/attest](https://github.com/actions/attest) and public Sigstore. This covers new builds after v0.0.3, not retroactive signing.

## In scope

- In `release.yml`, attest all four `dist/*.tar.gz` archives and `dist/SHA256SUMS` after building from checked-out source and before publishing. Fail closed. The subjects are the downloaded archives, not their extracted executables.
- In `image.yml`, capture the **index** digest from `docker buildx imagetools create --metadata-file`, never by resolving a movable tag later. Attest it for main and version builds using the untagged GHCR name, `push-to-registry: true` and `create-storage-record: false` (personal repository). Keep both native smoke tests. A failed attestation must fail the workflow and block the dependent release. Document recovery if the index is already visible.
- Grant `id-token: write` and `attestations: write` only where needed, including the reusable workflow caller. Retain minimal contents/packages permissions. Pin third-party actions to reviewed full commit SHAs with version comments. Review release tag protections and document the recommended rules.
- Document [CLI verification](https://cli.github.com/manual/gh_attestation_verify) in the README and release runbook. Link the [attestations page](https://github.com/jay-aye-see-kay/digital-twins/attestations). Require the exact repository, signer workflow (including reusable workflow identity), source ref, expected source commit and `--deny-self-hosted-runners`. Verify and run the same image digest. Explain that this authenticates a workflow's claim, not the safety or reproducibility of its inputs.
- Evaluate immutable releases after the pipeline works. Document draft/upload/publish ordering, `gh release verify` and `verify-asset`, and fixing mistakes with a new version. Record the maintainer's decision before changing repository settings.

## Out of scope

npm, custom keys, independently reproducible builds, claiming SLSA Build L3, or moving existing tags.

## Done when

- [ ] Workflow lint passes and signing failure prevents binary publication.
- [ ] Verify all four downloaded archives and checksum file from a new release and the main and release OCI indexes. Confirm both Linux architectures and that the versioned index covers the published platform digests.
- [ ] A modified local archive and a mismatched expected revision fail verification. Record the positive and negative checks, release, digest and workflow links in the Outcome.
- [ ] Consumer instructions work from a clean checkout; tag protection and immutable release decisions are recorded.
