# 344: npm: a package's year, end to end, and shipping the twin

Depends on: 341, 342

## Goal and scope

A small seed worth looking at: an organisation, a few packages with a year of releases, tags, one deprecated, and their downloads. A backend and a dashboard in a test, over HTTP alone: publish from CI, see the new version by polling with an `ETag`, tag it, deprecate the old one, draw the year and last week by version. The [contracts](../../docs/contracts.md). What shipping the binary takes, or a card for it.

It ships in v0.0.9, beside the other two: `scripts/release/twins.txt` and what [319](../done/319-ship-buildkite-twin.md) found.

## Context

Card 8 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] The workflow runs with outbound access forbidden.
- [x] Following each address an answer has stays on the twin.
- [x] The README says how to run it.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**npm's twin is in the next release, with a world worth looking at.** [`examples/npm`](../../examples/npm/main.go) is a CI job and a dashboard's backend to copy; [the example world](../../docs/npm.md#the-example-world) is `acme` with 22 versions of five packages, 2025 of downloads and the January after it, in 66 events; the [README](../../README.md#running-the-npm-twin) runs both, and a test runs the README.

**The conditions, by test**

- `TestConsumerReleasesFromCI` and `TestConsumerWatchesAYear`, contracts both, are the two examples against the command. The dashboard's HTTP client can reach the twin's two addresses alone, and npm has a proxy that nothing listens on for everybody else. The job is run twice, waits out an old copy that the test puts in between, and is beaten to a deprecation by somebody else.
- `TestAddressesStayOnTheTwin` takes every address in what the twin says of the world: each tarball's is the twin's and gives the version's bytes. The rest are what a publisher wrote: a homepage under `acme.test`, and a repository on GitHub, as a `package.json` has one.
- `TestREADME` runs the README's commands, but for `docker run`: the smoke test starts that image.
- The design says what was built, with the page on download counts and `setup-node`'s source read for what is new. The rules of earlier cards weren't gone through again. Nothing of v0.0.8 stops loading, as it had no such twin; `v0.0.9.md` has npm's part.

**Shipping**

- `twins.txt`, `docker/npm-twin/Dockerfile`, `smoke-image.sh`. `build.sh v0.0.9` made twelve archives; npm's four check against `npm-twin_SHA256SUMS`, and the Linux arm64 one runs. The three images were built and passed their smoke tests on Linux **arm64**; npm's was seen `healthy`, and took a publish of 300 KB with npm through a mapped port. **The amd64 image was not built or run here**, the workflows weren't run, and nothing was pushed.
- **The image's clock is the command's default, `step`**, from where the seed ends: the charts are the same in every run, and the CI's token is good. On a wall clock the token has ended and the last week is empty. Buildkite's trouble with it, a limit whose minute never ends, isn't here, as npm's twin has no limit.
- **`ghcr.io/jay-aye-see-kay/npm-twin` will be private until it is made public by hand**, as [319](319-ship-buildkite-twin.md) says of the one before.

**From outside**: [`npm.txt`](../../cmd/npm-twin/testdata/npm.txt) has 72 command lines of npm 11.19.1 on the example world, each of which works, is refused as npm refuses it, or is a 501 by name; `TestFetchesOfNpmsPages` the requests in npm's pages. No answer broke npm on its body. What a consumer would trip on:

- **Fixed**: a page's script couldn't read the registry's 501s, which had no `Access-Control-Allow-Origin`; a scoped name with its slash as it is, where npm wants `%2f`, was "no endpoint" and now is told so; days asked for by the consumer's own clock are a 501 that now says the twin's day.
- **Said in the docs** ([pointing npm at it](../../docs/npm.md#pointing-npm-at-it)): **a `publishConfig.registry` sends a trial to the real npm** past an `.npmrc`, and what doesn't, held by `TestWhichRegistryNPMAsks`; the 404 of a bad token; trusted publishing, which npm tries first in Actions and gives up (`TestNPMInActions`).
- **Left**, in order: [npm client gaps](../backlog/npm-client-gaps.md). New question Q44: what an `OPTIONS` answers.

**Decisions**

- The job gives npm its registry as two flags, always, as nothing else beats a `publishConfig`.
- The world has packages that need each other alone, so all of it installs.
- `story.Adopted` tells downloads by weights that change over time; `npmpack.Package` has a `Readme`, which npm's client sends in the manifest and has no place in the `package.json`; `npmtest`'s `Program` is npm for a consumer that starts it itself.
- `TestEveryTwinIsReleased` has no list of twins that wait any more.

**For later cards**

- 336: npm's part of `v0.0.9.md` and of the README is there. The release's title and tag message still name `github-twin` alone. The two parts of the README that say "a second" and "a third twin" may want one beginning.
- npm 9 to 16: an operation more changes lines of `npm.txt`: `TWIN_NPM_UPDATE=1`, and read the difference. What the README and `v0.0.9.md` say is refused changes too.
- npm 11: `npm audit signatures` is what a release job ends with.
- npm 17: the old copy that `TestConsumerReleasesFromCI` puts between is what a consistency setting would do.
- To move the example world's end, move `lately` and the days of `downloads` together: `last-year` is whole only from a first of January.

**Least sure**: whether the 501 for an `OPTIONS` hides an answer that a browser's dashboard needs, and everything a publish answers, which no card has seen npm say.

**Network**: clones of `npm/registry` and `actions/setup-node` on GitHub, and `gen:specs`. Nothing of `registry.npmjs.org` or `api.npmjs.org`.

`mise run verify`, `gen:check` and `contracts` (260 of 260) exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on the command with its examples, the server, the routes, the story and the world. Nothing the agreement suite selects, samples or skips changed, and no mutants were run.
