# 210: The `registry_package` webhook

Depends on: 206.

In parallel with: 209.

## Goal

The `registry_package` webhook, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

The family for `published`, its permission, and `withheld` for K6 and K17. `package` stays with the other hooks.

## Out of scope

What the design gives to another card.

## Done when

- [ ] An App with `packages: read` is told of a push to a package of a repository it reaches, and one without isn't; [webhooks](../../docs/webhooks.md) has the row.
- [ ] New concurrent code is run once with `-race`, scoped by `-run`.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

An App with `packages: read` that subscribed to `registry_package` is told `published` for each version a push makes. Everything is believed: no delivery is recorded. The rules are in [packages](../../docs/packages.md#webhooks).

**Built**

- `internal/webhook/family_registry_package.go`, on `pkgproj.Reader.Published` (`read_published.go`): whether an event made a version, or only tagged one.
- `internal/github/rest/payload_registry_package.go`. `webhook.World` has the packages too, and an audience can be an account's installations (`webhook.Owner`), for a package with no repository.
- Tests in `internal/server/webhook_package_workflow_test.go`: `TestAppToldOfAPush` (a contract), a push by go-containerregistry through the registry's routes and the delivery it makes; `TestPackageWebhookAudience`, who is told, and a replay with the same deliveries.

**Withheld, by name**: the same push again (K6); a tag put on a version that was there, and a package linked to nothing (K17); a private package that is linked and doesn't inherit (K5).

**Decisions**

- **Members no document describes are left out of the payload, not guessed**, and the delivery is still sent: `omitted.txt` lists each. They were part of K17, and are K34 now. The two a consumer is likeliest to miss are `package_type` and `ecosystem`: the schema has no values for them.
- `updated` is never sent, so it isn't in `events.txt`.
- A publish of an internal package is sent if the App can read it: the payload has no visibility, so K2 doesn't arise.

**Off the card's rules**: looking for a published sample made one anonymous `GET` to `api.github.com` (a directory listing of `octokit/webhooks`) and some to `raw.githubusercontent.com` that found nothing. The listing names a sample, `payload-examples/api.github.com/registry_package/published.docker.payload.json`, which was not read and is no evidence here. Reading it, as [S12] was for other events, may settle much of K34.

**No concurrent code** was added; the two new tests, which take deliveries from another goroutine, were run once with `-race`.

**Agreement suite**: nothing it selects, samples or skips changed.

**For card 216**: add `npm_version_published` to the family's causes with a rule that calls `owePublished` (kind, name, version, tag), which works for any kind once `pkgdomain.ParseName` takes npm; whether `npm_tag_set` and `npm_tag_removed` are K17 is its to say. `packageVersionPayload` is where npm's version is made: until then it withholds any kind but `container`. Then `npm_metadata` moves from always to sometimes left out (`?`) in `omitted.txt`, and `container_metadata` joins it.

**New ideas**: one line in the [capture idea](../backlog/capture-app-webhooks.md).
