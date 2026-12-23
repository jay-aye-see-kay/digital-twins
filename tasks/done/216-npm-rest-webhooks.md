# 216: npm over REST and webhooks

Depends on: 210, 212.

In parallel with: 215.

## Goal

npm over REST and webhooks, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

npm's half of the REST objects, its deletes and restores, and `registry_package` with `npm_metadata`.

## Out of scope

What the design gives to another card.

## Done when

- [x] 206's, 208's and 210's tests have npm rows.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

npm's packages are read, deleted and restored over REST, and an App with `packages: read` is told of an npm publish. The rules, how sure each is and what is refused are in [packages](../../docs/packages.md#over-rest) and its [webhooks](../../docs/packages.md#webhooks). Nothing was captured, so all of it is documented or believed.

**Over REST.** The 24 operations take `npm` in both versions of the API, with the same callers, refusals and pages as for containers. A version's `metadata` is its type alone, as in the description's examples: no dist-tag shows anywhere. Any version can be deleted but the one `latest` is on (K36) and the only one (K3), or a public one with over 5,000 downloads (K19). What is deleted is gone from the packument and its tarball's address, and comes back with its dist-tag.

**The webhook.** `npm_version_published` is a cause of `published`, by the audience rules of a container's. `npm_metadata` (`rest/payload_npm_metadata.go`) has what the manifest says, in the schema's names. GitHub's page on webhooks mentions no tags and gives `updated` no cause, so `npm_tag_set` and `npm_tag_removed` stay in `silent`, now under K17.

**The published sample was read**: the one page of `octokit/webhooks` that 210 named, and nothing else there. It is third-party evidence, of one image, and read through a tool that summarises, not as raw bytes. For **containers** it settled `registry`, `summary`, `manifest`, `metadata`, `package_files`, `container_metadata.labels` and `.manifest` of an image, and `tag` for a push by digest: its name is `""`, and `package_url` ends at the colon, where 210 had `@sha256:…`. It settled nothing for **npm**, nor `package_type`, `ecosystem` or `body`: its package half is another payload's and contradicts itself. K34 lists where the twin still differs from it: `namespace`, `author`, the version's times and an owner's capitals. If the sample shouldn't be used, that is `containerVersionPayload` and `containerRegistry`.

**Where the design was wrong or silent**

- **K41** is new: the description's npm examples have a repository's page as `html_url`, from 2019, when npm's packages were a repository's. The twin gives a container's form.
- An image's layers are kept whole now (`container_manifests.image`), as `container_names` has a repeated one once.

**For 217**: `npm publish` normalises a manifest, so what it sends decides `npm_metadata`: its `contributors` are objects, which the schema's strings leave out. REST's deletes are the only way to take a version away, as `npm unpublish` is K15. `pkgtest.NPMBody` makes a publish's body for a test in any package.

**Agreement suite.** Nothing it selects, samples or skips changed.

There is no new concurrent code; the new webhook and restore tests passed with `-race`. `mise run verify` passes, and fidelity has 0 unexplained.
