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

- [x] `scripts/release/build.sh` makes both for four platforms, stamped with the version; the list is in one place, and a twin's command missing from it fails a test.
- [ ] Each image is built and passes its smoke test where Docker is available, or what couldn't be run is named; `actionlint` or the repository's own check passes on the workflows.
- [x] The example world loads and saves to the same bytes, and the README's commands are run by a test.
- [x] `mise run verify` passes; `mise run fidelity`'s total is unmoved.

## Outcome

**The next release has both twins.** [`scripts/release/twins.txt`](../../scripts/release/twins.txt) is the one list, a line for each twin with the seed of its image. `build.sh`, the new `build-images.sh` and `image.yml` read it. How it works, and what a third twin takes: [releasing](../../docs/releasing.md). The world: [the example world](../../docs/buildkite.md#the-example-world), `acme` with a build in each state there is.

**The conditions**

- `build.sh v0.0.9` made eight archives, each binary stamped. The four of `github-twin` have the same names and contents as the script before it made of the same commit, and binaries that are equal to the byte. `TestEveryTwinIsReleased` failed with `buildkite-twin`'s line taken out.
- Both images were built and passed their smoke tests with Docker 26.1 on Linux **arm64**. The **amd64** images were not built or run here. `buildkite-twin`'s health check was seen to say `healthy`.
- **The second condition is left open**: `actionlint` is not in the dev shell or on this machine and was not run**, as fetching it was outside what this card may fetch. In its place: both files parse; every action, job, condition and permission is the same as before; shellcheck passes on every `run` block; and the blocks that push and publish were run as GitHub runs them (`bash -e`) against a `docker` and a `gh` that only write down what they are asked, for a tag, main's tip, an older commit, a push that fails and a digest that is missing.
- `TestBaseSeedIsCurrent`, `TestBaseSavesToTheSameBytes`, `TestBaseHasABuildInEachState`, and `TestREADME`, which runs the README's commands as written but for the port. The README's `docker run` isn't among them: the smoke test starts the same image.

**Decisions**

- **`SHA256SUMS` stays `github-twin`'s alone**, and `buildkite-twin` has `buildkite-twin_SHA256SUMS`. One file for both would fail `sha256sum -c` for whoever has only `github-twin`'s four.
- **One job for each architecture makes every image**, and hands their digests on as a JSON object. So the jobs, their names and the matrix are as before. If one twin's image fails, neither is published, on main too. In the last step `github-twin` goes first, so a `buildkite-twin` that can't be tagged leaves `github-twin`'s tags in place, but still stops the release.
- **The title of the release's page and the tag's message still say `github-twin v0.0.9`**, as names were to stay. The owner may want both there: `release.yml` and `tag.sh`.
- **The image's port is 8081**, the command's default, so both can run. It is Alpine for the health check's `wget`, with nothing installed in it.
- **Buildkite's own rate limits hold in the example world**, 50 requests a minute of a clock that reads don't move. The README says so.
- The upgrade note has a section: a download by a pattern such as `*_linux_amd64.tar.gz` now matches two files.

**What only a real run can show**

- The first push of `ghcr.io/jay-aye-see-kay/buildkite-twin` by the workflow's own token, which has to make the package. **It will be private until it is made public by hand**, and the README's `docker run` fails for others until then (both believed, from `github-twin`'s first).
- The JSON digests going from the `build` jobs to `publish` as job outputs.
- The amd64 image, and both pushes by digest with provenance and an SBOM.
- `gh release create` with ten files.

A push to main runs all but the last, so **wait for `twin images` to be green on main before tagging**.

**For later cards**: [149](../ready/149-attest-release-artifacts.md) speaks of four archives and one checksum file; there are eight and two, and an index for each twin.

`mise run verify` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: the Alpine base image and its `git` packages, and nothing else.
