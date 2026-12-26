# Packages

> How the twin serves GitHub Packages: the package model and who may read, write and delete, the container and npm registries as origins of their own, the blob store beside the event log, and what stays refused. Built, and mostly believed: a section names its code, and what nothing settles is an [open question](#open-questions).

A consumer publishes and installs with `docker`, `crane` or `npm` as it would against `ghcr.io` and `npm.pkg.github.com`, and reads and deletes the same packages over REST. All of it is one projection.

Each rule says how sure we are:

- **observed**: seen on 2026-12-23 from public registries, anonymous and read-only ([what was seen](#observed)). Not a recording.
- **captured**: in the [`registries` capture](#captured), whose steps are its files' numbers. The twin gives the same answer but where a rule says otherwise, and a test asks it all the probe asked and compares each with its file (`TestTheProbesAnswers`).
- **documented**: a source in [brackets](#sources), read the same day. Believed until captured.
- **(twin)**: the twin's own choice.

What nothing settles is refused by name and numbered under [open questions](#open-questions), K1 onwards.

```mermaid
flowchart LR
    docker["docker, crane"] -->|"/v2/, /token"| co["container origin"]
    npm --> no["npm origin"]
    rest["REST client"] --> api["API origin"]
    co --> lock["Twin.Exclusive: who, what, append"]
    no --> lock
    api --> lock
    lock --> log[(event log)] --> proj[(projection)]
    co <-->|"bytes, streamed, no lock"| blobs[(blob store)]
    no <-->|"bytes, streamed, no lock"| blobs
    log -. "digest and size" .-> blobs
```

## The model

| Thing | What it is | Evidence |
| --- | --- | --- |
| **Package** | An owner (an organisation or a user), a type (`container`, `npm`) and a name, unique together. A container's name may have slashes; npm's owner is its scope (`@acme/name`), which REST leaves out of the name | [spec]; the npm name from its examples |
| **Version** | A container's is one **manifest**, named by its digest: an index and each platform's manifest are versions of their own. npm's is one semver version with one tarball | [spec] examples; that a platform's manifest counts is believed |
| **Tag** | A container tag or an npm dist-tag points at one version and can move. A version it leaves stays, untagged | [oci], [npm-registry] |
| **Linked repository** | None or one. It gives a package its `repository`, and access where it [inherits](#who-may-do-what) | [connect] |
| **Visibility** | `private` at first; `public`, which can't be undone; `internal`, an organisation's members | [access] |

Names are lowercase ([oci]'s grammar, [npm]) and an owner is matched ignoring case.

**Linking.** A container's `org.opencontainers.image.source` label [connect] and npm's `repository` field [npm] link a package as it is first published. The label is in the image's config blob, and an index has annotations instead [container]; so does what isn't an image, such as a chart (believed). A multi-platform image's index is pushed after its platforms, so the label counts until a package has been linked once: the first publish that names a repository there is links it, and none does after that, unlinked or not (believed). Unlinking and linking later are done in settings, which no API has. A label is a repository's address on `github.com`. One that names no repository there is links nothing (twin); one that names another owner's, or one the publisher can't write to, is [K1](#open-questions).

**What REST shows.** A `container` version's `name` is its digest and `metadata.container.tags` its tags; an `npm` version's `name` is its version and `metadata` has the type alone [spec]. Nothing shows a dist-tag, a size or a download count. `updated_at` moves with a publish or a tag, the package's and the version's; the version a tag leaves keeps its own, and a link moves nothing (believed). Labels and annotations give a version its `description` and `license` (believed), as sent. `package.visibility` has only `private` and `public` in the schema: [K2](#open-questions).

### As built

`pkgdomain` checks and `pkgproj` projects what [events](#events) say. Both read a container's manifest and its config through `pkgdomain.Read`, and [npm's](#npms-model) manifest through `ReadNPM`.

| Table | Holds |
| --- | --- |
| `packages` | Owner, type, name, visibility, linked repository, whether its access is inherited and whether it was ever linked, first publisher. A deleted repository is let go. A deleted package keeps its row, with `deleted_at` and `restorable_until`, and so do its versions theirs |
| `package_versions` | Name (the digest, or npm's version), description, licence, publisher. The package's and the first version's ID are both the first push's sequence. `downloads` is what the harness said |
| `package_tags`, `deleted_package_tags` | The version each tag is on, and the event that put it there; the tags a deleted version had, for its restore |
| `container_manifests` | A version's media type and size, and an image's config, layers and labels. Its bytes are in the blob store, by its name |
| `package_user_grants`, `package_team_grants` | The role a person or a team was given |
| `org_package_settings` | An organisation's settings, once it changed one |
| `package_roles` | Each user's role on each package they have one on. Derived in every tick that could change one |
| `container_names` | What a manifest names, each once, in its order: an image's config and layers, or an index's manifests |
| `npm_versions` | A version's manifest, as published, and its tarball: digest, size, `shasum` and `integrity` |

`pkgproj.Reader` (`Twin.Packages()`, inside `Exclusive`) is the one way to read them: `Package`, `Packages`, `Versions`, `VersionByID`, `VersionByName`, `VersionByTag`, `Tags`, `Blob` and `Role`, `Packument` and `NPMManifest` for npm, `Image` for a container's, and for what is deleted `DeletedVersions` and `DeletedVersionByID`. Each takes the viewer, and answers `ErrNotFound` for a package they can't read. Who can read one is [who may do what](#who-may-do-what).

### Deleting and restoring

Built (`pkgdomain/events_delete.go`), over [REST](#over-rest) and by events.

- A package or a version can be deleted, then restored within **30 days** if its name hasn't been taken again [delete]. The 30 days are the clock's, the last second included (believed): after them no read finds it, by the [read clock](projection.md#reads-see-only-what-is-visible).
- **What is deleted is gone** from every list and lookup, `version_count`, the registry's tags and manifests, and the blobs that only it named (believed). It comes back whole: its ID, times, tags, grants and link (believed). Neither moves `updated_at` (believed).
- **Its name is free at once** [delete]: a push to a deleted package's name makes another package, of whoever may publish a new one there, and a push of a deleted version's digest another version (believed), each with an ID of its own. The tags of a deleted version are free too (believed). A restore is refused while the name is taken, so the new one has to be deleted first [delete].
- Then **two deleted packages have the name**, and nothing says which one a restore by name gets: [K31](#open-questions), until only one is within its 30 days. Versions have IDs, so a restore of one of two with a digest is by that (`version_id` in the event).
- A version whose **tag has moved** to another one meanwhile can't be restored: [K32](#open-questions).
- A deleted package's versions aren't deleted themselves: those that were before it keep their own 30 days.
- A public package or version with more than **5,000 downloads** can't be deleted [delete]; for a package, any of its versions that aren't deleted (believed). No API shows the count, and the twin doesn't count its own pulls, as a pull isn't an event: the harness says the total so far with `package_downloads_recorded` (twin).
- Deleting the last version, or a container's last tagged one, is [K3](#open-questions); npm's `latest` is [K36](#npms-model), so the version a package's installs get can't be deleted, and any other can, tagged or not: npm has no rule of a last tagged one (believed). Deleting a platform's manifest leaves an index that can't be pulled there, as nothing documents a check.
- A deleted version's bytes stay in the [blob store](#the-blob-store).

## Who may do what

Built, and the same for containers and npm but where the table says: [in code](#access-in-code). A viewer's **role** on a package is `read`, `write` or `admin` [access], the highest of:

| From | Role | Evidence |
| --- | --- | --- |
| Owning the organisation, or being the user it belongs to | admin | [permissions] |
| Having published it first | admin | [permissions]; whether that outlives inheriting is [K4](#open-questions). In an organisation, only while they are a member (believed) |
| A grant to the person, or to a team of theirs | the grant's. A user's package takes no teams; a private or internal organisation package only members, and the grant counts only while they are one (believed). A team's goes to the teams below it too, as a repository's does (believed) | [access] |
| Inheriting from the linked repository | the one they were given on it: admin is admin. What a public repository lets anyone read isn't inherited, as visibility isn't | admin [delete]; that triage reads and maintain writes is believed, and so is the last |
| `internal`, to an organisation's member | read | [access] |
| `public`, to anyone | read | [permissions] |

- **Inheriting** is of access, **not of visibility** [access]: a public repository's package starts private, unless [a workflow's job](actions.md#job-tokens) published it. It is on when the package is linked as it is first published, unless the organisation turned that off, and off when linked later. A first link by a later publish turns it on too, unless somebody was given access before (believed). Turning it on or off overwrites the permissions there were [access]: on, the grants; off, the inherited access. While it is on, the package takes no grants [access].
- **Settings** (visibility, grants, inheriting, the link) are an administrator's [access]. Linking to a repository they can't write to is [K1](#open-questions), as a label is.
- **Repository-scoped** packages, which always follow their repository, are Maven's and Gradle's [permissions], so neither registry here has them. Container and npm both have granular permissions.
- **A new package** in a user's namespace is that user's to make. In an organisation, a member may, within the visibilities it allows [access]; all of them until it says otherwise (believed). As a package starts private, a member who may publish only others is [K21](#open-questions), and one who makes a package a visibility members may not publish is [K22](#open-questions). An owner may do either (believed). Anyone else is refused (believed).
- **A repository that is transferred** loses its link, and with it the access that was inherited [permissions]. One that is deleted does too (believed).

**The credential narrows the role.** A classic token needs `read:packages` to pull, `write:packages` to publish or restore, and `read:packages` with `delete:packages` to delete [permissions], [spec]. `write:packages` includes `read:packages`, as in the twin's [scope table](server.md#token-scopes).

| Credential | What it may do | Evidence |
| --- | --- | --- |
| None | Pull a public container. Not npm, whose installs need a token even when public | [permissions], [npm] |
| Classic token | Role and scopes, over the registries and REST | documented |
| Installation token | **Registries:** by its `packages` permission, a package that inherits from a repository it [reaches](server.md#apps), and any public one, to read (believed); a job's token, the next line, has more. A new package, one linked to nothing and one that is linked and doesn't inherit are [K5](#open-questions). **REST:** the integration 403 | the permission is in [spec]'s `app-permissions`; every `packages` operation there is `enabledForGitHubApps: false` |
| Actions' `GITHUB_TOKEN`, [a job's token](actions.md#job-tokens) | By its `packages` permission, over the registries and REST: administers a package linked to its repository, inherited or not, and pulls any public one. It may publish a new one in its repository's account, which is then linked to the repository, whatever the package says of itself, with the repository's visibility and access. No event gives a repository access to a package it isn't linked to, so that one is as to a stranger | the page on [packages and Actions][actions-packages]: "repositories that publish packages using a workflow, and repositories that you have explicitly connected to packages, are automatically granted admin permission", "inherits the visibility and permissions model of the repository where the workflow is run". That deleting and restoring take `packages: write`, and that it reads over REST, are believed. A package that says it is another repository's is refused by name (K1) |
| Fine-grained token | Nothing: "only supports … (classic)" [permissions]. The twin has [none yet](../tasks/backlog/fine-grained-tokens.md) | documented |

What a viewer can't read answers as what doesn't exist: a 404 over REST, and each registry's own words below. A credential without the scope or permission is refused before the package is looked at, so that says nothing of it either, a public one included (believed). Two exceptions. A K5 refusal says that the package is there, which is the twin's. And whoever may publish a new package learns that a name is taken, by being refused it: asking for less, they learn nothing.

### Access in code

`pkgproj.Reader.Authorise(ctx, credential, via, action, name)` is the one answer, for each registry (`ViaRegistry`) and REST (`ViaREST`), and `Allows` its first half, for a listing. The actions are `Pull`, `Publish`, `Delete`, `Restore` (a version) and `RestorePackage`, which is asked of the last deleted package with the name; each has its `Role()` and `Scopes()`.

| Error | Means |
| --- | --- |
| `ErrAnonymous` | It needs a credential. To pull from npm's registry, it is a public package's alone |
| `ErrScope`, `ErrIntegration` | The credential can't, whatever the package |
| `ErrNotFound` | They can't read it, there is none, or they may not make it |
| `ErrRole` | They can read it, and no more |
| `pkgdomain.ErrDeclined` | An open question, named |

The rules are in `pkgdomain`: `Access.Role` for a user, `BotRole` for an installation, `Creator.Check` for a new package. The domain asks them from its index to admit an event, and the projection from its tables to fill `package_roles`; a test compares the two after every event. How far an installation's token was narrowed is the credential's, so only `Authorise` knows it: a write asks it before it appends. A read by the `Reader` needs the scope or permission too, so an origin that forgot to ask gives nothing away.

## Over REST

24 operations are in scope, twelve reads and twelve deletes and restores, each once for an organisation, a user and the caller. The three `docker/conflicts` lists are the legacy registry's and stay out. All are built (`service_package.go`, `service_package_write.go`), alike in both versions of the API.

| Caller | Answer | Evidence |
| --- | --- | --- |
| Nobody, for a public package too | 401 `Requires authentication` | the status [spec] |
| An App's installation, whatever its permissions, but for [a job's token](#who-may-do-what) | 403 `Resource not accessible by integration` | [spec] has every one `enabledForGitHubApps: false`; the words are the API's usual, believed |
| A classic token without `read:packages` | 403 `You need at least read:packages scope to list packages.`, or `to get a package.` | the status [spec]; the words are remembered, with no source read ([K26](#open-questions)) |
| One with it, who can't read the package | 404 `Not Found`, as for a package, a version or an owner that isn't there. A list leaves it out | the 404 [spec], for a list of versions; the rest believed |
| One who [can](#who-may-do-what): an owner, a member, a team's member or an outside collaborator, by the role each has | 200 | documented |

The three refusals of a credential come before the owner, the type and the package are looked at, so they say nothing of them. An organisation's packages are under `/orgs` and a user's under `/users`: the other form is a 404 (believed, [K27](#open-questions)).

A delete is a `DELETE` and a restore a `POST` to `…/restore`, of a package or of a version by its ID. Each is one event, and answers 204 with no body [spec].

| Caller of a delete or a restore | Answer | Evidence |
| --- | --- | --- |
| Nobody, or an App | As above | as above |
| A classic token without `read:packages` and `delete:packages`, or to restore `read:packages` and `write:packages` | 403 `You need at least read:packages and delete:packages scopes to delete a package.`, or `read:packages and write:packages scopes to restore a package.` | the status and the scopes [spec]; the words made after the reads' ([K26](#open-questions)) |
| An administrator of the package, [by any way of being one](#who-may-do-what), under `/orgs`, `/users` or, for their own, `/user` | 204 | [delete]; [spec] asks for more of an organisation's ([K23](#open-questions)) |
| One who reads or writes it | 403 `Must have admin rights to Package.` | the status [spec]; the words after a repository's ([K26](#open-questions)) |
| One who can't read it; anybody but its administrator, for a deleted package | 404 `Not Found`, as for what isn't there | [spec]; the second believed |

What GitHub refuses in words nothing documents ([K3, K19](#open-questions)), and what nothing settles (K31, K32), is a 501 that says which.

- **A list** needs its `package_type` [spec]. A page past the first 10,000 results is a 400 [spec], worded as the description has it (believed), for packages and not for versions. The `Link` has the owner's ID, `/organizations/{id}/packages` or `/user/{id}/packages`, as other lists have (believed), and the twin answers there.
- **Versions** take `state`: `active` by default, and `deleted`: those that can still be restored, each with its `deleted_at` and the tags it had (believed). They are listed for an administrator of the package, who can restore them; for anybody else who reads it, that and a deleted version by its ID are refused by name ([K33](#open-questions)). [spec] gives a user's list of versions no parameters; the twin takes the same ones there (believed, [K28](#open-questions)).
- **URLs** are as in [spec]'s examples: those of `/user/packages` have `/users/<login>`. A name's slashes are `%2F` in a request and in every URL (believed).
- **`repository`** has the 46 fields [spec]'s example has. It is left out for a package linked to nothing, as in the examples, and for a viewer who can't read the repository (believed, [K29](#open-questions)).
- **npm's packages** answer alike, for every caller and operation. The name in a path is without its scope, which is the owner (`/orgs/acme/packages/npm/web`), and a version's `metadata` has the `package_type` alone, as in [spec]'s examples. Their `html_url`s are made as a container's (believed, [K41](#open-questions)).
- **Not served**: `metadata.docker`, the legacy registry's. `description` and `license` are there only if the version was published with them.
- **Refused by name** (501): an internal package, and a list with one on its page ([K2](#open-questions)), so list with `visibility=private` or `public` where there is one; any type but `container` and `npm`, as the twin holds none; a list with no `package_type`, and a type, `visibility` or `state` the description doesn't have ([K30](#open-questions)).

## Events

Causes only, in a domain of their own (`pkgdomain`), projected by `pkgproj`.

| Event | Payload | Caused by |
| --- | --- | --- |
| `container_manifest_pushed` | `package` (`acme/api/web`), `tag` if any, `media_type`, `manifest` and `blobs`, each `{digest, size, data?}`. `blobs` are an image's config and layers, each once, in the manifest's order | `PUT /v2/…/manifests/…` |
| `npm_version_published` | `package` (`@acme/web`), `version`, `manifest` (its JSON as sent, with `dist`), `tags`, `tarball` `{digest, size, data?}` | npm's `PUT /@acme%2fweb` |
| `npm_tag_set`, `npm_tag_removed` | `package`, `tag`, and to set `version` | the dist-tags endpoints |
| `package_deleted`, `package_restored`, `package_version_deleted`, `package_version_restored` | `type`, `package`; `version` (its name), and to restore `version_id` where two deleted ones have it | REST |
| `package_visibility_changed`, `package_access_granted`, `package_access_removed`, `package_linked`, `package_unlinked`, `package_inheritance_changed` | the package (`type`, `package`), and what changed: `visibility`; `user` or `team`, with a `role`; `repo`; `inherits` | a package's settings: the seed or `/_twin/events`, as GitHub has no API for them |
| `org_package_settings_changed` | `org`, and what changed: `members_can_publish_public`, `_private`, `_internal`; `inherit_access`, for new packages | an organisation's settings, likewise |
| `package_downloads_recorded` | `type`, `package`, `version`, `downloads`: the total, which only rises | the harness (`twin`) alone |

- **The manifest `PUT` is the cause**, not the uploads before it: until then the registry has only bytes. The event names every blob the manifest does, so that a log without its bytes fails at load. An index names manifests, not blobs: each has to be a version of the package already, of the size the index says, so the event has no `blobs`.
- **What a manifest may be**: an OCI or Docker schema 2 image manifest or index, with the members of its type and the `mediaType` it was pushed as (OCI's may leave it out). A manifest or an image's config over 4 MiB is refused by name, as the twin reads them whole (twin). A refusal wraps `pkgdomain.ErrManifest` (malformed), `ErrManifestUnknown` or `blob.ErrMissing` (something it names isn't there), or `ErrDeclined` (the twin's own "not implemented").
- **The projection derives** the package (its first publish makes it, by that actor), versions, tags, link, description, licence, counts and times. It reads labels from the config blob in the tick. That is still a function of the log, as the digest fixes the bytes.
- **Publishing the same manifest again** under a tag that has it is recorded, as GitHub is asked again; it makes no version. Whether it moves `updated_at` is [K6](#open-questions).
- **Uploads, mounts and registry tokens are transport state**, in memory and gone with the process. So a layer that was uploaded or mounted, and that no manifest has named yet, is there for `HEAD` in that repository until the twin stops, as a client expects between its uploads and its `PUT`.

## The blob store

The first state outside the log, for packages and for [the logs of Actions' jobs](actions.md#logs). The reason is size: ghcr takes layers of 10 GB [container], which no JSONL line or `[]byte` can hold.

**In code**, `internal/blob`: files at `<dir>/sha256/<first two>/<hex>`, written to a temporary name and renamed when the digest is right. So a file under its digest is always whole, a second copy takes no more room, and two twins can share a directory. Nothing is synced to the disk by hand, so this holds when a twin is killed, not when the machine loses power.

| To | Use |
| --- | --- |
| name a blob in an event | a `blob.Ref` (`digest`, `size`, `data`), from `Store.Ref(digest)`, which fills `data` when it is inline, or `blob.NewRef(bytes)`. The payload has a `Blobs() []blob.Ref` method (`blob.Namer`) |
| ask in a domain's `Check` whether it is there | `blob.Source`'s `Check(ref)`, and its `Bytes(ref)` for a document an event's meaning is in. `domains.With(source)` hands it to the domains, as `pkgproj.New(source)` does to the projection: the twin gives its store, and `domains.All` one that has inline blobs only |
| read one | `Store.Open`, `Store.Stat`. The twin stores an event's inline blobs before the projection sees it, so every blob a recorded event names is there |
| write one | `Store.Put` for a stream whose digest is known; `Store.Upload` for one that comes in pieces, or whose digest comes last; `Store.Offer` for a document that is stored only if its event is recorded |

`Twin.Blobs()` is the store, for use without the lock. The errors are `blob`'s own, so a domain wraps them in the event log's: `ErrMissing` in `ErrReference`, the others in `ErrInvalid`.

| Rule |  |
| --- | --- |
| **Where** | `-blob-dir` (`GITHUB_TWIN_BLOB_DIR`): by default a temporary directory removed on exit, as [`-git-dir`](server.md#running-it) |
| **Inline** | A blob of **64 KiB or less is in its event**, as base64 `data`, and a larger one never is (twin). The twin does it as it appends, so a world of small packages stays one file, whoever pushed them. 64 KiB holds the configs, manifests and tarballs a test makes, at under 90 KB a line. A small blob without its data, or a large one with it, is refused, so a log has one form |
| **Missing at load** | Fails, on the line, with every missing digest of the log listed: the domain says what an event lacks (`eventlog.Completer`), and `Load` asks it of the lines it hasn't reached too. The load checks that a blob is there and its size, and hashes only inline data: hashing 10 GB at each start is slow, and a client checks what it gets. The same check refuses an event at `/_twin/events` (422), naming the first digest that is missing |
| **Streaming** | In and out through a fixed buffer, hashed on the way in, with the twin **unlocked** |
| **Deleting** | Nothing in the twin deletes a blob. A replay needs a deleted version's, a restore too. The directory is the harness's to remove |
| **Abandoned uploads** | In `<dir>/uploads/<process>/`: removed by a cancel and on exit. A crash leaves them, and no twin reads them |
| **Access** | Never by digest alone in a registry: a blob is served through a package that names it, to a viewer who can read that. The control plane has no viewer, and gives any |

**Moving a world.** `GET /_twin/events` stays the save. What isn't inline moves beside it: `GET /_twin/blobs` lists each digest the log names, with its size and whether it is inline, and `GET` and `PUT /_twin/blobs/{digest}` stream one. Or copy the directory. A blob is put before the log that names it is loaded, so a twin started with `-seed-file` needs `-blob-dir`.

**What replay becomes.** The log names each byte by its digest, so a run is fixed by the seed and log as before, but needs the blobs to be there.

### Rejected

| Alternative | Why not |
| --- | --- |
| Every blob in the log | A 10 GB layer is a 13 GB line, held in memory by every load, save and rehearsal |
| Every blob outside | Every small seed becomes a file and a directory, and the base world stops being one file |
| Blobs in SQLite | `database/sql` reads a value whole, SQLite's limit is about 2 GB, and the projection is rebuilt from the log |
| A large blob told by a recipe (a seed and a length) | Fixtures only: a real push has bytes. A test can make them and `PUT` them |

## Origins

Each registry is an origin of its own: a listener and a handler in the one binary (`cmd/github-twin/serve.go`), sharing the twin and its lock. What the two have in common is `internal/github/registry`; the routes and words of each are its own package below it, `container` and `npm`.

| Flag | Environment | Default |
| --- | --- | --- |
| `-container-addr`, `-npm-addr` | `GITHUB_TWIN_CONTAINER_ADDR`, `GITHUB_TWIN_NPM_ADDR` | none: not served, and the startup log says so. A second twin on a machine then never fails on a port it didn't ask for |
| `-container-url`, `-npm-url` | `GITHUB_TWIN_CONTAINER_URL`, `GITHUB_TWIN_NPM_URL` | the origin each request reached, as [`-api-url`](server.md#running-it). What a client follows is rooted there: the token realm, `Location`, tarball URLs |
| `-registry-tls-cert`, `-registry-tls-key` | `GITHUB_TWIN_REGISTRY_TLS_CERT`, `…_KEY` | none: plain HTTP. One PEM pair for both registries: one flag without the other, or a pair that can't be loaded, fails startup |

Bodies that name the registry without asking a client to follow it (a webhook's `package_url`) keep GitHub's names, as [`clone_url`](git.md#decisions) does. Neither origin has the API's rate-limit headers or version header (observed).

**Constant headers** are the [observed](#observed) ones, set before a request is routed, so a handler deletes those its answer doesn't have. `X-GitHub-Request-Id` counts each origin's requests, its first group 1 for containers and 2 for npm (twin). `Strict-Transport-Security` is `max-age=63072000; includeSubDomains; preload` (captured: `registries` 002), which isn't the API's. `X-GitHub-Edge-Region`'s value is redacted from captures, and it isn't sent. ghcr's JSON errors are `application/json` (captured: 007, 024), and npm's `text/plain; charset=utf-8`, its 401s and its 404 alike (captured: 031, 035, 039; the rest believed).

**No lock over the network.** The API's wrapper buffers a whole response under the lock, which 10 GB can't be. A registry request takes the lock to find the caller, check access and choose an answer, lets go, and then streams. An upload takes it again at its end. An open file outlives a delete, so a pull that has begun finishes.

In code, a handler calls `Origin.Run(w, r, decide)`:

| Step | Holds the twin | May |
| --- | --- | --- |
| `Decide(r) (Answer, error)` | yes | Read and write the twin, open a blob. It has no `ResponseWriter`, and reading the body is an error, so it can't wait for the client. An error is the twin's own, a 500: a refusal is an `Answer` |
| `Answer(w, r)` | no | Read the body and write the response, for as long as the client takes, and call `Run` again: an upload's end |

`registry.Blob(store, digest, header)`, called in a `Decide`, opens a blob and is the `Answer` that streams it, `Range` included. A small body that the decision needs, such as a manifest, is read before `Run`. `Origin.URL(r)` is the root of what a client follows. `Origin.Front` meets each request first: it takes the lock to count it, which is where a [fault rule](#faults-and-the-clock) is matched, and a broken twin's 500 comes from there.

**Stopping** cuts a registry's transfers at once: they can take minutes, so any grace would only delay the stop. A client sees a body short of its length, and what was uploaded is removed. The twin is closed when the last handler has returned.

### Reaching it

| Client | What it needs |
| --- | --- |
| `docker`, `crane` on the twin's machine | Nothing: both use plain HTTP for `127.0.0.0/8` ([docker], [ggcr]). `docker pull 127.0.0.1:8082/acme/web`. Where the daemon is in a VM, it depends [which](#a-real-docker) |
| `docker` in a container beside the twin, using the host's daemon | Nothing: **the daemon pulls, not the container**. Publish the twin's port on the host's loopback and use the same name |
| A client in a container that pulls by itself (`crane`, a build tool, a daemon of its own) | Sharing the twin's network namespace (`network_mode: service:twin`) needs nothing. Otherwise the twin's TLS and its CA trusted, or that client's own plain HTTP switch (`insecure-registries` for a Docker daemon) |
| Anything that says `ghcr.io/acme/web`, unmodified | The name resolved to the twin, and TLS with a certificate for it. Or, git's [`insteadOf`](git.md#pointing-a-consumer-at-it) for images: containerd's `hosts.toml` [containerd] |
| `npm` | A registry URL, plain HTTP anywhere: `@acme:registry=http://twin:8083/` |

**An `.npmrc` for npm**, in the project or the home directory, with a twin's npm origin on port 8083 (`-npm-addr`) and a token the twin issued:

```ini
@acme:registry=http://127.0.0.1:8083/
//127.0.0.1:8083/:_authToken=${NODE_AUTH_TOKEN}
```

- Only `@acme`'s packages come from the twin. Any other still comes from npm's own registry, unless `registry=` names one that is closed.
- The scope's line wins over a `publishConfig.registry` in the `package.json`, so a package that says `https://npm.pkg.github.com` there is published to the twin unchanged. Without that line it is published to GitHub.
- `--fetch-retries=0` has a refusal said at once: npm tries a 501 [again](#installing) first, for over a minute.

**The twin takes a certificate and never makes one (twin).** A test makes its CA with `openssl` or `mkcert`, which it has to install in the client anyway. One made by the twin would need a real clock for its dates and another source of keys, to save one command.

### A real docker

`docker login`, `push`, `pull`, `manifest` and `buildx imagetools` all work against the twin (`TestRealDockerPushesAndPulls`; [how it is run and required](tools-and-shipping.md#docker)):

```sh
github-twin -seed-file world.jsonl -container-addr 127.0.0.1:8082
echo "$TOKEN" | docker login 127.0.0.1:8082 -u alice --password-stdin
docker tag web 127.0.0.1:8082/acme/web:1 && docker push 127.0.0.1:8082/acme/web:1
```

`$TOKEN` is one the twin issued, with `write:packages`. The base world's tokens have no packages scope: seed one, or post a `token_issued` to `/_twin/events`.

**The daemon signs in, pushes and pulls**, so it is the daemon that has to reach the twin, by the image's name. `docker manifest` and `buildx imagetools` are the command's own requests, so from a container `127.0.0.1` is that container.

Tried with docker 29.10.1 and its daemon 29.8.2, on OrbStack on a Mac, with no `-container-url`: every address follows the name the client used.

| Way | Tried |
| --- | --- |
| The twin on a Mac, OrbStack's daemon in its VM | Yes: `127.0.0.1` in the VM reaches the Mac's loopback, so nothing is needed |
| The twin in a container, its port published on `127.0.0.1`, the daemon beside it | Yes, on another port than the twin's own too. This is also all that a daemon on a Linux machine sees |
| A daemon on a Linux machine, the twin outside a container | **No**: believed to need nothing, from the row above |
| Docker Desktop, the twin outside a container | **No**. Its VM's loopback isn't the machine's (believed), so publish the port of a twin in a container, as above |
| `docker` in a container, with the host's daemon | **No** `docker` for Linux was at hand; the daemon's side is the second row's |
| A client in a container that pulls by itself, sharing the twin's network namespace | Yes, with go-containerregistry, which `crane` is made of, over plain HTTP |
| The same client by the twin's name on a network | Yes, over plain HTTP, and it fails: it insists on HTTPS, so it needs the twin's TLS, as the `ghcr.io` way below |
| `host.docker.internal:8082`, from the daemon | Yes, and it fails: only loopback may be plain HTTP. `insecure-registries` would allow it: **not tried**, as it changes the daemon's settings |
| `ghcr.io/…` from a client in a container | Yes, with go-containerregistry: `--add-host ghcr.io:<the twin's address>`, the twin's TLS on port 443, and its CA in `SSL_CERT_FILE`. curl does the same with `--resolve` and `--cacert` (`TestCurlReachesGhcrOverTLS`) |
| `ghcr.io/…` from a daemon | **No**: the daemon's name resolution and trust, or its `hosts.toml`, have to be changed |

- **A login is for the name it was made with**: one for `127.0.0.1:8082` isn't one for `localhost:8082`.
- **`docker login` in a test writes to the machine's keychain**, though `DOCKER_CONFIG` is an empty directory: with no login there, docker looks for a credential helper and uses it. A `config.json` that has any, such as `{"auths":{"nowhere.invalid":{}}}`, keeps the token in that directory. An empty `DOCKER_CONFIG` also loses the user's context, so set `DOCKER_HOST`.
- **A certificate** for the `ghcr.io` ways, which signs itself:

  ```sh
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj /CN=twin \
    -addext subjectAltName=DNS:ghcr.io -keyout key.pem -out cert.pem
  github-twin -container-addr 0.0.0.0:443 -registry-tls-cert cert.pem -registry-tls-key key.pem
  ```

### Where blobs come from

GitHub answers a blob with a redirect to a signed URL on another host: its docs have runners allow `*.githubusercontent.com` beside `ghcr.io` [runners]. A container's is a `307` with no body, to `pkg-containers.githubusercontent.com`, which gives the bytes with no credential (captured: `registries` 019, 021). The URL says when it expires, as `se`: 465 s after the request, on a whole minute. That is one sample, not a rule, and an expired URL wasn't tried.

**The twin redirects too, to its own origin (twin)**: a `307` to `/_blobs/<digest>?ticket=…`, which needs no credential, as GitHub's doesn't. A client that can't follow a redirect, or loses its `Range` on the way, then fails here first. It can't show one thing: that a client drops its token when the host changes.

Built, on `registry.Tickets`, for a container's blobs and npm's tarballs. The ticket is an HMAC of the digest under a key from the seeded source, one key for each registry, so nothing is stored. It is given only to a viewer who may read a package that names the blob or has the tarball, and is good for that blob alone. It doesn't expire, so it outlives their access, as they could have had the bytes then; GitHub's ends (above). Without a good one the answer is a 403 (`DENIED` for a container's), whether or not the store has the digest (twin).

## The container registry

### Signing in

Built (`container/signin.go`).

```mermaid
sequenceDiagram
    participant C as client
    participant R as container origin
    C->>R: GET /v2/acme/web/manifests/1
    R-->>C: 401, WWW-Authenticate: Bearer realm=".../token",service="ghcr.io",scope="repository:acme/web:pull"
    C->>R: GET /token?service=ghcr.io&scope=… (Basic: any name, the GitHub token)
    R-->>C: 200 {"token": "…"}
    C->>R: the same request, Bearer
    R-->>C: 200
```

| Request | Answer | Evidence |
| --- | --- | --- |
| No bearer, `/v2/` or any repository, public too | 401 `UNAUTHORIZED` `authentication required`, and the challenge above. `/v2/` itself challenges for `repository:user/image:pull` | observed for a `GET`; that a write's challenge is for `pull,push` is [token-spec]'s |
| `/token` with no credential, for a public package | 200 `{"token"}`: no `expires_in`, no `issued_at` | captured: `registries` 002, 028 |
| `/token` with no credential, for one that doesn't exist | 403 `DENIED` `requested access to the resource is denied` | observed; a private one the same, believed |
| `/token` with a token that can read | 200; `push` as well with write | documented by [token-spec] |
| `/token` with a bad credential, or for more than the caller may do | 403 `DENIED`, the words above. GitHub's own are [K8](#open-questions) | believed |
| `/token` with a credential and no scope (`docker login`), then `/v2/` | 200 and 200, whatever the credential's scopes. `/v2/`'s body is [distribution]'s `{}` | [token-spec]; the body believed |
| `/token` with a credential, for `repository:user/image:pull`, then `/v2/` | The same: a client that signs in by following the challenge gets a token for no package | believed |
| `/token` for another kind of scope or action (`registry:catalog:*`, `delete`) | refused by name | [K8](#open-questions), [K11](#open-questions) |
| `POST /token` (OAuth2) | 405: clients then use `GET`, as docker's daemon and buildx do | believed ([K8](#open-questions)) |
| A bearer nobody issued | 403, `text/plain; charset=utf-8`, `DENIED` `invalid token` | captured: `registries` 027 |
| A bearer for another repository, or for less than it does | 403 `DENIED`, the usual words | believed |
| A bearer whose GitHub token was revoked or has expired | As one nobody issued | believed ([K9](#open-questions)) |
| A bearer whose holder can no longer read the package | 403 `DENIED`, the usual words | believed |

So `/token` gives each viewer, for a pull and for a push (`push,pull`):

| Viewer | Private | Public | Internal | Inherited | Missing |
| --- | --- | --- | --- | --- | --- |
| Nobody, or a stranger's token | 403, 403 | 200, 403 | 403, 403 | 403, 403 | 403, 403 |
| A member, who has read on the linked repository | 403, 403 | 200, 403 | 200, 403 | 200, 403 | 403, 200: it is theirs to make |
| A member with write on the linked repository | 403, 403 | 200, 403 | 200, 403 | 200, 200 | 403, 200 |
| The organisation's owner | 200, 200 | 200, 200 | 200, 200 | 200, 200 | 403, 200 |
| An App's installation with `packages: write` | K5 | 200, K5 | K5 | 200, 200 | 403, K5 |
| A token without the scope or permission, or that nobody issued | 403, 403 | 403, 403 | 403, 403 | 403, 403 | 403, 403 |

- `service` stays `ghcr.io` on any origin (twin): clients pass it back unread.
- The scopes are given all together or not at all (believed, K8). Those of one package count as one: docker's daemon asks for `pull` and for `pull,push` of what it pushes in the same request, and its push of a new package would fail if the first were refused. Who may push may pull too, though the package isn't there yet: a push looks for what is there first.
- **A registry token is opaque and in memory (twin)**: an HMAC of its credential and scopes under a key from the seeded source, kept beside what it stands for. So the same request gets the same token, it is no event, and one from a process that has stopped is one nobody issued. Each request checks the credential and the access **again**, so revoking a token, a clock past an installation token's `expires_at`, or a package made private stops a client at once. The twin's doesn't end by itself.
- **GitHub's** is base64 of `v1:`, the repository, `:` and a time in nanoseconds, within a minute of when it was given, so the same request later gets another (captured, for an anonymous one: `registries` 003, 029). It says nothing of its end, and was still good after 332 s (045, 046). How long it lasts is [K9](#open-questions).

### Protocol

Paths are [oci]'s. Answers follow it but where ghcr was observed to differ. All of it is built: [pulling](#pulling) and [pushing](#pushing).

| Operation |  |  |
| --- | --- | --- |
| `GET`, `HEAD` a manifest by tag or digest | in | `Docker-Content-Digest`, a strong `ETag` of the digest, `Docker-Distribution-Api-Version` (captured for a `GET`: `registries` 010, 015). The bytes as pushed. `Accept` has to name its type ([pulling](#pulling)) |
| `GET`, `HEAD` a blob, with `Range` | in | [redirected](#where-blobs-come-from) |
| `GET …/tags/list`, with `n` and `last` | in | `Link: </v2/…?last=…&n=…>; rel="next"`, relative (observed). In byte order [oci] |
| `POST …/blobs/uploads/`, then `PATCH`es and `PUT`, or one `PUT` | in | Chunks in order, else 416. `GET` for the offset, `DELETE` to cancel |
| `POST …/uploads/?digest=` with the bytes | later | 202, as [oci] asks of a registry without it: clients go on with a `PUT` |
| `POST …/uploads/?mount=&from=` | in | 201 if the caller can read `from` and it has the blob, else 202 |
| `PUT` a manifest by tag or digest | in | Docker's schema 2 and OCI's image manifests and indexes. What it names has to be there, which [oci] allows; the event couldn't name it otherwise. With `?tag=`: refused by name |
| `subject`, `GET …/referrers/{digest}` | as ghcr | 404 `MANIFEST_UNKNOWN` for a manifest that exists (observed), and no `OCI-Subject`: clients fall back to a `sha256-…` tag, which is a tag like any other |
| `DELETE` a tag, a manifest or a blob | refused | 405 `UNSUPPORTED` `The operation is unsupported.` (believed, [community]): deleting is REST's |
| `GET /v2/_catalog` | refused, as ghcr | Not in [oci]. A 401 `UNAUTHORIZED` with `/v2/`'s challenge: `authentication required` with no token, and `unauthenticated: User cannot be authenticated with the token provided.` with one to pull a public image (captured: `registries` 024, 025). No token has no [two headers](#captured) either. Any other token, and a `HEAD`, are refused by name ([K11](#open-questions)) |
| Digests but `sha256`, schema 1 manifests, foreign layers | refused by name |  |

- **Errors** are `{"errors":[{"code","message"}]}`, with no `detail` (observed). The four seen have `distribution/distribution`'s words, all but `invalid token`, so what wasn't seen takes that project's text for its code: `BLOB_UNKNOWN` `blob unknown to registry`, `DIGEST_INVALID` `provided digest did not match uploaded content`, and so on (believed).
- **What the twin declines** is a 501 in the same shape, with the code `UNSUPPORTED` and a message that says it is the twin.
- **Limits**: a layer over 10 GB and an upload over 10 minutes fail on GitHub [container], in words nobody documents: over 10 GB (10 × 2³⁰ bytes, as which GB isn't said) is refused by name, and the minutes aren't timed ([K12](#open-questions)).

### Pulling

Built (`container/pulls.go`). Each answer is for a viewer [who may pull](#signing-in).

| Request | Answer | Evidence |
| --- | --- | --- |
| A manifest that is there | 200, as pushed, with its media type; a `HEAD` has the same headers. `If-None-Match` with its `ETag` is a 304 | the 200 captured (`registries` 010, 015), with no `Accept-Ranges`; that a `Range` then gets all of it is believed; the `HEAD` observed; the 304 believed |
| One that isn't, by tag or digest | 404 `MANIFEST_UNKNOWN` `manifest unknown` | observed for a tag |
| One of OCI's types, that `Accept` doesn't name | 404 `MANIFEST_UNKNOWN`, `OCI index found, but Accept header does not support OCI indexes`, or `OCI manifest found, …OCI manifests`. The same with no `Accept`, with `*/*`, and with only other types. So `curl` has to name the type | captured, by tag for an index (`registries` 007 to 009) and by digest for a manifest (012 to 014), with Docker's manifest type as the other; for a `HEAD`, believed |
| One whose type `Accept` names among others | 200. `q` isn't weighed, as there is one form of each | believed |
| One for an `Accept` with any wildcard but `*/*` (`application/*`), or with what can't be read as a media type (its own with a broken parameter, too), and not its type; one of Docker's types, that `Accept` doesn't name, no `Accept` and `*/*` too | refused by name | [K10](#open-questions) |
| `GET` a blob | 307, no body, to a [ticket](#where-blobs-come-from)'s URL, which has `Range` and answers one it can't meet with a plain 416 | the 307 captured (`registries` 019), with `Content-Type: application/octet-stream`, of a config; any other blob's, and `Range`, believed |
| `HEAD` a blob | 200 with its length, digest and `ETag`, as `application/octet-stream`, which the redirect's bytes are too | captured for an image's config: `registries` 018, 021; the type of any other blob, a layer's too, is believed. Only the redirect's bytes have `Accept-Ranges` |
| A blob no image of this package names, though another's does | 404 `BLOB_UNKNOWN` | believed |
| A malformed digest | 400 `DIGEST_INVALID`; one that isn't `sha256` is refused by name | believed |
| `GET …/blobs/`, with no digest | 404 `404 page not found`, `text/plain; charset=utf-8`, whoever asks | observed; the charset, and that it asks for no token, are believed |
| The tags | `{"name","tags"}`, all of them if `n` isn't given (`registries` 005 has seven, too few to show a limit: [K25](#open-questions)). `last` needn't be a tag. `n=0` is an empty list with no `Link` [oci] | the `Link` observed |
| `n` below 0 or not a number | 400 `PAGINATION_NUMBER_INVALID` `invalid number of results requested` | believed |
| Referrers | 404 `MANIFEST_UNKNOWN`, whatever the digest | observed for a manifest that exists |
| Any of these, on a package the caller may make and that isn't there | The 404 of each; the tags' is `NAME_UNKNOWN` `repository name not known to registry` | believed |

- **What is sent is an open file**, found and opened while holding the twin and streamed without it. So a pull that has begun ends well, though the package is made private or its file is removed meanwhile; a request that comes after is refused.
- **What is deleted** answers as what isn't there: a version's manifest by digest or tag, and a blob only it named, their 404s; a package, as one that isn't there yet ([deleting](#deleting-and-restoring)).
- **A pull is no event** and isn't counted ([deleting](#deleting-and-restoring)).

### Pushing

Built: `container/uploads.go` has the blobs, `container/pushes.go` the manifest. A push is any number of blobs, then the manifest that names them, which is [the one event](#events). Each request asks again whether the caller may publish, and one that brings bytes asks again once they have come.

```mermaid
stateDiagram-v2
    [*] --> open: POST, 202
    open --> open: PATCH, 202 · GET, 204
    open --> [*]: DELETE, 204
    open --> unnamed: PUT ?digest=, 201
    [*] --> unnamed: POST ?mount=&from=, 201
    unnamed --> named: PUT a manifest, 201 (the event)
```

| Request | Answer | Evidence |
| --- | --- | --- |
| `POST …/blobs/uploads/` | 202, no body: `Location` is where the upload goes on, `Docker-Upload-UUID` its name, `Range` what has come (`0-0` for none) | [oci], [distribution] |
| A `PATCH` | 202 and the same headers. With a `Content-Range` (`8-12`, [oci]'s) that doesn't start at the offset, or can't be read, 416 `RANGE_INVALID` `invalid content range`; without one, the bytes are added | [oci]; the words [distribution] |
| A `GET` or `HEAD` of the upload | 204 and the same headers. It takes `push`, as the rest does | [oci]; the last believed |
| A `PUT` with `digest`, and the last bytes, all of them or none | 201: `Location` is the blob's, and `Docker-Content-Digest` | [oci] |
| The same, of other bytes than the digest's | 400 `DIGEST_INVALID`, and the upload is gone | [distribution] |
| With no digest, or a malformed one | The same 400, before the bytes are read, and the upload stays | [distribution] |
| A body that isn't as long as its `Content-Range` | 400 `SIZE_INVALID` `provided length did not match content length`. The upload stays if its `Content-Length` said so first, and is gone if not | [distribution]; the last (twin) |
| An upload that isn't there, has ended or is another package's | 404 `BLOB_UPLOAD_UNKNOWN` `blob upload unknown to registry` | [distribution] |
| A mount from a package the caller may pull, and signed in for, that has the blob | 201, as a `PUT`'s | [oci] |
| Any other mount | 202 and an upload, without saying why | [oci] |
| A manifest, by tag or digest | 201: `Location` by digest, and `Docker-Content-Digest` | [oci] |
| A manifest that names a blob its package doesn't have, or an index a manifest | 400 `MANIFEST_BLOB_UNKNOWN` `blob unknown to registry`, though another package has it | [distribution] |
| One that isn't what its `Content-Type` says, or gives something a size it doesn't have | 400 `MANIFEST_INVALID` `manifest invalid` | [distribution] |
| One under another digest than its own | 400 `DIGEST_INVALID` | [distribution] |
| One under what can't be a tag | 404 `404 page not found`, as [distribution]'s router has it | believed |
| `DELETE` a manifest, a tag or a blob | 405, to who may push | believed, [community] |

All of it is believed: nothing here was observed on ghcr.

- **Refused by name**: a manifest with no `Content-Type`, one over 4 MiB, a layer over 10 GB ([K12](#open-questions)), and what the [events](#events) refuse, such as a source label that can't be settled ([K1](#open-questions)).
- **An upload** is a file of the [blob store](#the-blob-store)'s and a session in memory, named from the seeded source. It ends with its `PUT`, a `DELETE` or the process. Bytes that were cut off are kept, for the client to ask the offset and go on. Requests at once on one upload take turns (twin).
- **A blob that no manifest names yet** is its package's: `HEAD` and `GET` have it there and nowhere else, and it can be mounted from there. It stays in the store if the manifest never comes, as [nothing deletes a blob](#the-blob-store).
- **A refused manifest is never stored.** One of 64 KiB or less is in its event. A longer one is held in memory while the event is checked, and stored as it is recorded (`Store.Offer`).

## The npm registry

A bearer token on each request (`_authToken`), no exchange. `npm login --auth-type=legacy` is documented [npm] and [later](#later).

| Operation |  |  |
| --- | --- | --- |
| `GET /@acme%2fweb`, full and abbreviated (`application/vnd.npm.install-v1+json`) | in, [built](#installing) | The packument, from [npm-registry]'s description. That GitHub serves the abbreviated form is [K13](#open-questions) |
| `GET` a tarball | in, [built](#installing) | At `/download/@acme/web/<version>/<sha>` (believed, with no source read: [K13](#open-questions)), which the packument names, redirected as a blob is |
| `PUT /@acme%2fweb` | in, [built](#publishing) | One version and its tarball, as base64 in the JSON [npm-cli]. Read as a stream: the tarball goes to the store as it is decoded, never held. Its `integrity` and `shasum` are checked |
| Publishing a version that exists | in, [built](#publishing) | 409, whose words are [K14](#open-questions) |
| `GET /-/package/…/dist-tags` | in, [built](#installing) | [npm-cli] |
| `PUT`, `DELETE /-/package/…/dist-tags/<tag>` | in, [built](#publishing) | [npm-cli]. A `GET` of one tag, which npm's client doesn't send, is refused by name |
| `GET /-/ping` | in, built | 200, empty (observed) |
| `GET /-/whoami`, `GET /-/package/…/visibility` | later |  |
| `npm unpublish` (a `PUT` or `DELETE` with `-rev`), `npm deprecate` (a `PUT` of the packument) | refused by name | [K15](#open-questions): REST deletes |
| `GET /-/v1/search`, one version (`GET /@acme%2fweb/1.0.0`), audit, provenance, staged publishes, `POST` | refused by name |  |
| A name with no scope, or with capitals; a tarball of 256 MB or more | refused, [built](#publishing) | documented [npm]; the words are [K14](#open-questions) |

### npm's model

Built (`pkgdomain/npm.go`, `events_npm.go`, `pkgproj/apply_npm.go`). The grammars and the reading of a manifest are npm's, and are in [`internal/npmdoc`](npm.md#npms-documents); what GitHub refuses of them, and its words, are in `pkgdomain`.

| Rule | Evidence |
| --- | --- |
| **A name** is `@scope/name`: the scope is the owner, and must exist. Lowercase | [npm] |
| The rest of its grammar: 214 characters at most, of `a-z`, `0-9`, `-`, `_` and `.`, with no leading period (npm's docs allow one after a scope, its client doesn't) | [npm-name]; that GitHub checks it is believed |
| **A version** is a semantic version of 256 characters at most, with no `v`. Build metadata is [K37](#open-questions): npm's client takes it off first | [semver], [npm-cli]; believed |
| A version that is there is refused (`ErrExists`) | the 409 is [K14](#open-questions) |
| One that was there and is **deleted**, by itself or with its package, is [K35](#open-questions). A new package may take a deleted one's name, with versions that one never had | [delete] for the name |
| **The manifest** has the `name` and `version` it is published as, and a `dist` with the `shasum` (SHA-1) and `integrity` (one SHA-512) that npm's client always sends. Other hashes, or none, are K37 | [npm-cli], [npm-registry] |
| **The tarball** is under 256 MB (2²⁸ bytes, believed), and is the one `dist` names. An event checks the bytes it has in it; a larger one's are checked as they arrive, by the reader below, and not again at a load | the size [npm] |
| **A publish's tags** are those asked for, or `latest` if none is | [npm-dist-tag] |
| `latest` is on the first version too, whatever tag that asks for, as every package has it. Later it moves only when asked | [npm-registry]; that GitHub's does is believed |
| So `latest` can't be removed, nor its version deleted: [K36](#open-questions) |  |
| **A dist-tag** is of URL-safe characters, and nothing that reads as a range of versions (`1.x`, `v1.4`) | [npm-dist-tag], [npm-cli]; that GitHub checks it is believed |
| **`repository`** links as a container's label [does](#the-model), until the package was linked once. It is an address on `github.com` in any form npm takes: `https`, `git+https`, `ssh`, `git`, `git@github.com:`, or the short `owner/name`. Anything else links nothing | [npm] for the link; the forms [npm-package-json] |
| `description` and `license` are the version's, if they are strings; else K37 | believed |

A publish moves the package's and the version's `updated_at`. So does a tag that moves, and one that is removed the package's alone (believed). One set where it is does neither (K6).

**To read**, `Reader.Packument(ctx, viewer, name)` is the package, its tags and every version, oldest first: its manifest, tarball, publisher and time. The full and the abbreviated packument are both made from that. A manifest's `dist.tarball` is what the client made up, so what is served has to say its own. `Version.NPM` has the tarball too, without the manifest.

**The body of a publish**, `npm.ReadPublish(body, store, name)` (`registry/npm/body.go`), is one JSON document with the tarball in it as base64. The reader (`npmdoc.Read`) finds that by the document's structure, wherever it is, and decodes it into the [blob store](#the-blob-store) as it comes. The rest is held, up to a little over 4 MiB (twin). `ReadPublish` checks both hashes and that the package is the one named, and gives the event to append. Without the tarball (`deprecate`, `unpublish`: K15), or with two attachments (provenance) or two versions, it is refused by name. A body that is refused leaves nothing in the store.

### Installing

Built (`registry/npm/installs.go`, `packument.go`, from the pieces of [`internal/npmdoc`](npm.md#npms-documents)). The bearer of each request is the GitHub token itself, looked up again each time, and access is [the one answer](#access-in-code)'s. A name's slash comes as `%2f` from npm's client; the twin takes it as it is too.

| Caller | Answer, on a package, its tags or a tarball | Evidence |
| --- | --- | --- |
| No token, for what doesn't exist | 404 `{"error":"npm package \"nothing-here\" does not exist under owner \"github\""}`, as `text/plain; charset=utf-8` | captured, with another name: `registries` 039 |
| Anybody, for what they can't read, or was deleted | The same 404 | believed |
| No token, for a public package | 401 `{"error":"authentication token not provided"}`, `text/plain; charset=utf-8`, whichever packument is asked for, and to a `HEAD`. So a public package is told from one that isn't there, and npm's own source, which says GitHub always answers 404 [npm-cli], doesn't hold here | captured for a packument: `registries` 031 to 033; believed for its tarball and dist-tags, as installing takes a token [npm] |
| A token nobody issued, or that was revoked or has expired, for a public package | 401 `{"error":"unauthenticated: User cannot be authenticated with the token provided."}`, `text/plain; charset=utf-8` | captured for a packument and a token nobody issued: `registries` 035 to 037; the rest believed |
| The same, for a package that is private or isn't there | refused by name, alike to the byte, so a bad token learns nothing | [K16](#open-questions) |
| `Basic`, which npm's client sends for `_auth`, or for `username` and `_password` | refused by name. GitHub's guide has `_authToken` alone [npm] | [K38](#open-questions) |
| A token without `read:packages`, or an App's without `packages` | 403 `Permission permission_denied: The token provided does not match expected scopes.`, whatever the package | the words are remembered, with no source read ([K14](#open-questions)) |
| An App's, for a package linked to nothing or that doesn't inherit | refused by name | [K5](#open-questions) |
| One who [can](#who-may-do-what) | 200, and a tarball's redirect | documented |

**The packument** has every version in the order they were published, each with its manifest as it was sent, but for `dist.tarball`, which is the twin's own. All of it is from [npm-registry], so believed ([K13](#open-questions)):

| Form | For an `Accept` | Has |
| --- | --- | --- |
| Full, `application/json` | anything else: `npm view` sends `application/json` | `_id`, `name`, `dist-tags`, `versions`, `time` (`created`, `modified` and each version's), and `description`, `license`, `readme` and the like from the manifest of `latest` |
| Abbreviated, `application/vnd.npm.install-v1+json` | that names it and doesn't weigh it below `application/json`, as `npm install`'s | `name`, `modified`, `dist-tags`, `versions` with only what an install needs, and `hasInstallScript` where there is a `preinstall`, `install` or `postinstall` |

- **Left out**: `_rev`, `users`, `maintainers`, and any `ETag`, so a read is never a 304. `Vary: Accept` is the twin's own, as npm keeps answers by their URL.
- **A tarball** is at `/download/@acme/web/<version>/<shasum>`, the SHA-1. It is a `307` to a [ticket](#where-blobs-come-from)'s URL, as a container's blob is (believed), which streams the open file as `application/octet-stream`, `Range` included. No page of GitHub's or npm's docs says that it redirects. Another version or hash is a 404 in the twin's words.
- **A name** with a capital is no package's, so a 404, but a scope's case is ignored, as an owner's is. One with no scope is refused by name (K14).
- **npm tries a 5xx again**, the twin's 501 included: with its defaults it waits over a minute before it says so. `--fetch-retries=0` says it at once. An answer that is cut off, a tarball or a packument, it doesn't ask for again: it fails with `ECONNRESET`. A publish that is cut off on its way it sends again.

### Publishing

Built (`registry/npm/publishes.go`). Each write lets its caller in by [the one answer](#access-in-code) for `Publish` before it reads the body, reads that without the twin, and asks again as it appends its [one event](#events). npm's client reads the packument, or the dist-tags, first.

| Request | Answer | Evidence |
| --- | --- | --- |
| `PUT /@acme%2fweb` of one version | 201 `{"ok":true}` | [K40](#open-questions) |
| `PUT …/dist-tags/<tag>`, whose body is the version as a JSON string, and `DELETE` | 200 `{"ok":true}`. A tag set where it is, too | the requests [npm-cli]; the answer K40 |
| Of a version that exists | 409 `Cannot publish over existing version` | remembered, with no source read ([K14](#open-questions)) |
| A name with a capital, or that no package may have; one with no scope | 400, to a token that may publish anything. For the second: `GitHub Packages only supports scoped npm packages` | the rules [npm], and its sentence; that they are the answer is believed (K14) |
| A tarball of 256 MB or more | 413, before the rest is read | the limit [npm]; the rest (twin) (K14) |
| A body that isn't a publish of the package, or was cut; other bytes than its hashes; what can't be a version or a tag | 400, with the reason | (twin) (K14) |
| A tag for a version that isn't there, or a `DELETE` of a tag that isn't | 404, naming it | (twin) (K14) |
| A tag of a package that isn't there | The 404 of [installing](#installing) | believed |

| Caller | Answer to any of them | Evidence |
| --- | --- | --- |
| No token | 401 `authentication token not provided` | "You need an access token to publish" [npm]; the words are remembered, with no source read (K14), and are what a read gets (captured: `registries` 031) |
| A token without `write:packages`, or an App's without `packages: write` | 403 `Permission permission_denied: The token provided does not match expected scopes.` | remembered (K14) |
| Who can read the package, and no more | 403 `Permission permission_denied: write_package` | remembered (K14) |
| Who can't read it, or may not make it | The 404 of [installing](#installing) | believed |
| A token nobody issued or that has ended, whatever the package, or `Basic`; an App's, for a new package or one that doesn't inherit | refused by name | [K16](#open-questions), [K38](#open-questions); [K5](#open-questions) |

- **`access`** in the body (`npm publish --access`, `publishConfig`) is refused by name where it isn't what the package is, a new one being private: [K39](#open-questions). npm sends `null` unless it is told.
- **A refused publish** appends nothing. Its tarball isn't stored either, unless it was sound and the log's rules or the last look at the caller refused it: a version that exists, `access`, or an open question. Then it stays in the [store](#the-blob-store), and no package names it.
- **`npm deprecate`** sends the whole packument back, with no tarball. **`npm unpublish`** sends it to `/-rev/<rev>` without the version, then a `DELETE` of the tarball, or a `DELETE` of the package [npm-cli]. GitHub's guides mention neither, and tell of deleting on the web, over REST and by GraphQL alone [npm], [delete]: refused by name ([K15](#open-questions)).

## Webhooks

Built (`webhook/family_registry_package.go` and `family_package.go`, `rest/payload_registry_package.go`, and `payload_npm_metadata.go` for npm's part).

GitHub has two events with one meaning, each `published` or `updated`. `package` is for repository and organisation hooks. **`registry_package` is the one an App gets**, with `packages: read` [webhooks]. `registry_package` goes to those hooks too. The twin sends both, for the same causes and with the same values ([W204](webhooks.md#open-questions)); a hook subscribed to `*` gets each.

| Cause | Delivery | Evidence |
| --- | --- | --- |
| A push that makes a version: the package's first, a later one, each platform's manifest and then the index, or one that was deleted | `published` | "A package was published to a registry" [webhooks]; that each version is one is believed |
| An npm publish, whichever tags it asks for | `published` | as above |
| An npm dist-tag set or removed by itself | none: [webhooks] doesn't mention tags, and gives `updated` no cause | [K17](#open-questions) |
| A container's tag put on a version that was there already, new or moved | `withheld`, with no action: `updated` is "a package that was previously published to a registry was updated" [webhooks], and nothing says what does that | [K17](#open-questions) |
| The same manifest again, under a tag it has or none | `withheld`, with no action | [K6](#open-questions) |
| A deletion, a restore, a setting | none: there is no action for it | [webhooks] |

**Who is told**: each App [subscribed to it, with the permission](webhooks.md#who-gets-a-delivery), on an installation that covers the package's linked repository (believed: the permission is a repository's [webhooks]). It has to be able to read the package too. A repository's or an organisation's own webhook is read for as the owner ([W90](webhooks.md#open-questions)), so it is sent the second row below:

| Package | Told |
| --- | --- |
| Inherits its repository's access, or is public | yes (believed) |
| Is linked, private or internal, and doesn't inherit | `withheld` ([K5](#open-questions)) |
| Is linked to nothing | `withheld`, to every such App on the organisation, whichever repositories it covers ([K17](#open-questions)) |

**The payload**, under `registry_package` or `package`, is the schema's [spec]. Every value is believed. For either kind:

- **As REST has them**: the package's `id`, `name`, `html_url`, `owner` and times; the version's `id`, `html_url`, times and, if it was published with one, `description`. `version` and `name` are both the digest, or npm's version.
- `namespace` is the owner's login, as [container] and [npm] call it. `author` is who published the version.

**A container's** has more, from the one published [sample], of an image: somebody else's, and weaker evidence than GitHub's docs.

- `container_metadata.tag` is the tag pushed and the digest. A push by digest has the `name` `""` there.
- `package_url` is the image, `ghcr.io/acme/api/web:1.0`, and ends at the colon with no tag [sample]. `installation_command` is `docker pull` of it, as [container] tells people to.
- `registry`, whole, `summary`, which is the `description`, and an empty `manifest`, `metadata` and `package_files` [sample].
- `container_metadata.manifest`, of an image: `digest`, `media_type`, `uri`, `size`, `config` and every one of the `layers`. `labels`, if it has any: `all_labels`, and those of `description`, `source`, `image_url` and `licenses` the image has [sample].

**An npm version's** has:

- `npm_metadata`: what the published manifest says, by the schema's names (`devDependencies` is `dev_dependencies`, `_npmVersion` is `npm_version`). Each member is as it was sent. One that the manifest lacks, or has in a shape the schema doesn't, is left out: npm sends people as objects in `contributors` and `maintainers`, and `man` as an array, where `registry_package`'s schema has strings and an object ([K34](#open-questions)). `package`'s schema has other shapes for some: people are objects in `contributors` and `maintainers`, and `author`, `bugs`, `repository`, `directories` and `dist` are objects alone, so a `repository` sent as a string is left out there. So is one the schema has no name for, such as `type`, `exports` or `publishConfig`. `dist.tarball` is the client's invention, so it is the registry's [address](#installing), at `https://npm.pkg.github.com`.
- `installation_command`: `npm install @acme/web@1.0.0` [npm-install].

**Left out, not guessed** ([K34](#open-questions)): `package_type`, `ecosystem`, the package's own `description`, the version's `body` and `body_html`; an index's `labels` and `manifest`; npm's `registry`, `package_url`, `summary`, `manifest`, `metadata` and `package_files`, and in `npm_metadata` what no manifest says. What belongs to a release or to another registry is left out too. [`omitted.txt`](../internal/webhook/webhooktest/omitted.txt) has the reason for each.

## Faults and the clock

Built, for both origins (`registry/faults.go`, called by `Origin.Front`). A [fault rule](faults.md#registries) with `registry` (`container` or `npm`) matches that registry's requests and no others: `too_many_requests`, `bad_gateway`, `service_unavailable` and `cut_off`. Their shapes are there, and what is known of GitHub's is [K18](#open-questions). A rule can fail the third layer of a pull, as `/_blobs/**` is a path like any other.

`cut_off` fails the handler's read of the body, or its write of the answer, as a network that failed would. So what an upload keeps is as [pushing](#pushing) has it, and a registry's handlers know nothing of faults.

**The clock** decides what a credential may do now, the restore window and every timestamp. It doesn't end an upload, a ticket or a registry token.

## Libraries

Read at the versions named, on 2026-12-23. All are pure Go. The lint's bans are on this module's code, so a dependency that reads a wall clock isn't caught by it, only by reading.

| Library | Use | Why |
| --- | --- | --- |
| `opencontainers/go-digest` v1.0.0 | **Whole** | Parses and checks digests, and hashes a stream. No dependencies, no clock, no random source |
| `opencontainers/image-spec` v1.1.1 | **Parts**: `specs-go/v1` | The manifest, index, config and descriptor types, media types and annotation keys. Its one dependency is go-digest. Docker's media types are constants of the twin's own |
| `google/go-containerregistry` v0.22.1 | **Tests only**: `remote`, `name`, `v1` | A real client in process, which signs in, uploads in parallel, mounts and checks every digest: the twin's first oracle, and there on a machine with no `docker`. `remote` brings eight more modules (docker/cli and logrus among them), so a `depguard` rule (`registry-client`) keeps it out of code that isn't a test's. It signs in and pulls. Its `validate` reads a layer only as gzip, so the story's plain tars are checked against their digests and diff IDs instead |
| its `pkg/registry` | **Not at all** | It is a test double. Uploads are a `map[string][]byte`, held whole in memory; upload names come from the global `math/rand`; manifests and tags are in a map with no interface to replace; it has no auth, and its errors are its own words from an unexported type. Only blobs can be plugged in, and its disk store hashes the whole file for each `HEAD` |
| `distribution/distribution` v3.1.5 | **Not at all**, but its [error words](#protocol) | It streams, and speaks nearly as ghcr does. But its handlers build 36 modules, itself included, into the binary (Redis's, Prometheus's and OpenTelemetry's among them); it keeps tags, manifests and uploads as files through a storage driver, so every push would be state beside the log, to be turned back into events; it dates and names uploads from the wall clock and random UUIDs; and `NewApp` takes a configuration and panics on it. What would be left to use is its routing |

So the server is the twin's own, over `net/http`: about ten routes, on types and digests it doesn't write itself. The hard parts (streaming, access, the log) are those no library has.

npm has no Go library worth using. Its server is four JSON shapes. Its versions need only their grammar checked, which is node-semver's as a regular expression: `golang.org/x/mod/semver` wants a `v` in front, and nothing here compares two.

## Seeding

The [story builder](base-world.md#the-story-builder) pushes container images. Each step is one event.

```go
web := w.Repo("acme/api").Package("web").By("alice") // acme/api/web, labelled with its source, acme/api
amd := web.Image("", story.File("bin/web", "for amd64"))
arm := web.Image("", story.File("bin/web", "for arm64"), story.Platform("linux/arm64"))
all := web.Index("1.0", amd, arm)
web.Tag("latest", all) // the same manifest again, under another tag
```

| Step | Does |
| --- | --- |
| `w.Package("acme/web")` | Names any package. It is linked to nothing unless `.Source("acme/api")` labels its images |
| `.Image(tag, parts…)` | Builds an image and pushes it, by its digest if the tag is `""`. The parts are `File` (each a layer of its own), `Label` and `Platform` (`linux/amd64` if not said) |
| `.Index(tag, images…)` | Pushes an index of images the package has |
| `.Tag(tag, image)` | Tags one it has, moving the tag if it is on another version |
| `.Public()`, `.Internal()`, `.Private()` | Changes its visibility |
| `.Grant("dana", "read")`, `.GrantTeam("engineering", "write")`, `.Revoke`, `.RevokeTeam` | Gives a person or a team a role, or takes it away |
| `.Delete()`, `.Restore()`, `.DeleteVersion(image)`, `.RestoreVersion(image)` | Deletes the package or an image, or brings it back within 30 days |
| `.Downloads(image, 5001)` | Says how often an image was downloaded, as the harness |
| `.Inherit(false)` | Turns inheriting from its repository off or on |
| `w.Org(…).PackageSettings(…)` | Changes the organisation's settings for its packages |

- **The same parts always have the same digest**, whenever they are pushed: every date in an image is the Unix epoch, and layers are uncompressed tars, as Go's gzip output may change between versions and a digest with it. Tests hold some digests as literals.
- **A blob has to fit in its event**: a file and its tar's headers, in 64 KiB. A larger one fails the story, as the builder has no store.
- The images are made by `pkgimage`, with `image-spec`'s types and `encoding/json`, not go-containerregistry's `mutate`, so the twin and its builder never need that module.

npm packages are the same, with the steps of the settings above:

```go
web := w.Repo("acme/api").NPM("web").By("alice") // @acme/web, whose repository is acme/api
web.Publish("1.0.0", story.NPMField("main", "index.js"), story.NPMFile("index.js", "module.exports = 1\n"))
web.Publish("2.0.0-rc.1", story.NPMTag("next"))
web.Tag("stable", "1.0.0").Untag("next")
```

`w.NPM("@acme/web")` names any, and `.Source("acme/api")` its repository. `DeleteVersion`, `RestoreVersion` and `Downloads` take the version's number. `npmpack` makes the tarballs, and `pkgnpm` the events: `package.json` first, every file dated as `npm pack` does, in a gzip of stored blocks that it writes itself, for the reason layers aren't compressed. `tar` and npm unpack them.

The [`packages` story](base-world.md#packages) has a package of each kind.

## Evidence

- **Offline**: go-containerregistry's client in every run; `npm` itself, [pinned](tools-and-shipping.md#after-nix-flake-update), and `docker` as oracles, skipped where missing. A size test streams 1 GB with the memory in use bounded, and 10 GB on request.
- **Public probes** need no credential and no state: [what was captured](#captured), by [`registries.sh`](raw-captures.md#scenarios). They show only what such a caller sees, and aren't replayed.
- **Private captures** wait for Jack: tokens with `read:`, `write:` and `delete:packages`, and an App with `packages`. Every other question.
- **How a capture is replayed**: [a registry's exchanges](fidelity.md#a-registrys-exchanges).

### Captured

`captures/20261225T053648Z-registries`: `ghcr.io/homebrew/core/hello` and npm's `@github/mini-throttle`, which GitHub lists as public, with no credential or one that nobody issued. A rule cites its files by number. Beyond the rules:

- **The two headers** that a repository's 401 and the bad bearer's 403 [lack](#observed), the catalog's 401 lacks with no token (024) and has with one (025).
- **Errors, the tags and `/token`'s answer** are a byte longer than their JSON (`Content-Length`). The files have them parsed, so that the byte is a newline is believed, and the twin sends one. `/v2/`'s 200 and `404 page not found` weren't captured, and have none.
- **Not seen**: a packument, so nothing of its form, nor a tarball; an expired token or URL; any type of Docker's.

### Observed

2026-12-23, `curl` with no credential, against `ghcr.io/homebrew/core/hello` and `npm.pkg.github.com`. The answers are quoted where a rule uses them. Also:

- Every answer has `Server: github.com`, `X-GitHub-Request-Id` and `X-GitHub-Edge-Region`. ghcr's have `Docker-Distribution-Api-Version: registry/2.0` and `Strict-Transport-Security` too, but not a repository's 401, nor the bad bearer's 403.
- A tag that doesn't exist: 404 `MANIFEST_UNKNOWN` `manifest unknown`.
- A path with no digest after `blobs/`: 404 `404 page not found`, as `text/plain`.

## Open questions

|  | Question | Until then |
| --- | --- | --- |
| K1 | A source label or `repository` field, or a link in settings, that names another owner's repository, or one the actor can't write to | refused by name |
| K2 | What REST's `visibility` says of an `internal` package | refused by name |
| K3 | Deleting the only version, or the last tagged one: allowed or not, and in what words. [delete] says only that a package with no versions "will no longer show" | refused by name |
| K4 | Does the first publisher keep admin when the package inherits? | yes |
| K5 | An installation's token on a package linked to nothing or that doesn't inherit, and publishing a new one; whether its App hears of a push to one that is linked and doesn't inherit | refused by name; `withheld` |
| K6 | Does publishing the same thing again move `updated_at`, or send anything? | it doesn't move; `withheld` |
| K7 | **Settled** ([blobs](#where-blobs-come-from)): 307, and `HEAD` answers itself. Left: whether its URL always lasts about as long, and what an expired one gets | the twin's has no end |
| K8 | `/token`'s words for a bad credential, a missing scope and a role too low, and whether it gives a token for less than was asked instead; its answer to a `POST`, and to the action `delete` | `DENIED`, the usual words; 405; `delete` is refused by name |
| K9 | How long a registry token lasts, which its answer doesn't say and is at least 332 s for an anonymous one (`registries` 045), and what an expired one gets | as long as its credential, then `invalid token` |
| K10 | **Settled** for OCI's types ([pulling](#pulling)): a 404, for `*/*` and no `Accept` too. Left: a manifest of Docker's types without its type in `Accept`; `application/*`, any other wildcard but `*/*`, and an `Accept` that can't be read; the right type among others, or with a `q` of 0; and a `HEAD` | the first two are refused by name; its type is enough, whatever its `q`; as a `GET` |
| K11 | **Settled** with no token and with one to pull ([protocol](#protocol)): a 401. Left: any other token, such as a person's, one asked for with the scope `registry:catalog:*`, or one nobody issued; and a `HEAD` | refused by name |
| K12 | A layer too large, an upload too slow | refused by name; not timed |
| K13 | npm's packument, not seen yet: the one public package asked for refused it with no token and with one nobody issued (`registries` 031 to 037). Whether GitHub has the abbreviated one, `_rev`, ETags, its times' format and what it adds to a version; a tarball's path and its redirect's status | [npm-registry]'s two forms, by `Accept`; no `_rev`, no ETag, nothing added; [the path and the 307](#installing) |
| K14 | npm's words for an existing version, a bad name, a tarball too large or that isn't there, and no permission | the status [npm-registry] or HTTP gives, with a message that is the twin's; a missing scope's is [remembered](#installing); a missing token's, a role too low's and an existing version's [too](#publishing); a read of a name with no scope is refused by name |
| K15 | `npm unpublish` and `npm deprecate`, which GitHub's guides don't mention | refused by name |
| K16 | **Settled** for a public package's packument ([installing](#installing)): a 401 with no token, and one in other words with a token nobody issued. Left: a revoked or expired token; a tarball and dist-tags; no token for a private package; a bad one for a package that isn't there or that is private; and a write with a bad one | as one nobody issued; as the packument; as one that isn't there; the last two are refused by name |
| K17 | What sends `updated`, and whether an npm dist-tag set or removed does; what a tag put on a version that was there sends; who hears of a package linked to nothing | `withheld`; nothing for a dist-tag |
| K18 | A registry's 429, 502 and 503: the body and its type, whether a 429 has `Retry-After`, and whether they have the constant headers | [distribution]'s words, as JSON; no body for the other two; it has; they do |
| K19 | What REST answers when a restore's name is taken, 30 days have passed, what is to be restored isn't deleted, or 5,000 downloads forbid a delete | refused by name |
| K20 | A user's package: may an outside collaborator of an organisation publish there? | refused, `DENIED` |
| K21 | A member's first publish where the organisation lets members publish public or internal packages and not private ones, which every package is at first | refused by name |
| K22 | Making a package a visibility its organisation's members may not publish, by an administrator who isn't an owner | refused by name |
| K23 | Does deleting an organisation's package take owning the organisation? [spec] says so beside the package's admin, and [delete] asks for the package's alone | the package's admin |
| K24 | Do a grant and a first publisher's admin come back with somebody who left the organisation and joined again? | yes |
| K25 | Seven tags came whole (`registries` 005). How many tags a list gives with no `n`, and the most `n` may ask for | all of them; no most |
| K26 | REST's words for a missing scope, for a role too low, and for a package or a version that isn't there | the words [above](#over-rest) |
| K27 | An organisation's login under `/users/{username}/packages` | 404 |
| K28 | Whether a user's list of versions takes `page`, `per_page` and `state` | as the other two do |
| K29 | What REST shows of a linked repository the viewer can't read | left out |
| K30 | A list of packages with no `package_type`, and a `package_type`, `visibility` or `state` the description doesn't have | refused by name |
| K31 | Which package a restore by name brings back when several deleted ones had it, and what the operation's `token` parameter ("package token" [spec]) is | refused by name |
| K32 | Restoring a version whose tag is on another one now: refused, restored without it, or the tag moved back | refused by name |
| K33 | Whether somebody who isn't an administrator of a package may list its deleted versions, and what a deleted version's own URL answers | refused by name |
| K34 | What fills `registry_package`'s members that nothing describes. `package_type` and `ecosystem`: the [sample] has `npm` and `docker`, of an image, in a package that is another payload's. `body`; an index's `labels` and `manifest`; `labels.revision`, which the sample has empty beside a label that isn't; for npm, `registry`, `package_url`, `summary`, `metadata`, `package_files`, and `npm_metadata`'s `npm_user`, `commit_oid`, people and `man`. What `description` is for a version without one. Where the sample isn't followed: its `namespace` is `owner/name`, its version has no `author`, its version's times are `0001-01-01T00:00:00Z`, and an owner's capitals stay in `package_url` | [left out](#webhooks); the twin's own for the last four |
| K35 | Publishing an npm version that was deleted, by itself or with its package. npm's own registry never takes a version twice [npm-unpublish]; GitHub's guide [delete] has a restore need the version "not reused", as if it could be | refused by name |
| K36 | npm's `latest` when its version is deleted over REST, or the tag is removed. npm's client moves it to the highest version left as it unpublishes [npm-cli] | refused by name |
| K37 | A publish npm's client doesn't send, or that nothing documents: build metadata in a version, a `dist` without both hashes or with others, a `description`, `license` or `repository` of another shape | refused by name |
| K38 | Whether npm's registry takes a GitHub token as `Basic`, which npm sends for `_auth`, or for `username` and `_password` | refused by name |
| K39 | What `npm publish --access public`, or `restricted`, does to a package that isn't so | refused by name |
| K40 | What a publish and a dist-tag's change answer when they are done: the status and the body, which npm's client doesn't read | 201 for a version, 200 for a tag, `{"ok":true}` |
| K41 | An npm package's `html_url`, and its versions': [spec]'s examples, of 2019, have the repository's page (`/octo-org/hello-world-npm/packages/43752?version=1.0.4`), from when npm's packages were a repository's | as a container's: `/orgs/acme/packages/npm/package/web`, `/orgs/acme/packages/npm/web/<id>` |

## Later

| What | Why |
| --- | --- |
| Maven, Gradle | Repository-scoped, so another permission model |
| NuGet, RubyGems | Protocols of their own (an XML and JSON feed, Ruby's marshalled indexes), on the same model |
| `docker.pkg.github.com` | Replaced by the container registry, with its three `docker/conflicts` operations |
| GraphQL's package objects | Its `PackageType` has every real type deprecated, and "You cannot use the GitHub Packages GraphQL API with registries that support granular permissions" [intro] |
| A package's list of the repositories whose workflows may use it | For [a job's token](#who-may-do-what) of a repository that the package isn't linked to |
| `npm login`, `whoami` | A token in `.npmrc` is the usual way in, and what CI does |

## Sources

All read 2026-12-23, and for [npm's model](#npms-model) the day after: [npm-cli], [npm-name] and [semver] there as the code in npm 11.19.1. The names in brackets above are links to them. [spec] is the pinned REST descriptions, which are alike in both versions for these operations. [community] is what users report, not GitHub, and the weakest source here.

[permissions]: https://docs.github.com/en/packages/learn-github-packages/about-permissions-for-github-packages
[access]: https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility
[connect]: https://docs.github.com/en/packages/learn-github-packages/connecting-a-repository-to-a-package
[delete]: https://docs.github.com/en/packages/learn-github-packages/deleting-and-restoring-a-package
[intro]: https://docs.github.com/en/packages/learn-github-packages/introduction-to-github-packages
[container]: https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry
[npm]: https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-npm-registry
[webhooks]: https://docs.github.com/en/webhooks/webhook-events-and-payloads
[runners]: https://docs.github.com/en/actions/reference/runners/self-hosted-runners
[spec]: ../specs/github/pins.env
[oci]: https://github.com/opencontainers/distribution-spec/blob/main/spec.md
[actions-packages]: https://docs.github.com/en/packages/managing-github-packages-using-github-actions-workflows/publishing-and-installing-a-package-with-github-actions
[token-spec]: https://github.com/distribution/distribution/blob/main/docs/content/spec/auth/token.md
[distribution]: https://github.com/distribution/distribution/blob/v3.1.5/registry/api/errcode/register.go
[ggcr]: https://github.com/google/go-containerregistry/blob/v0.22.1/pkg/name/registry.go
[docker]: https://docs.docker.com/reference/cli/dockerd/
[containerd]: https://github.com/containerd/containerd/blob/main/docs/hosts.md
[npm-registry]: https://github.com/npm/registry/blob/main/docs/responses/package-metadata.md
[npm-cli]: https://github.com/npm/cli/tree/latest/workspaces/libnpmpublish/lib
[npm-name]: https://github.com/npm/validate-npm-package-name#naming-rules
[npm-install]: https://docs.npmjs.com/cli/v11/commands/npm-install
[npm-dist-tag]: https://docs.npmjs.com/cli/v11/commands/npm-dist-tag
[npm-unpublish]: https://docs.npmjs.com/policies/unpublish
[npm-package-json]: https://docs.npmjs.com/cli/v11/configuring-npm/package-json#repository
[semver]: https://github.com/npm/node-semver#versions
[sample]: https://github.com/octokit/webhooks/blob/main/payload-examples/api.github.com/registry_package/published.docker.payload.json
[community]: https://github.com/orgs/community/discussions/26267
