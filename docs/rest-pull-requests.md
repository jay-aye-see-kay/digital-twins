# REST pull requests

> How the twin serves the pull request domain over REST: the 17 read operations and the writes, where each field comes from, the query parameters and their quirks, media types and the diff and patch, `Link` headers, the 404s, what was observed on real GitHub, and what is deferred (card 019).

The operations are in [`service_pr.go`](../internal/github/rest/service_pr.go) and the bodies in [`rep_pr.go`](../internal/github/rest/rep_pr.go). They follow the [organisation domain's REST](rest-organisation.md) in everything (ogen for the operations in `operations.txt`, `fields.txt` cutting each schema, bodies built as ordered objects and decoded as the fit check, `X-Twin-Omitted-Fields`, errors through `exchange.fail`, 501 `not implemented: <parameter>`), and read through [`prproj.Reader`](pull-request-events.md), the same reads GraphQL resolves from, so database IDs, node IDs and URLs are the same thing on both sides. The [agreement tests](api-agreement.md) check that for every entity, viewer and pull request.

"Observed" means seen by hand on 2026-11-29 against `ghtwin-lab` (and public repositories such as `cli/cli`), read-only, not yet a recording. Everything else is believed, from the spec and docs.

## What responds

| Operation | Notes |
| --- | --- |
| `GET /repos/{o}/{r}/pulls` | `pull-request-simple`. `state`, `head`, `base`, `sort`, `direction` (below) |
| `GET /repos/{o}/{r}/pulls/{n}` | `pull-request`: the simple fields plus `merged`, `mergeable`, `merged_by`, the counts and `maintainer_can_modify` |
| `.../pulls/{n}/files` | `diff-entry` in path order, capped at 3000 (believed, from the docs) |
| `.../pulls/{n}/commits` | Oldest first, capped at 250 (believed) |
| `.../pulls/{n}/requested_reviewers` | Users asked and not yet reviewed, and the teams asked (`team`, with `parent`; captured: `graphql-shape` 010). Not paginated (observed: no `Link`) |
| `.../pulls/{n}/reviews`, `.../reviews/{id}` | In submission order. A review of another pull request is a 404 (observed) |
| `.../pulls/{n}/reviews/{id}/comments` | `review-comment`: no line or side fields (observed) |
| `.../pulls/{n}/comments`, `.../pulls/comments`, `.../pulls/comments/{id}` | `pull-request-review-comment`, replies and outdated comments included. `sort`, `direction`, `since` |
| `.../issues/{n}/comments`, `.../issues/comments`, `.../issues/comments/{id}` | Issue comments on pull requests (the twin has no issues, so `{n}` must be a pull request). `sort`, `direction`, `since` |
| `.../issues/{n}/reactions`, `.../issues/comments/{id}/reactions`, `.../pulls/comments/{id}/reactions` | Oldest first. `content` |
| `GET /repos/{o}/{r}/issues/{n}`, `GET /repos/{o}/{r}/issues` | A pull request read as an issue ([below](#issues), card 026) |
| `GET /repos/{o}/{r}/labels`, `GET /repos/{o}/{r}/labels/{name}` | The repository's labels, by ID (GitHub's ten defaults first); a deleted or unknown name is a 404 "Not Found" (card 033) |

Everything under a pull request is visible exactly when its repository is: a hidden repository, a missing one and a missing number are all the same 404 with the operation's `documentation_url` (observed, also for `pulls/abc`, `pulls/0` and a number too large for 64 bits). A comment or review ID that exists but isn't under the path's repository or pull request is a 404 too (observed: a review comment through another repository, a review through another pull request, a review comment's ID as an issue comment's).

## Where each field comes from

Modelled or derived from identity, except the constants in [`constants.go`](../internal/github/rest/constants.go), each with the limit that makes it true (`TestConstantsNameTheirLimit` makes a new event type reconsider them):

| Constant | Value | True because |
| --- | --- | --- |
| `auto_merge` | `null` | nothing enables auto-merge |
| label `archived_at`, `archived_by` | `null` | no archived labels; `archived_at` inside an issue or pull request isn't in GitHub's description, so [`overlay.txt`](../internal/github/rest/overlay.txt) adds it (captured: `pr-bumps`, `issues-rest`) (`default` is the label's: GitHub's ten are default, card 033) |
| `is_copilot_code_review`, `copilot_code_review_*` | `false`, `null`, `[]` | no Copilot reviews (observed on a human's) |
| commit `comment_count` | `0` | no commit comments |
| commit `verification` | unsigned: `verified: false`, `reason: "unsigned"`, the rest `null` | nothing signs (observed for an unsigned commit) |

Derived and modelled fields worth knowing:

- **`head` and `base`**: `label` is `owner:ref`, `user` the repository's owner, `repo` the repository **without `permissions`** (observed), `sha` GraphQL's `headRefOid` and `baseRefOid` (a closed or merged pull request keeps the head it had).
- **`merge_commit_sha`** (2022-11-28 only, as `assignee`) is the merge commit once merged, and before that the test merge's SHA, `null` for a conflict (captured; card 031, [Mergeability](domain-pull-requests.md#mergeability)). The twin's test merge SHAs are its own: GitHub's can't be reproduced.
- **`mergeable`** is the twin's test merge's (null while hidden and once merged: observed `null` on a merged one). **`mergeable_state`** is GraphQL's `mergeStateStatus` in lower case: `unknown`, `dirty`, `blocked` or `clean` (captured, card 031). `rebaseable` and `stack` are not served (listed in `X-Twin-Omitted-Fields`).
- **`GET /pulls/{n}/merge`** is 204 with no body once merged, else 404 (captured). Merging over HTTP (`PUT`) isn't served: no write endpoint is implemented yet ([writes now](writes-now.md)); `prdomain.MergeRefusal` has GitHub's answers ready for it.
- **Labels** are in creation order (believed; GraphQL's default). **Milestone** `open_issues` and `closed_issues` count its pull requests (merged counts as closed), as the twin has no issues.
- **Files**: `blob_url`, `raw_url` and `contents_url` name the head commit, or the base for a removed file, with the path escaped as **one segment** (`docs%2Foncall.md`, observed); `sha` is the blob there (the old blob for a removed file, observed); `patch` is absent when there is none to show (a binary file, an unchanged rename, an empty file, or a file over GitHub's caps of 3000 changes and 100 KiB of patch); a renamed file has `previous_filename`, last ([diffs](diffs.md)).
- **Commits**: `author` and `committer` are the accounts the emails map to, `null` for none; `commit.tree` and `parents` are git's.
- **Review comments**: `line` and `start_line` are `null` once outdated (so `line` is marked nullable in `fields.txt`, where the spec says it can't be); a one-line comment has `null` start fields; `in_reply_to_id` is present only on a reply; `subject_type` is always `line` (no file-level threads in the model). The `review-comment` schema of a review's list has the line fields in GitHub's description but GitHub doesn't send them (observed), so the twin doesn't, and the omitted-fields header names them.
- **`reactions`** on a comment is the rollup: every content's count and the URL of its list.
- **A bot** (the App's) is `slug[bot]` with `html_url` `https://github.com/apps/<slug>`, `avatar_url` `https://avatars.githubusercontent.com/in/<app id>?v=4` and a `url` with the brackets escaped (observed on `copilot-pull-request-reviewer[bot]`). This changed `simpleUser` for every domain, and GraphQL's `Bot.avatarUrl`, which is the same `/in/` URL on GitHub (observed). On GitHub the App's ID and the bot's user ID differ (946600 and 175728472 for Copilot's reviewer); the twin gives the bot its App's ID, so one number serves both.

## Query parameters

Observed unless marked. As for the organisation domain, GitHub ignores what it doesn't understand, and the twin answers 501 only for what it can't honour.

| Operation | Rules |
| --- | --- |
| `pulls` | `state`: `open` (also anything unknown), `closed` (closed and merged), `all`. `sort`: `created` (default, newest first), `updated`, `popularity` and `long-running` (oldest first by default), an unknown value meaning `created` oldest first. `popularity` is by the issue comment count (review comments don't count), `long-running` by `created_at`, each then by ID in the same direction (captured, `pr-orders`: see below). `direction`: `asc` ascending, anything else (`bogus` included) descending. `head`: `owner:branch`, the owner ignoring case, matching the head repository's owner (a fork's, captured: `forks`); a value without a colon is ignored. `base`: a branch name |
| `issues/comments`, `issues/{n}/comments` | By ID. `sort`: `created` (also anything unknown) or `updated` (then ID). `direction` alone reverses; `asc` ascending, anything else descending |
| `pulls/comments`, `pulls/{n}/comments` | By ID. `sort` as above, and **`direction` without a `sort` is ignored** |
| every comment list with `since` | `updated_at` at or after it. A whole second is inclusive; a fraction rounds up (`…:20.5Z` leaves out a comment at `…:20`). A date alone is midnight UTC. Anything else is a 422 "Time values must be in ISO 8601 format: YYYY-MM-DDTHH:MM:SSZ" (an issue's own list, `.../issues/{n}/comments`, says "The since parameter needs to be in ISO 8601 format: YYYY-MM-DDTHH:MM:SSZ", captured on a plain issue) |
| reactions | `content` keeps one content; an unknown one is ignored (observed: `content=bogus` lists all) |

`page` and `per_page` are the organisation domain's (offsets over the same order as GraphQL's keyset pages, via `PageArgs.Offset`, which `PaginatePositions` now honours too for files and commits). Within a cap, `last` counts only the rows the cap allows.

## Issues

A pull request read through the issues API ([`service_issue.go`](../internal/github/rest/service_issue.go)), as observed on `ghtwin-lab` by the `issues` capture (2026-12-01, `scripts/capture/issues.sh`). (Plain issues came with card 089, [domain-issues.md](domain-issues.md): the list holds both, a pull request with its `pull_request` object.)

- **The body.** `id` is the pull request's first child ID (`ids.Child(seq, 1)`: issue and pull IDs are separate kinds on GitHub), `node_id` the pull request's (`PR_…`, observed). `pull_request` has `url`, `html_url`, `diff_url`, `patch_url` and `merged_at`. `comments` is the issue comments; `reactions` the rollup, as on a comment; `closed_by` the closer or merger (`null` while open, again after a reopen). `assignee` is 2022-11-28 only. The list item equals the single GET (observed). Constants: `state_reason` `null` (observed on every pull request, closed and merged included), `type` `null`, `issue_field_values` `[]`, `performed_via_github_app` `null`.
- **`Last-Modified`** on `issues/get` is `updated_at`; the list has none (observed).
- **Parameters.** `state` `open` (default), `closed` or `all`; anything else is a 422 `Validation Failed` with `errors: [{value, resource: "Issue", field: "state", code: "invalid"}]` and the docs URL `https://docs.github.com/v3/issues/#list-issues`. `sort` `created` (default), `updated` or `comments` (`totalCommentsCount`: issue comments, review comments and reviews with a body); `direction` `asc` or `desc` (default); an unknown sort or direction is ignored. `since` keeps `updated_at >= since`; a bad one is a 422 "The since parameter needs to be in ISO 8601 format". `creator` and `assignee` take a login (an unknown one is an empty list); `assignee=none` and `*`. `labels` keeps pull requests with every label named. `milestone` a number, `none` or `*`; a number with no milestone is the `state` 422 with `field: "milestone"`. `per_page` as everywhere. `type` is `none`, `*` or a type's name (card 093, believed). `mentioned` and `issue_field_values` are 501 (`mentioned`: GitHub's answers conflict, [issue lists](domain-issues.md#issue-lists)). The lists across repositories (`GET /issues`, `/user/issues`, `/orgs/{org}/issues`) are in [domain-issues.md](domain-issues.md#issue-lists); `issue_lists_exclude_pulls` ([consistency](consistency.md#issues-lists-and-pull-requests)) leaves pull requests out of all four. A private repository is a 404 to a non-member and to anonymous (observed).
- **Cursors, not pages.** GitHub's issue list pages by cursor in its `Link`: `after` on `next`, `before` on `prev`, and no `first` or `last`. The cursor is standard base64 of `cursor:v2:` and MessagePack `[key, issue id]` of the boundary row (the last for `after`, the first for `before`), the key being the sort's: milliseconds for `created` and `updated`, the count for `comments` (decoded from the capture). The new cursor replaces a sent one in place or is appended, the other cursor parameter is dropped, and `page` is set to the next or previous number alongside, though it is ignored when a cursor is sent. rels come as `next` then `prev`, each only when rows lie that way; an empty page has no `Link`. A request with only `page` is an offset as elsewhere.

Ties in `sort=comments` came back in an order with no rule (a declared divergence in the [replay](fidelity.md)); the twin breaks them by ID in the sort's direction.

## Media types

Cards 038 and 042. Every REST request's `Accept` is read ([`media.go`](../internal/github/rest/media.go)), so a consumer never gets JSON it didn't ask for. Each media range is read without its parameters (`charset`, `q`), case-insensitively. All of it was **captured** on the test org (2026-12-03, [`media-types`](../captures/20261203T115514Z-media-types), replayed by `mise run fidelity`) unless marked believed.

| Accept | The twin | `X-GitHub-Media-Type` |
| --- | --- | --- |
| None, `*/*`, `application/vnd.github+json`, `application/vnd.github.v3+json` | The default JSON | `github.v3; format=json` |
| `application/vnd.github.v3` | The default JSON | `github.v3` (no format) |
| `application/json` | The default JSON | `github.v3` (no format) |
| A preview, `application/vnd.github.<name>-preview[+json]` | The default JSON: previews are ignored | `github.v3; param=<name>-preview; format=json` |
| `application/vnd.github.v4+json`, `application/vnd.github+xml` | The default JSON (GitHub doesn't switch the representation) | `github.v4; format=json`, `github.v3; format=xml` |
| `application/vnd.github[.v3].diff` or `.patch`, on `pulls/get` | The pull request's diff or patch (below) | `github.v3; param=diff` |
| A diff or patch on another operation (`repos/get`, `pulls/files`, `pulls` list, `rate_limit`) | That operation's JSON | `github.v3; param=diff` |
| `application/vnd.github.sha` on `pulls/get` | The JSON | `github.v3; param=sha` |
| Nothing GitHub reads (`text/html` alone) | 415 `Unsupported 'Accept' header: 'text/html'. Must accept 'application/json'.`, `documentation_url` `https://docs.github.com/v3/media` | `unknown`, and no `X-GitHub-Api-Version-Selected` |
| `raw`, `text`, `html` or `full` (they add `body_html`, `body_text`), a param GitHub has never been seen to answer, a type the twin can't read | 501 `not implemented: media type <the type>` with the operation, as the route table's |  |

GitHub builds the media type header from the whole `Accept`: the version, every param of every GitHub range joined by dots (a preview's too: `param=squirrel-girl-preview.diff`, `param=diff.patch`), and the first `+json` or `+xml` as the format. It is on errors as well (a 404 under the diff type says `param=diff`), but not on a token's 304 or a 302; a bad token's 401 (from GitHub's edge) says `github.v3; format=json` whatever was asked. A diff or patch anywhere in the header wins, whichever range comes first (`application/json, application/vnd.github.v3.diff` is a diff), the first one named when both are (`diff, patch` serves the diff); the `Content-Type` of a text answer is the ranges as asked, joined by commas, plus `; charset=utf-8` (`application/vnd.github.v3.diff,application/json; charset=utf-8`). The gate comes after the credentials and the version, so a bad token or version gets its usual error first (captured for both). An operation the twin doesn't serve at all is its usual 501, so a diff or patch of a commit or a compare, which GitHub serves as text, is that 501.

### Diff and patch

`GET /repos/{o}/{r}/pulls/{n}` with `Accept: application/vnd.github.v3.diff` (`gh pr diff`) or `.patch` (`gh pr diff --patch`) is git's own text for the pull request's range, the same merge base and head as its files and commits (closed and merged ones keep theirs), written by [`gitmodel`](diffs.md#the-whole-diff-and-patch) and checked byte for byte against the git binary:

- **diff**: `git diff <merge base> <head>`: git's headers, renames with their similarity, `Binary files … differ`, and git's default inter-hunk context (not the files' patches' extra line).
- **patch**: `git format-patch --always --no-signature --stdout <merge base>..<head>`: one mail per commit, oldest first, `[PATCH i/n]` when there are several, merge commits left out, an empty commit kept with its headers only, no signature.
- **Headers**: `Content-Type` as above, `X-GitHub-Media-Type` as above, the pull request's `Last-Modified` (its `updated_at`), and an `ETag` of its own, so `If-None-Match` gives a 304 for the diff without matching the JSON. No `X-Twin-Omitted-Fields`. A 404 is the JSON one.

**Captured**: on the lab's `sandbox-a` #7 (27 files, 23,212 added lines, 1.2 MB: renames, binary files, CRLF, no newline at the end, an empty file, files past the per-file caps) and #8 (17 files, 66,598 lines of diff), the twin's diff and patch are **byte for byte** GitHub's, including git's abbreviation of object IDs (the twin's 7 characters match: the abbreviated IDs in `index` lines were identical at that size), and for the two-commit and four-commit pull requests' diffs (#9 and `sandbox-b` #3 and #4). Their patches differ only in the `Date:` lines: the commits GitHub made through its APIs carry a +11:00 offset the twin doesn't model (declared; [commit-date-offsets](../tasks/backlog/commit-date-offsets.md)). ETags: a diff, a patch and the JSON have an ETag each (an `If-None-Match` with one on another representation is a 200, as on the twin), and `If-None-Match` and `If-Modified-Since` on the diff are 304s; anonymous reads of a public repository's diff and patch are the same text. Before the lab, the text was also **observed** read-only on 35 public cli/cli pull requests (see [diffs](diffs.md)).

**Believed, and 501 rather than guessed:**

- **A binary file's patch.** format-patch writes a changed binary file as a `GIT binary patch`, zlib-deflated and base85-encoded. GitHub does (observed on cli/cli #12866), but its deflated bytes aren't local git's, and Go's zlib differs again, so the patch of a commit that changes a binary file is a 501. The diff shows binary files as git does (`Binary files /dev/null and b/x.pdf differ`).
- **The file limit.** GitHub refuses a pull request's diff of 300 files or more with a 406 (believed: "Sorry, the diff exceeded the maximum number of files (300)", as gh users report; not captured, the largest lab pull request has 27 files: [diff-file-limit](../tasks/backlog/diff-file-limit.md)), so the twin answers 501 from 300 files. **There is no line limit** at the sizes captured: #8's 66,598 lines were served whole, so the 20,000-line 501 of card 038 was removed.

**Recording**: [`scripts/capture/media-types.sh`](../scripts/capture/media-types.sh) (read-only, alpha and anonymous) reads the pull requests above and every variation in the table; the `media-types` scenario replays it, with 501s counted as not implemented where the twin doesn't serve a type GitHub does (a commit's and a compare's text, the body types).

## `Link` headers

Every paginated list links with the `/repositories/{id}/...` form, the request's query kept: `pulls`, `pulls/{n}/{files,commits,reviews,comments}`, `pulls/{n}/reviews/{id}/comments`, `pulls/comments`, `issues/{n}/comments`, `issues/comments`, `labels` and the reactions (observed for all but the reactions, which are believed), and the alias routes serve them. `requested_reviewers` has no `Link`.

## Sorts and the deep-page cap

Captured by `pr-orders` (2026-12-02, `scripts/capture/pr-orders.sh`) and replayed for both sandboxes:

- **`sort=popularity`** orders by `comments`, the issue comment count: on `sandbox-a` #2 (8 in `totalCommentsCount`, all review comments and reviews) sorts with the 0s, and the 0s and the 1s (#1, #4, #5) break their ties by ID in the sort's direction. Page 2 without a `direction` continued ascending, so `asc` is the default, as the docs say for every sort but `created`. No pull request had a reaction then, so whether reactions count is unseen (believed not: GitHub's docs say "the number of comments").
- **`sort=long-running`** gave exactly `created`'s order, both ways, on both sandboxes, and listed every pull request (all closed, a few days old). GitHub's docs say it keeps only those open more than a month with activity in the last month; the capture had none open, so the twin keeps every pull request (believed for open ones).
- **The deep-page cap**, on `issues/comments` (captured on `cli/cli`, which has more than 30000 issue comments; not replayed, since the lab doesn't hold it: `TestDeepPageCap` and `TestDeepPageWindow` test the rule): `per_page=1` pages 300, 301, 3000 and 30000 answer, page 1's `last` is page 30000 (page 300 at `per_page=100`), and page 30000 has no `next` or `last` though rows lie beyond it. `per_page=1&page=30001`, `page=100000` and `per_page=100&page=301` are a 422 `In order to keep the API fast for everyone, pagination is limited for this resource.` with `documentation_url` `https://docs.github.com/v3/#pagination`. The twin answers the 422 for a page that starts at or past row 30000, and otherwise counts at most 30000 rows for the `Link` and returns none past the 30000th. Believed: the rule for a `per_page` that doesn't divide 30000 (`per_page=7&page=4286` answers, with 5 rows), that the 422 comes however few rows the list has, and that the other comment lists have no cap (not captured).
- **`pulls` has no such cap**: `cli/cli`'s `pulls?state=all&per_page=100&page=1000` is a 200 with no rows, `prev` and `last` at page 50 (its last) and `first`, which the twin already did.

## Believed, not observed

The caps of 250 commits and 3000 files; label order; the reactions lists' `Link` form; `since` on the per-pull-request lists beyond the repository-wide ones; Accept lists ([media types](#media-types)).

## Decisions

- **One read per list, shared with GraphQL.** `prproj.Reader` grew `PullIssueComments`, `RepoIssueComments`, `PullReviewComments` and `RepoReviewComments` (with `CommentQuery`: sort, direction, `since`), and the GraphQL connections use the same queries keyed on `created_at`; nothing is queried twice.
- **A path ID that isn't under the path is a 404**, checked after the read, so a review or comment can't be reached through another pull request or repository.

Issue comments carry `performed_via_github_app` (`null`: no App comments through the API; a bot's comment answers not implemented rather than guess its App) and `minimized` (`null`: nothing minimises a comment), as GitHub sends them (observed). `pin` is sent always since card 094 (null while unpinned), and `minimized` is `{reason}` once a comment is hidden ([issue comments](domain-issues.md#issue-comments)).

## Writes

`PATCH /repos/{o}/{r}/pulls/{n}` (`pulls/update`, [`service_pr_write.go`](../internal/github/rest/service_pr_write.go)) is a command handler ([event log](event-log.md#writes)) on the events a seed tells: a changed `title` or `body` is one `pr_edited`, then `state` `closed` on an open pull request is `pr_closed` and `open` on a closed one `pr_reopened`, appended together at one second. Who may is the domain's rule: the author or someone with write. The 200 is the pull request exactly as `pulls/get` reads it straight after, in both API versions.

- **Captured** (`pr-bumps` 021, 029, 367 and 375; the cleanup closes of `ties`, `edges`, `diffs`, `diff-lines`, `merge-gate`, `push-lag`, `review-extras`, `review-decision`, `forks` and `graphql-shape`): the author's retitle, body edit, close and reopen, and an admin's close, each a 200 with `pulls/get`'s keys, `X-Accepted-OAuth-Scopes: ""`, no `Last-Modified` and no `Deprecation` in 2022-11-28. `TestPullUpdateContract` checks the twin against capture 021 and the pinned description's body properties and documented responses (200, 403, 422).
- **Believed**: a field sent at its current value, `{}` or no body appends nothing and bumps nothing (as `issues/update` is captured to); `state: closed` on a merged pull request changes nothing (its REST state is `closed`); an archived repository is the 403 the other writes give.
- **Not implemented** (501, naming it, appending nothing): a `base` other than the current one (GitHub records a `base_ref_changed` event the twin's timelines don't model yet), a `maintainer_can_modify` other than the current value, a body the generated decoder refuses (`state` outside its enum, a non-string `title`, `body: null`), and every refusal, as no capture shows GitHub's answer: another user's pull request without write, an empty title, reopening a merged pull request or one whose head branch is gone or that another open pull request duplicates. An installation token's write is not implemented, as for the issue writes.

`POST /repos/{o}/{r}/pulls` (`pulls/create`, [`service_pr_create.go`](../internal/github/rest/service_pr_create.go)) is a command handler on `pr_opened`. `head` is a branch of the repository, or `owner:branch`: the repository's own owner names the repository itself (believed), any other owner that account's fork in the base's fork network, found by walking the network from its root (captured: `forks` 017, `ghtwin-admin:branch`). `title`, `body`, `draft` and, for a fork, `maintainer_can_modify` are the event's; who may is the domain's rule (write for a head in the repository, read on the base and the fork for a fork's). The 201 is `pulls/get`'s body straight after, with its API URL in `Location`; the test merge is pending in it, so `mergeable` is null and `mergeable_state` `unknown` while the consistency delay runs.

- **Captured** (the 201s of `pr-bumps` 008, `review-decision` 007, `bump-timing` 006, `ties` 005, 008 and 011, `edges` 005, `diffs` 052, `diff-lines` 035, `merge-gate` 007, `push-lag` 005, `merge-ok` 007, 039 and 062, `review-extras` 005, `forks` 017 and `graphql-shape` 008): `pulls/get`'s keys, `Location`, `X-Accepted-OAuth-Scopes: ""`, no `Last-Modified`, `body` null when none was sent, and `created_at` 0 to 2 s before the `Date`. `TestPullCreateContract` checks the twin against 008 and 017 and the pinned description's body properties, required fields and documented responses (201, 403, 422).
- **Believed**: `owner:branch` with the base's owner is the repository itself; an archived repository is the 403 the other writes give; a missing `head` or `base` is the decoder's 422 naming it, as for every write.
- **Not implemented** (501, naming it, appending nothing): `issue` (converting an issue), `head_repo`, a fork's pull request without `maintainer_can_modify` (GitHub's default for it isn't captured), `maintainer_can_modify: true` on a head in the repository, a head owner with no fork in the network or more than one, and every refusal: no title, a branch that isn't there, no commits between the branches, an open pull request already joining them, and opening without the right to. An installation token's opening is not implemented, as for the other writes.

`POST` and `DELETE /repos/{o}/{r}/pulls/{n}/requested_reviewers` (`pulls/request-reviewers`, `pulls/remove-requested-reviewers`, [`service_pr_reviewers.go`](../internal/github/rest/service_pr_reviewers.go)) are command handlers on `pr_review_requested` and `pr_review_request_removed`, one per user or team (the payload's `reviewer` or `team`), the users in the order sent and then the teams, all or none. Who may, and who may be asked, is the domain's rule: someone with write asks a user who can see the repository and didn't write the pull request, or a team of the repository's organisation that they can see and that has a grant on the repository (its own or a parent's). The answer is the pull request as `pulls/list` shows it (`pull-request-simple`), with `Location` on the 201; `requested_reviewers` and `requested_teams` on every pull request read, the list, GraphQL's `reviewRequests` (a `User` or a `Team`) and the issue's events (`requested_team` for a team) read the same rows. A team's request is listed to whoever may see the team.

- **Captured** (`pr-bumps` 101 and 109, `graphql-shape` 009, 010, 012 and 068): alpha asking bravo (201) and taking it back (200), alpha asking bravo and a closed team with read together (201, then bravo listed before the team, the team as `team` with `permission: "pull"` and `parent`), `pull-request-simple`'s keys, `X-Accepted-OAuth-Scopes: ""`, `Location` on the 201 only. `TestPullRequestReviewersContract` checks the twin against 101 and 109, and `TestPullRequestReviewersSpec` the pinned description. `gen` drops the request body's `anyOf` of `required: [reviewers]` and `required: [team_reviewers]` (`dropRequiredOnlyChoice`), which ogen can't generate; the handler checks it.
- **Believed**: a login or slug sent twice is one request, in the user's or team's own case; a team needs a grant on the repository, and the caller must see it (a secret team only its members and owners); a team's request is hidden from those who can't see the team, and a deleted team's request goes with it; only a removal takes a team's request back (whether a member's review does is to capture); a missing `reviewers` on the removal is the decoder's 422, as for every write; an archived repository is the 403 the other writes give.
- **Not implemented** (501, naming it, appending nothing): a body naming no reviewer, and every refusal: a login that is no user, the author, a user who can't see the repository, a slug that is no team the caller can see, a team without access, a user or team already asked, removing a request that isn't there, and a caller without write (the description documents a 422 "if user is not a collaborator" with no body). An installation token's write is not implemented, as for the other writes.

To capture for review requests: the 422s for the author, a non-collaborator (a reader of a public repository) and an unknown login, asking someone already asked and removing someone not asked (no-ops or refusals?), an empty `reviewers`, a reader asking, the order of several users and teams asked together, a team's removal, a secret team, a team without access, whether a member's review clears the team's request, and a team request's issue event.

To capture for the create: the 422s for no commits, a duplicate, a missing branch and no title, a reader opening from a branch of the repository, `head_repo` on an organisation's fork, the default of `maintainer_can_modify`, and an opening from an issue.

To capture: the 403 for a reader editing someone else's pull request, the 422s for an empty title, a bad `state`, reopening a merged pull request and a deleted head branch, a base change (its 200 and its `base_ref_changed` event), `maintainer_can_modify` on a fork, and a 404.

## Deferred

In [`tasks/backlog/rest-pull-request-extras.md`](../tasks/backlog/rest-pull-request-extras.md): `rebaseable`, and `stack`. Plain issues are the issues domain, not modelled.
