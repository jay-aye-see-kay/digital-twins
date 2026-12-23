# 206: Packages over REST: reads

Depends on: 203, 204.

In parallel with: 205.

## Goal

Packages over REST: reads, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

The twelve `GET`s, both versions, their `optable` rows; `state=deleted` is empty so far. Contract examples and a workflow test: list, get, page through versions, find a tag's digest.

## Out of scope

What the design gives to another card.

## Done when

- [x] Every viewer kind and scope is tested over each of the three owner forms, and the agreement suite's REST-only list says why there is no GraphQL side.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

The twelve reads are served in both versions of the API, for container packages. What each caller gets, how sure that is and what is refused are in [packages](../../docs/packages.md#over-rest); the code is `rest/service_package.go`, given the reader by `rest.WithPackages`. No answer was captured, so every one is believed or documented.

**For 208**

- `state=deleted` answers `[]` in `listVersions`, after the package is found. Who may list deleted versions, and a deleted package's, isn't decided: today it is anyone who can read the package.
- `deleted_at` is left out of `fields.txt` (`package-version`), so `X-Twin-Omitted-Fields` names it on every version. Add it there and in `versionObj`.
- `packageAccess` has the credential's refusals, for `Pull`. A delete wants it with its own action, scope and words. `packageOwner` finds the account for each of the three forms.

**For 210**: `packageObj` and `versionObj` are REST's representations, which the payload's aren't: it has its own schema. The REST ones refuse an internal package's visibility (K2).

**For 212 and 216**: `packageAccess` is where any type but `container` is a 501, and `versionObj` always writes `metadata.container`.

**Where the design was wrong or silent**

- K2 costs more than one package: an unfiltered list with an internal one on its page is refused, so the story's `acme` can't be listed whole by its members. It is the open question most worth a capture.
- The description gives a user's list of versions no parameters at all. The twin pages it as the other two (K28).
- It gives no words for its 403 or 404. The 403's are from memory, with no source read (K26). From memory too, and not built: that the 404 says `Package not found.`
- K27, K29 and K30 are new as well: an organisation under `/users`, a linked repository the viewer can't read, and queries the description doesn't have.

**Agreement suite.** No entity, variant, step or shard changed, so what it compares, samples and skips is as before. Its coverage check has twelve more REST-only operations, in `coverage_package_test.go`: GraphQL's `PackageType` has no container and deprecates the others, and its packages API serves no registry with granular permissions.

There is no new concurrent code, so nothing was run with `-race`.

`mise run verify` passes, and fidelity has 0 unexplained.
