# GitHub releases domain

> What the twin models of a repository's releases (milestone 10): the release and its tag, drafts, prereleases and the latest release, its assets and their downloads, the causes as events and who may cause them, what REST and GraphQL serve and refuse, and the open questions. It builds on the [git domain](domain-git.md), whose refs a release's tag is one of.

## How to read this

**Nothing here is captured.** No recording has a release, and none could be made while this was built. Every rule is **believed**, and says what it rests on ([the labels](labels.md)):

- **D**: GitHub's pinned descriptions in `specs/github/`, the operations' own words included.
- **P**: a page of GitHub's documentation, read on 2026-12-27 ([sources](#sources)).
- **C**: the source of GitHub's own CLI, `gh`, which shows what a client sends and expects. It supports a rule and never proves it.
- **O**: observed, by anyone, on the releases of public repositories ([sources](#sources)). It supports a rule too, and is no recording.
- **believed**: inferred, or remembered of GitHub, with nothing read that says so.
- **(twin)**: the twin's own choice.

Where no page says what GitHub answers, the twin [refuses by name](#refused), and an open question says what a capture would settle. The scope, operation by operation, is [milestone 10](milestones-scope.md#milestone-10-releases).

## The model

```mermaid
erDiagram
    REPOSITORY ||--o{ RELEASE : has
    RELEASE }o--o| TAG : "is of, once published"
    TAG }o--|| COMMIT : names
    RELEASE }o--|| ACCOUNT : "author"
    REPOSITORY |o--o| RELEASE : "latest"
    RELEASE ||--o{ ASSET : "has, each name once"
    ASSET }o--|| BLOB : "its bytes, by digest"
```

A **release** is a title and notes for a tag of a repository. It is a **draft**, which only people with push access see and which has no tag yet, or **published**, which everyone who can read the repository sees. A published release may be a **prerelease**. One published release that is no prerelease is the repository's **latest**.

| Field | What it is | How sure |
| --- | --- | --- |
| `id` | The sequence of its `release_created` | [as every ID](event-log.md#identifiers) |
| `node_id` | `RE_` and `[0, repository, id]` | O: `RE_kwDODKw3uc4c8DEt` is a release of `cli/cli`, and an asset's is `RA_kwDO…` (RL1) |
| `tag_name` | As given. A tag of the repository once the release is published | D |
| `target_commitish` | As given, or the default branch's name as it was when none was given. It is kept when the tag was there and it wasn't used | D: "Unused if the Git tag already exists. Default: the repository's default branch"; that the default is stored by name, believed |
| `name`, `body` | As given, `null` when not | D (both nullable) |
| `draft`, `prerelease` | As given, `false` when not | D |
| `author` | Who made it, a draft's too once somebody else publishes it | believed |
| `created_at` | The committer date of the commit it is of | O: before `published_at` on every release seen, by minutes to days. D: "The `created_at` attribute is the date of the commit used for the release, and not the date when the release was drafted or published" |
| `published_at` | When it was published, `null` for a draft | D, P: "A tag date may be different than a release date" |
| `updated_at` | When it was last written: made, edited or published | believed (RL4) |
| `html_url` | `https://github.com/{owner}/{repo}/releases/tag/{tag_name}`; a draft's ends in `untagged-` and twenty hex digits | believed: remembered of GitHub. The digits are the twin's, of the ID |
| `tarball_url`, `zipball_url` | The archive operations of its tag, in the twin; `null` for a draft | D (nullable); that a draft's are null, believed |
| `upload_url` | Its assets' address in the twin, with GitHub's template `{?name,label}` | D; [where uploads go](#urls) is the twin's |
| `assets` | [Its assets](#assets), all of them, in the order they were uploaded | D; the order, believed |

`immutable` is `false` of every release: a release is immutable only where the repository's setting is on, and the twin has no way to turn it on ([its operations are refused](#refused)). `body_html`, `body_text`, `mentions_count` and `discussion_url` aren't modelled, and are left out. `reactions` is there once somebody [reacted](#reactions).

**The commit a release is of** (`prdomain.ReleaseCommit`) is the one its tag names, an annotated tag followed to its commit, once the repository has the tag. Until then it is the one its `target_commitish` names: a branch's tip or a commit's full SHA (D: "Can be any branch or commit SHA"). A draft is placed again whenever it is edited; a published release stays on the commit it was published at, whatever becomes of its tag afterwards (twin).

### The tag

**Publishing makes the tag** when the repository hasn't got it: a lightweight tag, `refs/tags/{tag_name}`, at the target (D: "the commitish value that determines where the Git tag is created from"; that it is lightweight, believed). It is a ref like any other from then on: a clone has it, the [git REST API](domain-git.md#refs) and GraphQL read it, and it is made **as a push of that tag by whoever published**, so it is announced by the [`push` and `create` webhooks](#webhooks) and starts the workflows that a pushed tag starts ([Actions](actions.md#what-a-workflow-file-starts)). A [ruleset](rulesets.md#tags) that keeps the publisher from making the tag refuses the release.

- **A tag that is there is used as it is**, and nothing is made.
- **A draft has no tag**, so the same `tag_name` can be pushed as a tag while the draft waits, and publishing then uses that tag.
- **Deleting a release leaves its tag** (believed: the operation's page says nothing of the tag, and `gh release delete` has `--cleanup-tag` to delete it afterwards, C).
- **Deleting the tag of a published release is [refused by name](#refused)** (RL6).

### The latest release

`prdomain.LatestRelease`, which the domain and the projection both ask:

1. **A write can name it**: `make_latest: "true"`, which is also the default as a release is published (D: "Defaults to `true` for newly published releases"), for a release that is no draft and no prerelease.
2. **It stays** while it is published and no prerelease, whatever is released after it with `make_latest: "false"`.
3. **When it is deleted or made a prerelease**, or there was none, it is "the most recent non-prerelease, non-draft release, sorted by the `created_at` attribute" (D, of `repos/get-latest-release`). Of two with one `created_at`, the higher ID (twin).

A draft takes any `make_latest` and it means nothing until the publishing says it again (C: `gh release create` sends it with the draft it makes while it uploads assets, and again as it publishes). A prerelease asked to be the latest, `"false"` where the release would be the latest anyway, and `"legacy"` are [refused by name](#refused).

## Assets

An **asset** is a file of a release: a binary, a checksum list. Who can push uploads it, renames it, labels it and deletes it; who can read the release downloads it. Its bytes are in [the blob store](packages.md#the-blob-store), named in the upload's event by their digest, and inline there up to 64 KiB.

| Field | What it is | How sure |
| --- | --- | --- |
| `id`, `node_id` | The sequence of its upload; `RA_` and `[0, repository, id]` | O, as a release's (RL1) |
| `name` | The upload's `name` parameter. One a release has once: "you'll receive an error and must delete the old file" | D |
| `label` | The upload's `label`, `null` for none or an empty one | D (nullable); C: gh sends `label=` with every upload |
| `content_type` | The upload's `Content-Type` header, as sent | D: "Use the required `Content-Type` header to provide the media type of the asset" |
| `size`, `digest` | Its bytes', the digest as `sha256:` and hex | D |
| `state` | `uploaded`, always: an upload here is whole or isn't there | D has `uploaded` and `open`; P names `starter` for what a failed upload leaves |
| `download_count` | How often its bytes were sent | P: "the number of times people download a release asset"; what counts, believed (RL17) |
| `uploader` | Who uploaded it | D |
| `created_at`, `updated_at` | Its upload; its last rename or label | believed |
| `url` | The asset in the API, the twin's | D |
| `browser_download_url` | `/{owner}/{repo}/releases/download/{tag}/{name}`, github.com's path, **on the twin's own origin** (twin) | [below](#downloads) |

**Limits** (P: "Up to 1000 release assets may be associated with a single release. Each file included in a release must be under 2 GiB"). The twin's API reads 32 MiB of a request and no more, so a larger upload is [refused by name](#refused); a seed or `/_twin/events` can tell of one of any size whose bytes were put at `/_twin/blobs/{digest}` first.

**Names.** GitHub "renames asset filenames that have special characters, non-alphanumeric characters, and leading or trailing periods" (D), to what it doesn't say. A name of letters, digits, `.`, `_` and `-` that neither starts nor ends with a period is kept; any other is refused by name (RL16).

**Deleting a release deletes its assets** (believed). No webhook event is an asset's (P: the list has none; whether an upload makes a release `edited` is RL19).

### Downloads

```mermaid
sequenceDiagram
    participant C as Client
    participant T as Twin
    C->>T: GET /repos/o/r/releases/assets/7, Accept: application/octet-stream
    T-->>C: 302 Location: /_release-assets/7/name?se=…&sig=…
    C->>T: GET /o/r/releases/download/v1/name, or /o/r/releases/latest/download/name
    T-->>C: 302 to the same kind of link
    C->>T: GET the link, no credential
    T-->>C: 200 the bytes, application/octet-stream, as an attachment
```

- **By the API**: `repos/get-release-asset` with `Accept: application/octet-stream` (D: "The API will either redirect the client to the location, or stream it directly if possible. API clients should handle both a `200` or `302` response"). The twin always redirects, and whoever may read the asset may ask. C: `gh release download` does this.
- **By its address on github.com** (D: "fetch the location specified in the `browser_download_url` key"; P: "the suffix is `/releases/latest/download/asset-name.zip`" for the latest release's). GitHub's is on `github.com`; the twin serves the same paths on its own origin, as it serves [clones](git.md), and says so in `browser_download_url`, so that following it comes back to the twin. It answers as nobody: a published release of a public repository redirects, and everything else is a 404. With a credential, for what nobody is shown, GitHub's answer isn't known and is refused by name (RL18).
- **The link** needs no credential, lasts five minutes of the twin's clock (believed: remembered of GitHub's, which are on another host), takes a `Range`, and sends the bytes as `application/octet-stream` to be saved under the asset's name, whatever type it was uploaded as (believed). Altered or too late it is a 403, and a 404 once the asset is deleted. The twin isn't held while the bytes are sent, and a [fault rule](faults.md) can name `/_release-assets/**`.
- **A download is counted** when a link's bytes are sent, a part of them too, and not by a redirect alone or a `HEAD` (believed, RL17). It is an event, `release_asset_downloaded`, that moves no clock: so a log replays to the same counts.
- **The archives of the tag** are [the contents' own](domain-git.md), which `tarball_url` and `zipball_url` lead to.

## Reactions

A published release takes reactions, over REST ([card 356](../tasks/done/356-release-reactions.md)). The rules are an [issue's](domain-issues.md#assignees-and-reactions), which are captured there and **believed** here, with what is a release's own:

| Rule | How sure |
| --- | --- |
| **Six emoji**, not eight: `+1`, `laugh`, `heart`, `hooray`, `rocket`, `eyes`. `-1` and `confused` are a 422, in the schema check's words about that list | D: the enums of `reactions/create-for-release` and of the list's `content`. The 422's words are an issue's (captured), about a release's list (believed) |
| Anyone signed in who reads the repository reacts: 201, and the same again 200 with the first | D: "A response with a `Status: 200 OK` means that you already added the reaction type to this release"; who may, believed |
| The release's body has `reactions` **only once somebody reacted**, and then all ten keys, `-1` and `confused` at zero | observed 2026-12-28: `cli/cli`'s and `jqlang/jq`'s public releases have it where `total_count` is above zero, and no such key otherwise. Whether it stays once the last reaction is taken back isn't known: in the twin it goes |
| Its user takes a reaction back, 204; another's is 403, a gone one 404 | believed, as an issue's |
| A reaction moves no `updated_at`, sends no webhook and is in no feed | believed, as on every subject; D: no webhook is described for one |
| The list is by ID, in pages; a `content` outside the six lists all | believed, as an issue's |
| An App's token "does not require any permissions" to list, react or take back | P, each operation's page. Its reaction isn't modelled: "not implemented" |

The causes are `release_reaction_added{repo, release, content}` and `release_reaction_removed`, kept in `release_reactions`, which go with their release; the readers of every reaction read them (`reactedTo`). **Refused by name**: a draft's reactions, listed or made (nothing says whether a draft has any). **Not built**: reactions over GraphQL: `Release.reactions`, `reactionGroups` and `viewerCanReact` aren't served, and `addReaction` with a release's node ID is "not implemented"; `reactions` in the `release` webhook's payload (RL-R1: does `edited` carry the rollup?).

## Causes

All of them are in `prdomain` ([events_release.go](../internal/eventlog/prdomain/events_release.go)), as they need the git store. The actor needs push access (D: "Users with push access to the repository can create a release", and the same of an edit and a deletion), an App `contents` at write through its installation, a job's token `contents: write`. An archived repository refuses each.

| Event | Says | Notes |
| --- | --- | --- |
| `release_created` | `repo`, `tag_name`, `target_commitish`, `name`, `body`, `draft`, `prerelease`, `make_latest` | Its actor is the author. Published unless `draft`; one that is makes its tag |
| `release_edited` | `repo`, `release`, and each of `tag_name`, `target_commitish`, `name`, `body`, `prerelease`, `make_latest` that changes | A published release's `tag_name` can't change (RL7) |
| `release_published` | `repo`, `release`, `make_latest` | A draft becomes published, at the event's time, and its tag is made |
| `release_deleted` | `repo`, `release` | Draft or published, with its assets |
| `release_asset_uploaded` | `repo`, `release`, `name`, `label`, `content_type`, `file` (a blob: `digest`, `size`, and `data` when it is small) | Its actor is the uploader |
| `release_asset_edited` | `repo`, `asset`, and `name` or `label` | An empty label takes it away |
| `release_asset_deleted` | `repo`, `asset` | Its name is free again |
| `release_asset_downloaded` | `repo`, `asset` | The twin's own, by the harness: nobody is known to have followed a link. It steps no clock |

What the domain refuses, a seed's event as an API's:

| Refusal | When | REST answers |
| --- | --- | --- |
| `ErrReleaseTagTaken` | A published release of the repository has the `tag_name` | 422 `Validation Failed`, `{"resource":"Release","code":"already_exists","field":"tag_name"}` (believed: as GitHub's clients report it; C: gh asks first, "a release with the same tag name already exists") |
| `ErrReleaseTarget` | The tag isn't there, and `target_commitish` names no branch or commit, or the default branch has no commit | 422, `{"resource":"Release","code":"invalid","field":"target_commitish"}` (believed: as clients report it). A draft is asked the same (believed) |
| `ErrReleaseAssetTaken` | The release has an asset of the name | 422, `{"resource":"ReleaseAsset","code":"already_exists","field":"name"}` (D for the 422; its body believed, as clients report it) |
| `ErrReleaseTag`, `ErrReleaseLatest`, `ErrRefConflict`, `ErrReleaseAsset`, `ErrReleaseUnmodelled`, a ruleset | [below](#refused) | 501, by name |

A story tells them with `w.Repo("acme/api").Release("v1.0.0").By("alice").Name("One").Publish()`, or `.Draft()` and later `.Publish()`, `.Edit(...)` and `.Delete()`, and an asset with `.Asset("notes.txt", "text/plain", "…")` ([your own world](your-own-world.md)).

## Generated notes

`repos/generate-release-notes` answers a `name` and a `body` and saves nothing (D: "are not saved anywhere"); `generate_release_notes` in a create puts them in the release, a `name` that was given in place of the generated one, a `body` that was given before the generated one and a line end (D: "pre-pended"; the line end, C: gh joins its own so). In code: [`internal/github/releasenotes`](../internal/github/releasenotes/releasenotes.go) writes the text, [service_release_notes.go](../internal/github/rest/service_release_notes.go) finds what goes in it.

```markdown
## What's Changed

- Add a health check endpoint by @alice in https://github.com/acme/api/pull/1
- Bump a dependency by @dependabot in https://github.com/acme/api/pull/5

## New Contributors

- @alice made their first contribution in https://github.com/acme/api/pull/1

**Full Changelog**: https://github.com/acme/api/compare/v1.0.0...v1.1.0
```

| Rule | How sure |
| --- | --- |
| The notes are "a list of merged pull requests, a list of contributors to the release, and a link to a full changelog" | P |
| **The layout** above: the headings, a line a pull request with its title, `@` its author and its page, a blank line between the parts | O: the notes of `actions/checkout` and `actions/setup-node`, whose releases keep them as generated. The API's line ends are taken to be `\n`: those seen were saved from the web form, with `\r\n` |
| **The name** is the tag's | O: `v7.0.1` is both, of each release seen that kept it |
| A bot is named without its `[bot]` | O: `by @dependabot` |
| **The pull requests** are those merged into the repository whose merge commit the release's commit has in its history and the previous tag's hasn't, in the order they were merged | believed. O supports the order: rising numbers |
| **The previous tag** is `previous_tag_name`, or else the tag of the published release with the latest `created_at` among those whose commit this release's has in its history | D for the parameter. The choice without it is believed: the form calls it "Previous tag: auto" and says no more (RL21) |
| **With none before it**, every merged pull request in its history, and `**Full Changelog**: …/commits/{tag}` | believed: remembered of first releases |
| **New Contributors** are the authors whose first merged pull request in the repository is among these, each with that one. A bot is none | O for the line; that a bot isn't counted, believed (RL21) |
| With no pull request there is only the last line | believed |
| `target_commitish` is the default branch when it isn't given and the tag isn't there | D says it is "required" then. C: gh sends none with `--generate-notes --notes-start-tag`, so GitHub must take that |

**The configuration** (P, every option of the page): `.github/release.yml`, or `.github/release.yaml`, or the file that `configuration_file_path` names, read on the default branch (believed: the page has it made there).

- `changelog.exclude.labels` and `.authors` leave a pull request out of the notes, the new contributors too (the last, believed).
- `changelog.categories` each have a `title` and `labels`, and may `exclude` labels and authors. A pull request is under the first category that takes it, and `*` takes any: "a catch-all for pull requests that didn't match any of the previous categories". One that no category takes isn't listed (P: "`labels: '*'` is required to display a catchall category"). A category with nothing in it isn't shown (believed).
- Each is a `### title` under `## What's Changed`, with no blank line between (believed: remembered; RL21).
- Labels and logins are matched whatever their case, a bot with or without `[bot]` (believed).
- A file with an option the page doesn't have, or a category without its title or labels, is refused by name: what GitHub makes of it isn't said.

**Who.** Whoever can push, a token with `contents` at write (P), as a release's writes.

## Webhooks

The `release` event ([family_release.go](../internal/webhook/family_release.go)), for an App with `contents` at read, a repository's own webhook and its organisation's. Each payload has the release as `repos/get-release` has it, with its assets, a draft's too; `immutable`, `discussion_url` and `reactions` are left out, as over REST. The sender is who wrote.

| What happens | Deliveries, in this order | How sure |
| --- | --- | --- |
| A release is made published | `push` and `create` of its tag if it made one, then `created`, `published`, `released` | P: `created` is "A draft was saved, or a release or pre-release was published without previously being saved as a draft", `published` "A release, pre-release, or draft of a release was published", `released` "A release was published, or a pre-release was changed to a release". The order, and the tag's first, believed |
| A prerelease is made published | The same, with `prereleased` in place of `released` | P: "A release was created and identified as a pre-release" |
| A draft is made | `created` | P |
| A draft is published | The tag's, then `published`, and `released` unless it is a prerelease | P: "The `prereleased` type will not trigger for pre-releases published from draft releases, but the `published` type will trigger" (of workflows; believed of webhooks) |
| A release is edited, a draft too | `edited`, with `changes`: `name`, `body` and `tag_name` each with its old value as `from`, of what changed, and `make_latest` with `to` for an edit that said so | D for the shape; that an edit of `prerelease` or `target_commitish` alone is `edited` with nothing in `changes`, believed |
| A prerelease is made a release | `edited`, then `released` | P |
| A release is deleted | `deleted`, with the release as it was | P |
| A published release is made a draft | `unpublished` on GitHub. Never here: [refused](#refused) | P |

An edit that gives a release its first `name` or `body` is `withheld`: `from` is a string, and what it says of none isn't documented (RL20). **The [events feed](events-feed.md)** has a `ReleaseEvent` for each `published` (believed: from memory of GitHub's page on event types, which gives that action alone).

**Actions.** A workflow on `push` with `tags` is started by the tag that a release makes. One `on: release` is [the Actions domain's](actions.md#other-events) to start, from these same events.

## Who sees what

| Viewer | Published releases | Drafts |
| --- | --- | --- |
| Anyone who can read the repository, nobody signed in included for a public one | yes (D: "Information about published releases are available to everyone") | no: the list leaves them out, and one by its ID is a 404 (D: "Only users with push access will receive listings for draft releases"; the 404, believed) |
| Push access, an App or a job with `contents` at write | yes | yes |

- **A draft's assets are as the draft**: a 404 to who can't push, by the API and by their address.
- **A draft is never found by its tag**, by anyone: `repos/get-release-by-tag` gets "a published release with the specified tag" (D). C: gh, on that 404, asks GraphQL's `release(tagName:)` for a draft.
- **The latest** is a 404 for a repository with none (D lists the 404).
- **A private repository** is a 404 to who can't read it, and to a classic token without `repo`.

## REST

Thirteen operations, in both API versions, whose bodies don't differ ([service_release.go](../internal/github/rest/service_release.go), [service_release_asset.go](../internal/github/rest/service_release_asset.go)):

| Operation | Answer |
| --- | --- |
| `repos/list-releases` | 200, paged with `Link`. Newest first by `created_at`, ties by ID (believed: no page says how the list is ordered, RL2) |
| `repos/get-release`, `repos/get-latest-release`, `repos/get-release-by-tag` | 200, or 404 |
| `repos/create-release` | 201 with `Location`, the release's own URL (D) |
| `repos/update-release` | 200. What the body restates as it is changes nothing and appends nothing. `"draft": false` on a draft publishes it, after the other changes: an edit, then the publishing |
| `repos/delete-release` | 204 (D) |
| `repos/generate-release-notes` | 200 with [the notes](#generated-notes) |
| `repos/upload-release-asset` | `POST {upload_url}?name=…&label=…`, the file as the body and its type as `Content-Type`: 201 with the asset (D) |
| `repos/list-release-assets` | 200, paged with `Link`, in the order they were uploaded (believed) |
| `repos/get-release-asset` | 200, or the 302 of [a download](#downloads) |
| `repos/update-release-asset` | 200. `name` and `label` change; `state` may only say `uploaded` |
| `repos/delete-release-asset` | 204 (D) |

**Who may write** (in the handler's order):

1. Nobody signed in: 401. An installation's token without `contents` at write, or with `contents` and `workflows` at write (P, the two permission sets of a create and an update): the 403 `Resource not accessible by integration` (believed). A job's token is asked the same of its `permissions`.
2. A repository the caller can't see: 404.
3. A classic token needs `repo`, or `public_repo` for a public repository: 404 without (believed).
4. No push access: 404 on a private repository; on a public one the answer isn't known, and is [refused by name](#refused).
5. An archived repository: 403.

**Workflow files** (D, of create and update): "If the commit identified by `target_commitish` ... adds or modifies any file under `.github/workflows/` relative to the repository's default branch, the authenticating token must be authorized to modify workflows. Otherwise, this endpoint returns `404 Not Found`". A classic token without the `workflow` scope gets that 404 (C: gh reads it as "`workflow` scope may be required"). The page goes on: "some authentication paths surface `403 Resource not accessible by integration` instead", without saying which, so an App's token without `workflows` at write and a job's token, which "cannot be authorized for this", are refused by name. A job's token is also held to [its own rule for refs](actions.md#workflow-files), which lets it tag a commit the repository has.

<a id="urls"></a>**URLs.** `url`, `assets_url`, `upload_url`, `tarball_url` and `zipball_url` are the twin's own, [as every API URL](rest-organisation.md), and `html_url` GitHub's. GitHub's `upload_url` is on `uploads.github.com`; the twin's is its API origin, at the same path, so that a client that follows it comes back to the twin: an upload is an API request like any other there, with the same credentials, budget and headers. `browser_download_url` is [on the twin's origin too](#downloads).

**The scopes header** is `repo` on every operation (believed, RL3), and none on a 404.

## GraphQL

From the same rows ([resolver_release.go](../internal/github/graphql/resolver_release.go)). GraphQL has no mutation for a release (D). The [agreement suite](api-agreement.md) holds each field to REST's.

| Field | Is | How sure |
| --- | --- | --- |
| `Repository.release(tagName:)` | The published release of the tag, or else, for a viewer who can push, a draft with that `tag_name`. Null for none | C: gh finds a draft so, "by its pending tag name, since REST doesn't have this ability". REST's by-tag never finds a draft |
| `Repository.latestRelease` | [The latest](#the-latest-release), or null | D: "if one exists" |
| `Repository.releases` | Drafts for who can push. By `CREATED_AT` or `NAME` as `orderBy` says; with none, by `createdAt`, the oldest first | believed: the schema gives no default, and `releases(last: 1)` is how the newest is usually asked for (RL22) |
| `Release`: `id`, `databaseId`, `tagName`, `name`, `description` (REST's `body`), `isDraft`, `isPrerelease`, `immutable`, `createdAt`, `publishedAt`, `updatedAt`, `url` (REST's `html_url`), `resourcePath`, `author`, `repository` | As REST's | D for the fields; that `createdAt` is REST's `created_at`, believed |
| `Release.isLatest` | Whether it is the repository's latest | D |
| `Release.tag`, `Release.tagCommit` | Its tag as a `Ref`, and the commit it is of; both null for a draft | D: "The Git tag the release points to"; a draft's, believed |
| `Release.releaseAssets(name:)` | Its assets in the order they were uploaded, or the one of the name | D |
| `ReleaseAsset`: `id`, `name`, `contentType`, `size`, `digest`, `downloadCount`, `downloadUrl` (REST's `browser_download_url`), `createdAt`, `updatedAt`, `uploadedBy`, `release` | As REST's | D |
| `node(id:)` | A release (`RE_`) and an asset (`RA_`) | O for the prefixes |

- **An installation's token** needs `contents` at read, and nothing for a public repository's, as REST's reads.
- **A bot's release** has no `author` to give, nor its asset an `uploadedBy`: those are a `User`, which a bot isn't. Each is refused by name (RL22).
- **Not served**: `descriptionHTML`, `shortDescriptionHTML`, `mentions`, `reactions`, `reactionGroups`, `viewerCanReact`, and `ReleaseAsset.url`, which may be the API's address or the download's.

`gh release create`, `upload`, `download`, `view`, `list`, `edit`, `delete-asset` and `delete` run against the twin as they are (`TestConsumerReleasesWithGh`): gh lists and finds drafts over GraphQL, and does the rest over REST.

## Refused

Each answers 501 "not implemented", naming itself, and changes nothing.

| What | Why |
| --- | --- |
| Generated notes by a configuration file the twin can't read as the page has it; a `previous_tag_name` that is no tag of a commit; a `configuration_file_path` that names no file; notes without a `tag_name`; the previous tag, found by the twin, in a repository with more than 100 releases | The answers aren't said (RL21) |
| `discussion_category_name` | Discussions aren't modelled |
| `"draft": true` for a published release | D has it ("`true` makes the release a draft") and the `unpublished` webhook; what the release then reads as, and what becomes of its tag, isn't said (RL5) |
| Deleting the tag of a published release, by the API or by `git push` | What the release becomes isn't said (RL6) |
| Another `tag_name` for a published release | Whether the old tag stays and a new one is made isn't said (RL7) |
| Two releases of one `tag_name`, one of them a draft | Whether a draft may share its tag, and what publishing one of two does, isn't said (RL8) |
| `make_latest: "legacy"` | "determined based on the release creation date and higher semantic version": which wins isn't said (RL9) |
| `make_latest: "true"` for a prerelease | D: "Drafts and prereleases cannot be set as latest"; the answer isn't said (RL9) |
| `make_latest: "false"` for the latest release, or where the repository has no other | Which release is then the latest isn't said (RL9) |
| A `tag_name` that is empty or no name git takes; a tag that can't sit beside another ref (`v1` beside `v1/x`); an empty `target_commitish` | The 422s' bodies aren't known (RL10) |
| A `target_commitish` that is a tag or a short SHA | D says "any branch or commit SHA"; whether GitHub takes more isn't said (RL10) |
| A release whose tag a ruleset keeps its publisher from making | The answer isn't known (RL11) |
| A write by somebody who reads a public repository and can't push | 403 or 404 isn't known (RL12) |
| A release at a commit that changes a workflow file, by an App's or a job's token | 404 or 403 isn't said (above) |
| An asset's name that GitHub would rename; an upload without a `name`, without a `Content-Type` that is a media type, or of no bytes | What it is renamed to, and the answers, aren't said (RL16) |
| An upload of more than 32 MiB over the API; the 1001st asset of a release; one of 2 GiB or more | The twin's own limit on a request, and GitHub's limits, whose answers aren't known |
| An asset's `state` set to anything but `uploaded` | What that does isn't said |
| An asset's address on github.com, asked with a credential, for a private repository's or a draft's | GitHub's answer isn't known (RL18) |
| The settings of immutable releases (`repos/*immutable-releases`, `orgs/*immutable-releases*`) | Not built: so no release is immutable |
| `Release.author` and `ReleaseAsset.uploadedBy` of a bot | A `User`, which a bot isn't (RL22) |
| A tag with a `/` in `releases/tags/{tag}` | The route takes one path segment; GitHub's may take more (RL13) |

## Open questions

| # | Question | The twin does | To settle it |
| --- | --- | --- | --- |
| RL1 | A release's node ID | `RE_`, `[0, repository, id]` | Read one |
| RL2 | The order of `repos/list-releases`, and where drafts come in it | Newest `created_at` first, ties by ID, drafts by the same | A repository with releases of commits out of order, and a draft |
| RL3 | `X-Accepted-OAuth-Scopes` of each operation, and on a 404 | `repo`; none on a 404 | Any exchange |
| RL4 | `updated_at`: of a new release, after an edit, after an asset is uploaded | The last write of the release itself | Read after each |
| RL5 | A published release made a draft again: `published_at`, its tag, `html_url`, the latest | Refused | PATCH `{"draft":true}`, read it and the tag |
| RL6 | A release whose tag is deleted | Refused | Delete the tag of a release, read the release as owner and as nobody |
| RL7 | A published release given another `tag_name` | Refused | PATCH it, read both tags |
| RL8 | A draft of a tag that a release, or another draft, has; publishing one | Refused | Make them |
| RL9 | The latest release after `make_latest` `"false"` and `"legacy"`, after a prerelease is made a release, and after the latest is deleted; a prerelease or a draft asked to be the latest | Rules 1 to 3 [above](#the-latest-release), the rest refused | Each, reading `releases/latest` after |
| RL10 | The 422 of a bad `tag_name`, a tag beside `v1/x`, an empty or unknown `target_commitish`, a short SHA and a tag as the target; whether a draft is asked | 422 `invalid` on `target_commitish` for one that names nothing, the rest refused | Each, as a draft and published |
| RL11 | A release whose tag a ruleset forbids | Refused | A tag ruleset, then a release |
| RL12 | A reader's write on a public repository, and a draft read by ID without push access | Refused; 404 | Each as a non-member |
| RL13 | `releases/tags/{tag}` for a tag with a `/`, encoded and not | 404 | Read one |
| RL14 | A draft's `html_url`, `tarball_url`, `zipball_url`, `created_at` and `target_commitish` when none was given; whether `created_at` follows a moved tag | `untagged-…`, nulls, the target's commit date, the default branch's name; it doesn't follow | Read a draft, then publish it |
| RL15 | Whether the tag a release makes is announced as a `push` and a `create`, by whom, and starts workflows on `push` | Yes, by the publisher | A release with a webhook and a workflow on `push: tags` |
| RL16 | What an asset's name becomes when GitHub renames it; the answers to no name, no `Content-Type`, no bytes, a name taken, the 1001st asset | Refused, but a name taken: 422 `already_exists` | Upload `my file (1).txt`, `.hidden` and the rest |
| RL17 | What counts as a download: the API's redirect, the address's, the bytes; a `HEAD`, a `Range`; and when the count shows | The bytes sent, at once | Download each way, reading the asset between |
| RL18 | An asset's address on github.com for a private repository and for a draft, with a token and without; the link's host, lifetime, `Content-Type` and `Content-Disposition`; whether the API ever streams (a 200) | 404 as nobody, refused with a credential; five minutes, `application/octet-stream`, an attachment; never | Follow each without redirects |
| RL19 | An asset's `updated_at`, the order of a release's assets, `label` set to `""`, whether uploading to a published release tells a webhook | Its last rename; by ID; `null`; none | Each |
| RL20 | `changes` of an edit that gives a first name or body, or changes `prerelease` or `target_commitish` alone; the order of a publishing's deliveries; a `ReleaseEvent`'s actions | Withheld; `edited` with empty `changes`; as [above](#webhooks); `published` | A webhook on everything, and the feed, through steps 1, 2 and 4 |
| RL21 | Generated notes: the line ends, the previous tag when none is named (prereleases, drafts, a tag with no release), which pull requests and in which order, whether a bot is a new contributor and whether an excluded pull request makes one, the layout under categories, a pull request no category takes, a bad configuration file, the ref the file is read at | As [generated notes](#generated-notes) says | `generate-notes` in a repository with merged pull requests, labels, a bot's pull request and a `release.yml`, each way |
| RL22 | GraphQL: the order of `releases` with no `orderBy`; `author` and `uploadedBy` of a bot; `ReleaseAsset.url`; whether `release(tagName:)` finds a draft for who can't push; `tag` and `tagCommit` of a draft whose tag is there | Oldest first; refused; not served; no; null | The same repository, asked over GraphQL as each viewer |

The capture is [a backlog card](../tasks/backlog/capture-releases.md).

## Sources

GitHub's pages, read 2026-12-27:

- [REST API endpoints for releases](https://docs.github.com/en/rest/releases/releases), with each operation's "Fine-grained access tokens" part
- [About releases](https://docs.github.com/en/repositories/releasing-projects-on-github/about-releases)
- [Managing releases in a repository](https://docs.github.com/en/repositories/releasing-projects-on-github/managing-releases-in-a-repository)
- [Automatically generated release notes](https://docs.github.com/en/repositories/releasing-projects-on-github/automatically-generated-release-notes)
- [Linking to releases](https://docs.github.com/en/repositories/releasing-projects-on-github/linking-to-releases)
- [Webhook events and payloads: release](https://docs.github.com/en/webhooks/webhook-events-and-payloads#release)
- [Events that trigger workflows: release](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#release)

- [REST API endpoints for release assets](https://docs.github.com/en/rest/releases/assets)

Observed on 2026-12-27, through GitHub's public API with no credential: the releases of `cli/cli`, `actions/checkout`, `actions/setup-node` and `softprops/action-gh-release` (their node IDs, `created_at` beside `published_at`, the generated notes that the middle two keep).

`gh`'s source, `pkg/cmd/release` of `cli/cli` at its trunk on the same day: `create/create.go`, `create/http.go`, `shared/fetch.go`, `shared/upload.go`, `download/download.go`, `delete/delete.go`.
