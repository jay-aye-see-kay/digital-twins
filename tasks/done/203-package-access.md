# 203: Package access

Depends on: 201.

In parallel with: 204.

## Goal

Package access, as [the design](../../docs/packages.md) has it.

## Context

[Packages](../../docs/packages.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number, and adds nothing to the binary's dependencies that the design doesn't name. In this card's text a bare card number below 22 that was missed in renumbering is the design's own numbering: add 199.

## In scope

Roles from every row of the design's table; grants, inheritance, visibility and `org_package_settings_changed`; what a credential narrows, an installation's reach included, as one function that all origins and REST call. Each list and lookup binds the credential's `AccessKey`.

## Out of scope

What the design gives to another card.

## Done when

- [x] A table test has every base-world viewer against a private, internal, public, inherited and granted package, for read, write and admin.
- [x] New concurrent code is run once with `-race`, scoped by `-run`. There is none.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Built who may read, write and administer a package, by the design's table. The rules, how sure each is and the tables are in [packages](../../docs/packages.md#who-may-do-what).

**For 205, 206, 207 and 209: ask one function**, inside `Exclusive`:

```go
err := tw.Packages().Authorise(ctx, credential, pkgproj.ViaRegistry, pkgproj.Pull, name)
```

- `via` is `ViaRegistry` or `ViaREST` (which takes no anonymous caller and no App's token). The action is `Pull`, `Publish`, `Delete` or `Restore`. `Publish` is nil for a new package the caller may make.
- `credential` is the caller's `orgproj.Credential`, the zero one for nobody. A user's login without its token's scopes is refused, so pass the whole of it.
- Its errors are `ErrAnonymous`, `ErrScope` and `ErrIntegration` (of the credential, whatever the package), `ErrNotFound` (hidden, missing, or not theirs to make), `ErrRole` (they can read it) and `pkgdomain.ErrDeclined` (an open question, by number).
- **205**: a token's scope list is one call for each action. Ask again on each request, as the design says: nothing is cached.
- **206**: ask `Allows(credential, via, action)` before a listing, which has no one package. `Action.Scopes()` has the names for a 403. `Package` has `Inherits`.
- **207, 209**: the `Reader`'s methods still hide what the viewer can't read, and with the credential in the context they need its scope or permission too. Ask `Authorise` before appending a push: the domain knows an installation's permission and repositories, not how its token was narrowed. A mount asks `Pull` of `from`.
- **204**: the verbs for `package_visibility_changed`, `package_access_granted`, `package_access_removed`, `package_inheritance_changed` and `org_package_settings_changed` are left to it.

**Refused by name**: K1 (a link in settings too, now), K5, K16, and the new K21 and K22, on what members may publish.

**Where the design was wrong or silent**

- K5 covers a package that is linked and doesn't inherit. The design let an installation in by the link alone, but GitHub's docs give a repository's workflows access only where a package inherits.
- What a public repository lets anyone read isn't inherited: `repo_permissions` has a `granted` column without it. Otherwise a private package linked to a public repository would be public.
- Turning inheritance off overwrites permissions too, not only on, and a package that inherits takes no grants. Both are GitHub's words.
- A grant on a private or internal organisation package, and the first publisher's admin, count only while the person is a member (believed). They come back if the person does (K24).
- A first link by a later publish turns inheriting on, unless somebody was given access before, so that a label never wipes grants (believed).
- [K23](../../docs/packages.md#open-questions), for the card that deletes: the REST descriptions ask for admin of the organisation as well as of the package; GitHub's guide asks for the package's alone. The twin takes the guide's.
- A K5 refusal tells an installation that a package it may not read is there, the one place where hidden and missing differ.

The table test is `TestWhoMayDoWhat`: every base-world viewer, and an App's tokens with, without and with less of the permission. After every event of three worlds the domain and the projection are compared, for every user and package.

`mise run verify` passes, and fidelity has 0 unexplained. What the agreement suite selects, samples or skips didn't change.
