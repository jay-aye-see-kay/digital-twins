# 217: A real `npm`

Depends on: 215, 216.

## Goal

A real `npm`, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

`nodejs` joins the flake. `npm publish`, `install`, `dist-tag`, `view`, with the version pinned as [gh's](../../docs/tools-and-shipping.md) is; `cut_off` against its retry.

## Out of scope

What the design gives to another card.

## Done when

- [x] It runs in `mise run check`, with outbound access closed.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

`nodejs` is in the flake, so npm 11.19.1 on node 24.22.3 is what the tests run, and no longer whichever npm the machine has. `flake.lock` didn't move. How it is pinned and re-pinned is in [tools and shipping](../../docs/tools-and-shipping.md#after-nix-flake-update), and how to point npm at a twin in [packages](../../docs/packages.md#reaching-it).

**The pin** is `Pin` and `NodePin` in `internal/github/registry/npm/npmtest`, which has 214's `consumer` too, for any package's tests. Another version, or none, skips the tests with the reason, and fails them under `TWIN_GH_REQUIRED`, as for gh and git: both were tried by hand. The fixture is unchanged: taken again with the flake's npm, it is the same bytes but for the port. `TestNPMPublishes` now compares what npm sends with it on every run, without the tarball's compressed bytes, which may differ by platform.

**One release from end to end**, `TestNPMReleaseWithdrawn` in `internal/server`: alice publishes two versions linked by `repository`, REST has them, an App is told of both, bob installs the first and runs it. Deleted over REST, it is gone from `npm view`; `npm install` of it is an `ETARGET`, and `npm ci` from the lockfile an `E404`. Restored, both work again.

**`npm_metadata` against what npm sent**: every member that is there is as npm sent it, but for `dist.tarball`, which is the registry's address by design. Left out are

- `contributors` and `maintainers`, which npm makes objects of, and `man`, which it makes an array of: the schema has strings, and an object. 216 knew of the first. `man` is now named in K34; what GitHub sends for these isn't known.
- `type`, `exports`, `peerDependenciesMeta`, `publishConfig`, `readmeFilename` and any field of the author's own, for which the schema has no name.

**`cut_off`** (`TestNPMCutOff`, and 214's tarball): a publish that is cut off on its way npm sends again by itself, and it is one event. A packument or a tarball that is cut off fails with `ECONNRESET`.

**Found**: the scope's registry in `.npmrc` wins over `publishConfig.registry`, so a package that names `https://npm.pkg.github.com` there is published to the twin unchanged.

**Cost.** With npm's tests the npm package takes 24.0 s against 23.0 s without, as the 200 MB publish beside them takes longest, and about 8 CPU-seconds more. The release takes 3.5 s and 5 CPU-seconds by itself, in parallel with the rest of `internal/server`. `check` and `verify` run the same ones. All on 2 cores, on a machine busy with other work.

Nothing new is concurrent but the test's own record of publishes; the new tests passed with `-race`. What the agreement suite selects, samples or skips didn't change. `mise run verify` passes, and fidelity has 0 unexplained.
