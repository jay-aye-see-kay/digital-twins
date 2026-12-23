# 208: Deleting and restoring

Depends on: 206.

In parallel with: 207.

## Goal

Deleting and restoring, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

The four events, twelve operations, the 30 days, `package_downloads_recorded` and the 5,000 rule.

## Out of scope

What the design gives to another card.

## Done when

- [x] A workflow deletes a version, sees it under `state=deleted`, restores it with its tag, and can't once the clock has moved 30 days; who may do each is tested by role and scope.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Packages and versions are deleted and restored over REST, for an organisation's, a user's and the caller's own, in both versions of the API. The rules, who may do each and how sure that is are in [packages](../../docs/packages.md#deleting-and-restoring) and [over REST](../../docs/packages.md#over-rest); the code is `pkgdomain/events_delete.go`, `pkgproj/apply_delete.go` and `rest/service_package_write.go`. Nothing was captured, so each answer is documented or believed.

**Found in GitHub's docs, and served**

- A deleted name isn't reserved: another package may take it, and then the old one can't be restored until that one is deleted. So a push to a deleted package's name makes a new package, and a push of a deleted digest a new version.
- An administrator of the package may delete and restore, whoever owns the organisation (K23, the guide's reading).
- `state=deleted` is served to the package's administrators, who can restore what it lists.

**Refused by name (501)**, as nothing gives GitHub's answer or its words: the last version and the last tagged one (K3); over 5,000 downloads, past 30 days, a name taken again, and restoring what isn't deleted (K19); and three new ones: a restore by name with several deleted packages of it, or with the `token` parameter (K31); a version whose tag has moved (K32); `state=deleted` for a reader who isn't an administrator, and a deleted version by its ID (K33).

K31 stops the very steps GitHub's guide gives for a taken name (delete the new package, restore the old one) while both are within their 30 days. It is worth a capture, as are K3 and K19: GitHub's messages for those are remembered, but no source for them was found.

**For 210**: nothing here sends `registry_package`, whose actions are only `published` and `updated`; the events are in `silent` with that reason. A push after a delete is a first publish again, of a new package or version.

**For 212 and 215**

- `Version` in the events is a string, but `pkg.versions` in the domain is keyed by `digest.Digest`: npm's versions need another key, and `version.size` is a container's. The last tagged version rule (K3) is a container's too.
- `deleted_package_tags`, the unique indexes over what isn't deleted, and `packageIDOf`, which finds only that, are for every type. An `ON CONFLICT` on a package or a version has to say `WHERE deleted_at IS NULL`.
- Whether a deleted npm version may be published again is npm's own question: this card took a container's from the guide's "still available and not reused".

**For 216**: the twelve operations refuse any type but `container` in `packageAccess`, so npm opens there. The handlers have nothing of containers but `containerPackage`.

**Agreement suite.** Twelve more REST writes, sent by `TestPackageWritesReadBack` and read back over REST alone. No entity, variant, step or shard changed, and no coverage list, so what the suite compares, samples and skips is as before.

There is no new concurrent code. `TestAPullOutlivesItsPackage` deletes its package now, and passed with `-race`.

`mise run verify` passes, and fidelity has 0 unexplained.
