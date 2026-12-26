# 319: buildkite-twin is released beside github-twin

Depends on: 302

## Goal

The next release has `buildkite-twin` for every platform `github-twin` has, as a binary and as an image, checked as well.

## Context

[Releasing](../../docs/releasing.md) builds, checks and publishes one binary and one image. Card [302](../done/302-buildkite-people-tokens.md) says what a second takes: `scripts/release/build.sh`, a Dockerfile and a workflow job, a smoke test, a seed for the image. The npm twin will be the third, so the scripts take a list.

## In scope

- `build.sh`, the image's build and smoke test, and both workflows for a list of twins. `github-twin`'s file names, image name, tags and checksums file stay as they are, so nobody's download breaks.
- An example world for Buildkite, made by the story builder as GitHub's is, small and useful from the first `curl` (an organisation, users, tokens, a cluster and queues, a pipeline, builds in the states there are), in the image and in the README, with a test that it is the generator's.
- What the README and the docs say of running it, and of its state: which endpoints answer and that all of it is believed or documented, none captured.

## Out of scope

- Tagging or publishing anything. Signing ([149](149-attest-release-artifacts.md)). One image with both.

## Done when

- [ ] `scripts/release/build.sh` makes both for four platforms, stamped with the version; the list is in one place, and a twin's command missing from it fails a test.
- [ ] Each image is built and passes its smoke test where Docker is available, or what couldn't be run is named; `actionlint` or the repository's own check passes on the workflows.
- [ ] The example world loads and saves to the same bytes, and the README's commands are run by a test.
- [ ] `mise run verify` passes; `mise run fidelity`'s total is unmoved.
