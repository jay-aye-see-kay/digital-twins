# GitHub releases domain

> What the twin models of a repository's releases (milestone 10): the release and its tag, drafts, prereleases and the latest release, the causes as events and who may cause them, what REST serves and refuses, and the open questions. It builds on the [git domain](domain-git.md), whose refs a release's tag is one of.

## How to read this

**Nothing here is captured.** No recording has a release, and none could be made while this was built. Every rule is **believed**, and says what it rests on ([the labels](labels.md)):

- **D**: GitHub's pinned descriptions in `specs/github/`, the operations' own words included.
- **P**: a page of GitHub's documentation, read on 2026-12-27 ([sources](#sources)).
- **C**: the source of GitHub's own CLI, `gh`, which shows what a client sends and expects. It supports a rule and never proves it.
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
```

A **release** is a title and notes for a tag of a repository. It is a **draft**, which only people with push access see and which has no tag yet, or **published**, which everyone who can read the repository sees. A published release may be a **prerelease**. One published release that is no prerelease is the repository's **latest**.

| Field | What it is | How sure |
| --- | --- | --- |
| `id` | The sequence of its `release_created` | [as every ID](event-log.md#identifiers) |
| `node_id` | `RE_` and `[0, repository, id]` | believed (RL1) |
| `tag_name` | As given. A tag of the repository once the release is published | D |
| `target_commitish` | As given, or the default branch's name as it was when none was given. It is kept when the tag was there and it wasn't used | D: "Unused if the Git tag already exists. Default: the repository's default branch"; that the default is stored by name, believed |
| `name`, `body` | As given, `null` when not | D (both nullable) |
| `draft`, `prerelease` | As given, `false` when not | D |
| `author` | Who made it, a draft's too once somebody else publishes it | believed |
| `created_at` | The committer date of the commit it is of | D: "The `created_at` attribute is the date of the commit used for the release, and not the date when the release was drafted or published" |
| `published_at` | When it was published, `null` for a draft | D, P: "A tag date may be different than a release date" |
| `updated_at` | When it was last written: made, edited or published | believed (RL4) |
| `html_url` | `https://github.com/{owner}/{repo}/releases/tag/{tag_name}`; a draft's ends in `untagged-` and twenty hex digits | believed: remembered of GitHub. The digits are the twin's, of the ID |
| `tarball_url`, `zipball_url` | The archive operations of its tag, in the twin; `null` for a draft | D (nullable); that a draft's are null, believed |
| `upload_url` | Its assets' address in the twin, with GitHub's template `{?name,label}` | D; [where uploads go](#urls) is the twin's |
| `assets` | Its assets | none can be uploaded yet, so the list is empty |

`immutable`, `body_html`, `body_text`, `mentions_count`, `discussion_url` and `reactions` aren't modelled, and are left out.

**The commit a release is of** (`prdomain.ReleaseCommit`) is the one its tag names, an annotated tag followed to its commit, once the repository has the tag. Until then it is the one its `target_commitish` names: a branch's tip or a commit's full SHA (D: "Can be any branch or commit SHA"). A draft is placed again whenever it is edited; a published release stays on the commit it was published at, whatever becomes of its tag afterwards (twin).

### The tag

**Publishing makes the tag** when the repository hasn't got it: a lightweight tag, `refs/tags/{tag_name}`, at the target (D: "the commitish value that determines where the Git tag is created from"; that it is lightweight, believed). It is a ref like any other from then on: a clone has it, the [git REST API](domain-git.md#refs) and GraphQL read it, and it is made **as a push of that tag by whoever published**, so it is announced by the [`push` and `create` webhooks](webhooks.md) and starts the workflows that a pushed tag starts ([Actions](actions.md#what-a-workflow-file-starts)). A [ruleset](rulesets.md#tags) that keeps the publisher from making the tag refuses the release.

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

## Causes

All four are in `prdomain` ([events_release.go](../internal/eventlog/prdomain/events_release.go)), as they need the git store. The actor needs push access (D: "Users with push access to the repository can create a release", and the same of an edit and a deletion), an App `contents` at write through its installation, a job's token `contents: write`. An archived repository refuses each.

| Event | Says | Notes |
| --- | --- | --- |
| `release_created` | `repo`, `tag_name`, `target_commitish`, `name`, `body`, `draft`, `prerelease`, `make_latest` | Its actor is the author. Published unless `draft`; one that is makes its tag |
| `release_edited` | `repo`, `release`, and each of `tag_name`, `target_commitish`, `name`, `body`, `prerelease`, `make_latest` that changes | A published release's `tag_name` can't change (RL7) |
| `release_published` | `repo`, `release`, `make_latest` | A draft becomes published, at the event's time, and its tag is made |
| `release_deleted` | `repo`, `release` | Draft or published |

What the domain refuses, a seed's event as an API's:

| Refusal | When | REST answers |
| --- | --- | --- |
| `ErrReleaseTagTaken` | A published release of the repository has the `tag_name` | 422 `Validation Failed`, `{"resource":"Release","code":"already_exists","field":"tag_name"}` (believed: as GitHub's clients report it; C: gh asks first, "a release with the same tag name already exists") |
| `ErrReleaseTarget` | The tag isn't there, and `target_commitish` names no branch or commit, or the default branch has no commit | 422, `{"resource":"Release","code":"invalid","field":"target_commitish"}` (believed: as clients report it). A draft is asked the same (believed) |
| `ErrReleaseTag`, `ErrReleaseLatest`, `ErrRefConflict`, `ErrReleaseUnmodelled`, a ruleset | [below](#refused) | 501, by name |

A story tells them with `w.Repo("acme/api").Release("v1.0.0").By("alice").Name("One").Publish()`, or `.Draft()` and later `.Publish()`, `.Edit(...)` and `.Delete()` ([your own world](your-own-world.md)).

## Who sees what

| Viewer | Published releases | Drafts |
| --- | --- | --- |
| Anyone who can read the repository, nobody signed in included for a public one | yes (D: "Information about published releases are available to everyone") | no: the list leaves them out, and one by its ID is a 404 (D: "Only users with push access will receive listings for draft releases"; the 404, believed) |
| Push access, an App or a job with `contents` at write | yes | yes |

- **A draft is never found by its tag**, by anyone: `repos/get-release-by-tag` gets "a published release with the specified tag" (D). C: gh, on that 404, asks GraphQL's `release(tagName:)` for a draft.
- **The latest** is a 404 for a repository with none (D lists the 404).
- **A private repository** is a 404 to who can't read it, and to a classic token without `repo`.

## REST

Seven operations, in both API versions, whose bodies don't differ ([service_release.go](../internal/github/rest/service_release.go)):

| Operation | Answer |
| --- | --- |
| `repos/list-releases` | 200, paged with `Link`. Newest first by `created_at`, ties by ID (believed: no page says how the list is ordered, RL2) |
| `repos/get-release`, `repos/get-latest-release`, `repos/get-release-by-tag` | 200, or 404 |
| `repos/create-release` | 201 with `Location`, the release's own URL (D) |
| `repos/update-release` | 200. What the body restates as it is changes nothing and appends nothing. `"draft": false` on a draft publishes it, after the other changes: an edit, then the publishing |
| `repos/delete-release` | 204 (D) |

**Who may write** (in the handler's order):

1. Nobody signed in: 401. An installation's token without `contents` at write, or with `contents` and `workflows` at write (P, the two permission sets of a create and an update): the 403 `Resource not accessible by integration` (believed). A job's token is asked the same of its `permissions`.
2. A repository the caller can't see: 404.
3. A classic token needs `repo`, or `public_repo` for a public repository: 404 without (believed).
4. No push access: 404 on a private repository; on a public one the answer isn't known, and is [refused by name](#refused).
5. An archived repository: 403.

**Workflow files** (D, of create and update): "If the commit identified by `target_commitish` ... adds or modifies any file under `.github/workflows/` relative to the repository's default branch, the authenticating token must be authorized to modify workflows. Otherwise, this endpoint returns `404 Not Found`". A classic token without the `workflow` scope gets that 404 (C: gh reads it as "`workflow` scope may be required"). The page goes on: "some authentication paths surface `403 Resource not accessible by integration` instead", without saying which, so an App's token without `workflows` at write and a job's token, which "cannot be authorized for this", are refused by name. A job's token is also held to [its own rule for refs](actions.md#workflow-files), which lets it tag a commit the repository has.

<a id="urls"></a>**URLs.** `url`, `assets_url`, `upload_url`, `tarball_url` and `zipball_url` are the twin's own, [as every API URL](rest-organisation.md), and `html_url` GitHub's. GitHub's `upload_url` is on `uploads.github.com`; the twin's is its API origin, at the same path, so that a client that follows it comes back to the twin.

**The scopes header** is `repo` on every operation (believed, RL3), and none on a 404.

## Refused

Each answers 501 "not implemented", naming itself, and changes nothing.

| What | Why |
| --- | --- |
| `repos/generate-release-notes`, and `generate_release_notes` in a create | The text follows a template that the page on generated notes shows by example and never gives in full, with a configuration file's categories. No invented text |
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

The capture is [a backlog card](../tasks/backlog/capture-releases.md).

## Sources

GitHub's pages, read 2026-12-27:

- [REST API endpoints for releases](https://docs.github.com/en/rest/releases/releases), with each operation's "Fine-grained access tokens" part
- [About releases](https://docs.github.com/en/repositories/releasing-projects-on-github/about-releases)
- [Managing releases in a repository](https://docs.github.com/en/repositories/releasing-projects-on-github/managing-releases-in-a-repository)
- [Automatically generated release notes](https://docs.github.com/en/repositories/releasing-projects-on-github/automatically-generated-release-notes)
- [Linking to releases](https://docs.github.com/en/repositories/releasing-projects-on-github/linking-to-releases)
- [Webhook events and payloads: release](https://docs.github.com/en/webhooks/webhook-events-and-payloads#release)

`gh`'s source, `pkg/cmd/release` of `cli/cli` at its trunk on the same day: `create/create.go`, `create/http.go`, `shared/fetch.go`, `delete/delete.go`.
