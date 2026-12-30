# Fidelity replay

> How the twin is scored against real GitHub with no token: captures normalised into recordings, replayed over HTTP against a lab world, compared value by value, and every divergence explained by "not implemented" or a declared root cause.

The [raw captures](raw-captures.md) hold what real GitHub answered the test org. The replay asks the twin the same questions, in the same order, at the same simulated moments, and compares every value. It needs no GitHub and no token: the captures are in the repository.

```mermaid
flowchart LR
  c[captures/run-scenario] -- normalise --> r[recordings/scenario.jsonl]
  l[lab story] -- seed --> t[twin, simulated clock]
  r -- each step, reads and writes --> t
  t -- response --> m[match against placeholders]
  r --> m
  m --> d[divergences]
  d --> x[not implemented, or a declaration]
  x --> s[fidelity per area, reads and writes, causes, unexplained]
```

## Running it

    mise run fidelity                         # the report; fails on anything unexplained or stale
    go run ./cmd/fidelity diff SCENARIO       # every divergence of a scenario, explained or not ("!" if not)
    go run ./cmd/fidelity diff all            # every scenario's, in one replay
    go run ./cmd/fidelity diff SCENARIO STEP  # one step's, with the twin's body
    go run ./cmd/fidelity declarations        # every declaration with the steps it explained ("~" if it names none)
    go run ./cmd/fidelity coverage [DIR...]   # milestone 1's operations not recorded in both versions, and which the captures in DIR call
    go run ./cmd/fidelity record              # rewrite the recordings that changed (part of mise run gen)

The full `go test ./internal/fidelity/` run (including `mise run verify`) replays every scenario in `TestReplay` and checks that recordings still match the raw captures. The short loop (`mise run check`) skips the full replay.

### Whole requests and regressions

The value score weights a large response more heavily than a small one. The whole-request counts weight each replayed step once, including expected errors:

- **Exact**: no divergence after normalisation and no unsupported response or pruning. This does not mean byte equality.
- **Including allowed differences**: exact plus steps differing only for [accepted causes](milestones-scope.md#how-a-milestone-is-scored). A declared but fixable difference still fails this test.
- **Unsupported or pruned**: a 501, a GraphQL field the twin declined or the replay removed, or a recorded field missing because the twin declared it unimplemented. Count the original request, even if a reduced query succeeds. This is a subset of non-matches, not every reason a request can differ.

`TestReplay` compares unsupported **step identities** with [the baseline](../internal/fidelity/testdata/unsupported.txt). A newly unsupported step needs review even if a different step is fixed, or the value-level divergence is explained. To update it after fixing a gap or adding captures, run `go run ./cmd/fidelity unsupported > /tmp/unsupported.txt`, diff that against the baseline, inspect changed steps with `fidelity diff SCENARIO STEP`, and copy only after review. Do not refresh it in code generation. The baseline is per request, not a guarantee against a second missing field in an already unsupported request.

A series of matching exchanges need not make a working client. The ordinary HTTP tests in `internal/server` separately exercise cursor pagination and nested metadata, and follow download links with outbound traffic forbidden. These are workflow regression tests, not GitHub evidence.

## Recordings

A recording, `recordings/<scenario>.jsonl`, is one capture normalised. Its first line is a header (`recording`, `capture`), then one step per exchange: the capture file's number and name, the **cause** (the text of the last `note` before it), the persona, whether it's a `read` or a `write` (any method but GET, or a GraphQL mutation; a POST to `/graphql` that isn't a mutation, such as validation's malformed bodies, is a read), `at` (GitHub's `Date`, the moment it answered), the request and the response. A step sent to a package registry also has its `origin` ([below](#a-registrys-exchanges)); one with none was sent to the API.

Recordings are generated, never edited. A capture that looks wrong is re-captured, or raised with the human.

A recording carries no version of the normaliser. It is fresh when it is, byte for byte, what the normaliser makes of its capture now, and that is checked wherever one is read: the replay, the report and the coverage counts refuse a recording that isn't (`recording is stale`), and `TestRecordingsAreFresh`, part of `mise run check` and `verify`, names every stale one at once. `mise run gen` rewrites the ones that changed, so a card that changes the normaliser bumps nothing by hand. A skipped scenario's recording, if it has one, is left as it was last written and is never read; `recordings/` holds no file that isn't a scenario's.

## Normalising

Values GitHub chose become placeholders `{{class:key:tag}}`, numbered by first appearance across the whole capture:

| Class | What |
| --- | --- |
| `id` | A number under `id`, `*_id`, `databaseId`, `*DatabaseId`; also each known ID's digits inside a string (URLs, `Link`) |
| `node` | A string under `id`, `node_id`, `*_node_id` that looks like a node ID; the tag is its prefix (`PR`, `IC`), or for a legacy ID (`MDQ6VXNlcjE=`, base64 of `04:User1`) `legacy-` and its type (`legacy-User`), which the twin's value must also be; a legacy ID's insides are never searched for IDs |
| `sha` | Any 40-hex string, whole or inside a string |
| `time` | A timestamp; the key is its **dense rank** among every moment in the capture (ties share a rank), the tag its format (`iso`, `iso-ms`, `http`) |
| `cursor` | A `cursor`, `startCursor` or `endCursor` |
| `date`, `request-id`, `int` | Format-only headers: `Date`, `X-GitHub-Request-Id`, the changing rate-limit numbers |
| `etag` | An `ETag`, keyed by its tag without `W/`, tagged weak or strong; in a recorded `If-None-Match`, the tag the twin last gave for it ([rate limits](rate-limits.md#replay)) |
| `ip` | The capture library's `<client ip>` redaction (any address matches) |

Requests get the same placeholders, so a request that sends back a GitHub ID, SHA, cursor, ETag or `Last-Modified` sends the twin's. A `per_page` or `page` value, and a `since` that is a timestamp, are kept as written, in the path and in `Link` headers alike: they are the request's numbers, not IDs, and binding a small one to an ID would rewrite it wherever that ID shows. A numeric `since` is still an ID (`/users?since=`, `/organizations?since=`); one that is no known ID but one less than a known one becomes `{{id:K:pred}}`, sent and matched as that ID minus 1 (`/users?since=` alpha's ID minus 1, to list from alpha). `GET /meta`'s body is GitHub-wide constants (keys, address ranges, host names), so only its `<client ip>` redactions become placeholders: its digits are never IDs, though many spell one, such as `pipelinesghubeus2`. The request ID a message quotes ("please include the request ID CE8C:1AE56A:...") is a `request-id` placeholder, format only, as the header is. A SHA in a request body that an earlier answer gave becomes its placeholder, as one in a path does, so a ref made at main's tip is made at the twin's tip; a SHA no answer gave, one the client worked out, stays as sent. A SHA a request sends before any answer gives it, one the capture made up (`git-rest`'s `0123456789abcdef...` for an object that doesn't exist), stays as sent in the path, the body and the answers that quote it, so the twin is asked about the same SHA. A user's noreply address (`<id>+<login>@users.noreply.github.com`) in a request body, once an answer has given that ID, becomes the twin's address for that user. A string under `color`, `client_id`, `temp_clone_token` or `documentation_url` is kept as GitHub wrote it: a colour, an App's client ID, a random clone credential and a documentation URL hold no ID, though their digits may spell one (the 3 of `https://docs.github.com/v3/search` is the API's version, not GitHub's account 3). A number in a request's path is bound to an ID only once an earlier answer has given that ID: a request can't send back what GitHub hasn't said yet, so `org-users` 022's `organization-roles/1`, sent before `GET /users` gives mojombo (user 1), is the request's own 1, and `issues-rest` 062's issue 6 a number. `content-length` and `x-github-edge-region` are dropped. A capture that already contains `{{` fails loudly.

### A registry's exchanges

A capture can mix the API, the container registry (`https://ghcr.io`) and the npm registry (`https://npm.pkg.github.com`). The URL says which, and the step's `origin` is `container`, `npm` or nothing. A URL on any other host is an error, unless a registry's `Location` led there: it is then that registry's step.

Nearly all a registry says is what somebody pushed, so its rules (`normalise_registry.go`) are the reverse of the API's: everything is kept and compared by value, but for this.

| Placeholder | What |
| --- | --- |
| `{{token}}` | The registry token `/token` gave. In a request, `{{token:12}}` is the one step 12 gave |
| `{{credential}}` | In a request, the persona's own GitHub token. For `Basic` it is the password |
| `{{signed}}` | The parts of a redirect's `Location` that aren't its scheme or a digest, its host and ticket among them; and the query of an upload's |
| `{{upload:1}}` | An upload session's ID, in `Docker-Upload-UUID` and `Location`: a bijection, as IDs are |
| `{{location:12}}` | In a request, the URL that step 12's `Location` gave for a download or an upload, before what the client added to its query |
| `time`, `etag`, `date`, `request-id` | As the API's, for GitHub's own: a packument's `modified` and `time`, `Last-Modified`, and an `ETag` that isn't a digest's |

- **A digest is content**, over the API too: `sha256:…` is never searched for IDs. So is npm's `shasum`, which the API's rules would take for a commit's SHA, and a date in an image's config.
- **`Content-Length`** is kept for a `HEAD` of what a digest names, which says its size nowhere else.
- **A redirect's host isn't compared**, as the twin's downloads are [on its own origin](packages.md#where-blobs-come-from). A capture should follow the redirect, for the bytes to be.

What a capture has to write down for this:

| In | Write |
| --- | --- |
| A request's `authorization` | `Basic <alpha token>` or `Bearer <alpha token>` for the persona's own, `Bearer <an invalid token>` for `invalid`'s, and `Bearer <the token of 012>` for what exchange 012 gave. Nothing, if nothing was sent. Anything else is refused, without repeating it |
| A request's `body` | Its text as a JSON string, or `{"base64": "…"}`. Never parsed: a manifest's digest is of its exact bytes |
| A ticket or a token | Any stand-in, the same one in the `Location` and in the URL of the request that follows it |

The replay serves the registries' origins beside the API's, for a recording that uses them, at GitHub's addresses as far as the twin can tell. A 501 in a registry's shape is "not implemented" like the API's. So is a step that can't be sent because the one that should have given its token or `Location` was a 501.

**The seed.** A scenario with `Packages` set replays against the lab with packages told on top (`lab/packages.go`): one for each way of being read, and tokens with the packages scopes. The test org has none of them: they are what a capture reads and no API can make. Tell there what the organisation held when a capture began. What the capture itself pushes needs no act. If a chapter tells it for later captures' sake, the replayed request claims its event as a REST write does ([writes](#writes)).

**The synthetic recording.** `internal/fidelity/testdata/synthetic/registries.jsonl` is made by a test from the twin itself, and replayed against another one with other tokens, tickets and sessions. It exercises all of this and is evidence of nothing. Its header says `synthetic`, and whatever scores or counts recordings refuses one that does. `SYNTHETIC=write mise run t -- ./internal/fidelity -run TestSyntheticRecording` makes it again when the twin's answers change.

## Replaying

Each recording replays against **one fresh twin**, seeded with the [lab world](#the-lab-world), with a clock that only it moves. Before each step the replay sets the clock to the step's `at` through `POST /__control/clock` (it never moves back). **Writes are sent too**, as the recorded persona at the recorded time, and compared like reads ([writes](#writes)). Each persona sends its lab token, with the persona's real scopes and gh's client ID; `anon` sends none, `invalid` a token the twin doesn't know. The replay never follows a redirect (a 302 is compared as the twin's answer) and refuses any host but the twin's own origins, so it can't call GitHub through a URL the twin wrote. A request body the capture kept as a string, because it wasn't JSON, is sent as it was.

**Matching.** A shared binder carries what each placeholder stood for through the recording:

- `id`, `node` and `sha` must be a **bijection**: one of GitHub's IDs is always the same twin value, and two never share one (`identity`).
- `time` must keep GitHub's **order**: equal ranks equal times, lower ranks earlier times (`order`). Exact values are never compared, so same-second ties and "this bumped `updatedAt`" are checked, but not the second it landed.
- A moment that didn't fit, read again later with the same twin time, is a **repeat**: it still counts, but is explained exactly when its first divergence is. So a declaration names the step where a lag first shows, not every later read that shows the same moment.
- A list with the same items (by IDs already bound) in another order, where each moved item shares a created or updated moment (or, in a search by best match, its score: best match ranks by score; a request with any other `sort` orders by that key, so an equal score ties nothing) with the one in its place, is put in GitHub's order first: each move is one `tie-order` divergence, and every field is then compared item by item. A declared tie order can't hide a missing item or a wrong field.
- A twin list holding every item of GitHub's and more (an item GitHub hides, such as a flagged account's comment) is matched the same way: GitHub's items in GitHub's order, each item's place counted among GitHub's items only, then the twin's others, each one `extra`. So one extra item is one divergence, and doesn't shift every item after it into a positional comparison.
- Format placeholders check the format only (`format`).
- Everything else is compared exactly (`value`, `type`), with fields `missing` from or `extra` in the twin's answer, and every recorded header. Comma-separated header values compare with their whitespace normalised. A body that isn't JSON (a pull request's diff or patch, a raw blob) is the string the capture kept, compared as one value; the capture replaced bytes that aren't UTF-8 with U+FFFD, so the twin's are replaced the same way before comparing.

Each recorded value counts as one comparison, and a missing object counts every value in it. **Fidelity** is the share of compared values that matched.

**Not implemented.** A divergence under something the twin says it doesn't implement is explained by it:

- REST: a 501 names the operation; `X-Twin-Omitted-Fields` names top-level fields the twin leaves out (`fields.txt`).
- GraphQL: each `NOT_IMPLEMENTED` error explains divergences under its path (and above it, when a non-null field bubbled up). The replay then asks again **without** those fields, removing any selection left empty and unused variables, and compares that answer, so one unimplemented non-null field (`PullRequest.mergeStateStatus`) doesn't hide the implemented fields beside it. When nothing would be left to ask (every root field unimplemented), it doesn't ask again.

## Writes

Every recorded write (any method but GET, or a GraphQL mutation) is sent to the twin like a read, and its answer compared the same way. A write the twin doesn't implement answers 501 "not implemented" (a REST route, or GraphQL's `NOT_IMPLEMENTED`), which explains every value of the step, and the state a later read sees is still GitHub's because the lab story tells the event. An implemented write is made by the twin instead, and the lab stops telling it. For that, a lab act stands at the `Date` of the recorded 201, 200 or 204 (GitHub's `created_at` may be seconds earlier: about 3 s for a repository), so the write takes the act's place in the order. The replay sends every step at its `Date`, except a repository's creation over REST, which it sends the twin's [set-up delay](consistency.md#repository-set-up) earlier (`sentAt`): GitHub answers one only once the set-up is done, so no recorded read comes during it. There the harness moves, not the twin, on a believed rule, so the report lists those steps under `sent early`.

Ownership that isn't one act for one step:

- `issues/update` claims only the events no other operation's act tells (`issue_edited`, `issue_closed`, `issue_reopened`, `issue_reason_changed`, `issue_type_changed`, `issue_milestoned`, `issue_demilestoned`): its labels, assignees and a pull request's edit, close and reopen are also `issues/add-labels`', `issues/add-assignees`' and `pulls/update`'s.
- `pulls/update` claims `pr_edited`, `pr_closed` and `pr_reopened`. `graphql-shape`'s three earlier, unrecorded runs (#12 to #14) are acts of the `setup` chapter, so the replay keeps them. GitHub dates the PATCH a second before its `Date` (`declarations_pr_update.go`).
- `pulls/create` claims `pr_opened`. GitHub stamps the opening up to 2 s before its `Date`, so the twin's mergeable window ends later for one read (`pr-bumps` 010, `merge-gate` 009), and `merge-ok` 062's `pushed_at` shows the contents write's second (`declarations_pr_create.go`).
- The throwaway repositories' deletions in `git-rest` and the issue scenarios (their scripts' EXIT traps) weren't recorded; they come after each recording's last step, so leaving them out changes nothing a step reads.

**How a lab act and a step find each other.** The link is the event the write causes, not a number written beside each act:

- An implemented write operation has one row in the [operations table](../internal/github/optable/optable.go): the operation (REST's `operationId`, or `Mutation.field` as `fields.txt` has it) and the **event types its handler appends**. Do not list an unimplemented operation.
- The lab tells its acts as before, and `lab.NewPlan` records which events each act caused. For a scenario's replay, `Plan.Without(scenario, claimed)` leaves out an act only when **all** its events are claimed. An act with an unclaimed event stays whole; setup acts and other scenarios' chapters stay.
- Most event types still use type-wide ownership, narrowed to operations sent by the recording. `review_submitted` is source-aware: the explicit capture-derived attribution in `lab/review_sources.go` identifies each act by chapter and lab time, and only its own operation can claim it. This distinguishes creating a submitted review from submitting a pending review, standalone review comments and replies, all of which use that event type. A missing or ambiguous attribution fails lab construction. When adding a review act, attribute its source from the capture; when implementing one of these operations, add its effects only after implementing it. `pulls/create-review` is implemented and claims its own acts (and `review_started`, whose only lab acts are `review-extras`' two POSTs without an event), `pulls/submit-review` claims its one (`review-extras` 024), `pulls/create-review-comment` its two (`review-extras` 038 and 052), and `pulls/create-reply-for-review-comment` its one (`pr-bumps` 247). `review_dismissed` uses type-wide ownership: `pulls/dismiss-review` is the only operation that appends it, and each replayed recording that sends it (`pr-bumps` 351, `review-decision` 088, `review-extras` 106) has exactly one lab act of the type; likewise `review_deleted` for `pulls/delete-pending-review` (`review-extras` 079), and `review_comment_edited`, `review_edited` and `review_comment_deleted` for `pulls/update-review-comment`, `pulls/update-review` and `pulls/delete-review-comment` (`pr-bumps` 271, 279 and 303; the GraphQL mutations that append them are sent by no recording). `pulls/merge` claims `pr_merged` type-wide: the lab's four merges (`merge-ok` 021, 046 and 064, `pr-bumps` 388) are the recorded PUTs, `merge-gate`'s merges are all refused, and `merge-ok` 034's second merge appends nothing. GitHub's merge commits are signed, so the lab's SHAs are the twin's own, and later lab acts (a branch created at `main`, contents writes) name them; a merge commit's SHA depends on its second, so the lab's merges stand at the responses' `Date`s, a second after GitHub's `merged_at`, where the replay sends the PUTs.
- The replay sends the step, so the handler appends the same event, stamped with the clock's now (the step's `at`) and the persona's actor, in place of the lab's.

**Why the replay feeds the lab in between.** Events refer to what they create by sequence number (a comment's database ID), and the twin numbers events as it admits them. The seed without an act keeps the IDs of the full telling, so the live write must take that act's place in the order. When a scenario has an act left out, the replay holds back every seed line dated after the first step and appends it through `POST /__control/events` when the clock reaches it (`World.Feed`): lab events and the twin's own writes become one stream in time order. A read sees every line up to its second; a write comes before the lines of its own second. A scenario with nothing left out keeps the scheduled seed (appending costs the twin a rehearsal each).

**What fails loudly:**

| Mistake | What happens |
| --- | --- |
| The twin implements a write but its row has no events, or a mutation has no row | The table doesn't load, or `TestWriteEffects` fails: the lab would tell it as well (a double) |
| A row for a mutation the twin doesn't implement | `TestWriteEffects` fails: the lab would leave out acts nothing replaces |
| A line, but the server still answers 501 | the replay fails at the first step, naming the operation (`World.Implements`). A step whose request asks for something the write still refuses by name is listed in `RefusedWrites` (`writes.go`) with why; it fails too once the twin answers it, so the list can't go stale |
| A line with the wrong event type, so the lab still tells it | the twin refuses the second one (a lock already locked), shown as an unexplained status divergence or a failed feed |
| The write lands elsewhere in the order than its act (its act's time isn't the step's, or another act of that second precedes it), or isn't made | the events that refer to what it moved are refused when fed, and the replay fails with the twin's refusal |
| A later act needs something the left-out act made (a comment edit after a comment's creation) | the same, if that write isn't implemented too: implement a chain together |

`TestWriteMovesToReplay` shows it with `pulls/request-reviewers` and `pulls/remove-requested-reviewers`, taking them away again with a wrapper that answers them 501 as the route table would: without their lines and served 501 the requests' steps are explained by their 501s; with their lines and the twin's handlers they are sent, match on status, and every read diverges exactly as before; told and sent, the lab's act a second later is refused and the replay fails naming it; left out and answered 501, the replay fails naming the operation.

A write whose request needs an ID an earlier unimplemented write was meant to give (a reaction to delete, after the reaction's creation answered 501) can't be built. The replay asks with 1 for it: if the twin says "not implemented" for that too, the step is explained by it; anything else is an `unbound` divergence, as for a read.

**Reads and writes are scored apart.** The report prints reads and writes under the total, and per scenario, and each milestone's value line says how many of its values were writes.

## Declared divergences

`internal/fidelity/declarations.go` and the `declarations_*.go` beside it list the divergences accepted for now, each with a **root cause**, a reason, and where the fix is tracked. A declaration matches by scenario, steps (or from a step on), a glob on where (`|` separates alternatives), and kind; and, for a cause of some operations only, a glob on the request (`Request`, less any `NotRequest`), and for one of the values GitHub filled in, only where GitHub's wasn't `""` (`GitHubSent`). Explained divergences still count against fidelity; they just don't fail. A declaration that explains nothing is **stale** and fails, so the list can't outlive the twin's bugs. The files give every cause's reason; the main ones:

| Cause | Tracked in |
| --- | --- |
| GitHub repeats `X-OAuth-Client-Id` on pull request reads, inconsistently | [server](server.md#token-scopes) (nothing to fix: no rule fits) |
| `ghtwin-charlie` is flagged: lower limits on the minor rate-limit resources, its invitation hidden from `pendingMembers`, a public repository's stargazers and subscribers 404 to it | [test org](test-org.md) (nothing to fix: no new accounts can be made) |
| GitHub's rate-limit counts include traffic outside the capture, in two sharded counters | [rate limits](rate-limits.md#windows-observed) (nothing to fix: the twin counts its own requests) |
| A token's weak or strong ETag where no rule fits (two of 319 `issues/get` reads weak, admin's one `pulls/list` read strong; the rest are modelled); `Last-Modified` lagging `updated_at`; Go drops `Content-Type` from a 304 | [rate limits](rate-limits.md#conditional-requests-observed) (the ETags: nothing to fix, no rule fits) |
| GitHub's repository `size` (and an organisation's `disk_usage`) is its storage on disk, which the twin can't derive; the value is declared, its type compared (`repoDeclarations`), on the repository itself (its read, create, fork and update, `parent` and `source`), the repository lists and a pull request's `head.repo` and `base.repo` only: a file's, README's or blob's `size` is bytes, which the twin must match | [REST organisation](rest-organisation.md) (nothing to fix: no content-based rule gives it) |
| A private repository's `temp_clone_token` is random on GitHub (`causeGitHubRandom`); the twin's is stable per viewer. Declared only where GitHub sent one (`GitHubSent`): a public repository's is `""`, which the twin must match | [REST organisation](rest-organisation.md) |
| The milestone an issue left is bumped a second after the issue's own bump (a sub-second timing), and `Repository.issue(number:)` still answers a transferred issue's old number two seconds after the transfer | `declarations_095_labels.go`; [labels and milestones](domain-issues.md#labels-and-milestones) |
| GitHub's issue search found only bravo's issues of the lab repository (admin's are read by `issues/get` and listed by `GET /issues`), its GraphQL search counted six issues and listed none, the label search's order among equal scores follows no rule, and the issue bravo opened carries the twin's assignee and a rocket GitHub hides | `declarations_098_search.go`; [issues: search](domain-issues.md#search) |
| GitHub's sub-issue and dependency answers carry issues the replay's state differs from (bravo's refused assignment and close, a flagged account's hidden comments and reactions, the repository's `open_issues` and `size`), and the lab repository's `updated_at` moved once with no write that bumps it (`issues-rest` 569) | `declarations_097_links.go`; [sub-issues, dependencies and pins](domain-issues.md#sub-issues-dependencies-and-pins) |
| GitHub hides the reactions of the accounts it flagged (charlie, and admin by the look of it) from every list and count, hides admin's assignment from other readers, refused bravo's check of admin against an issue, and stamped a comment's `created_at` a second before the issue's `updated_at` where the replay ties them; the normaliser leaves node IDs in a refused variable's value | `declarations_096_people.go`; [assignees and reactions](domain-issues.md#assignees-and-reactions) |
| Asynchronous writes beyond the modelled delays: a force push's `pushed_at` read late, writes straddling a second; the lagging sort key | [consistency](consistency.md#evidence-and-what-isnt-modelled) |
| GitHub's `mergeable` window after a push varies, and reads inside the second it flips | [consistency](consistency.md#the-push-lag-captured) (nothing to fix: the lab's 1 s fits the most reads) |
| GitHub hides the comments of the accounts it flagged (charlie, and by the evidence admin) from everyone else and leaves them out of counts | `declarations_094_comments.go`; [issue comments](domain-issues.md#issue-comments) (nothing to fix: no account can be made to test it) |
| GitHub numbered comments sent in parallel in an order the capture doesn't record (ties, edges), which also hides whether same-second comment lists follow a rule (the old tie-order declaration went stale) | [replay-parallel-arrival](../tasks/backlog/replay-parallel-arrival.md) |
| GitHub sent `pin` on issue comment reads only from 2026-12-03 | `declarations_094_comments.go` |
| A plain issue's `updated_at` didn't move for a comment's edit or delete | [issue-write-unknowns](../tasks/backlog/issue-write-unknowns.md) |
| GitHub's first users (`mojombo`'s public repositories, gists, followers and following): the lab tells their profiles, not their histories | `declarations_049_milestone1.go` (nothing to fix: GitHub's world beyond the test org) |
| GitHub's best-match order among equal search scores follows no rule (`org:ghtwin-lab` gives none of ID, name, created, pushed or size order); the items are compared in GitHub's order | `declarations_071_search.go`; [REST organisation](rest-organisation.md#search) (nothing to fix: no order to copy) |

### Scoping a declaration

A declaration explains only what it was written for. Anything else it matched would be a bug reported as 0 unexplained.

- **Name the steps** (`Steps`, or `FromStep` for a cause that starts mid-scenario): the steps its reason is about, with the `Where` and `Kind` the cause produces there. Such a declaration can only ever explain fewer steps, and when it explains none it is stale. A new bug at another step fails (checked by mutation: making reactions bump the PR's `updatedAt` leaves values unexplained).
- **A time or an order always names its steps** (`order`, `tie-order`). A timestamp out of order is what most of the twin's bugs look like, so no scenario-wide declaration may cover one. Name the step where it first shows: a later read of the same moment is a [repeat](#replaying), explained with its first.
- **No steps only when the cause is the value itself**, at every step that reads one: GitHub's storage `size`, a random or redacted credential, a budget's counts, a field GitHub hadn't rolled out. `AnyStep` says why, `Where` (and `Request`) names exactly that value, and never a neighbour the twin must match: a budget's `used`, `remaining` and `reset`, not its `limit`.
- **One cause each.** If narrowing a declaration leaves a value unexplained, that value has another cause: fix it, or declare it under its own.

`TestDeclarationsNameSteps` holds every declaration to this without a replay (`Declared.CheckScope`), and the report says how many name no steps. `fidelity declarations` lists each declaration with the steps it explained in this replay: the way to give one its steps, and to see what an `AnyStep` one reaches.

Causes several captures share (weak ETags, the `mergeable` window) are in `declarations_dec02.go`; the others in the file of what models them. Small ones left there: `merge_commit_sha` and `mergeable_state` moving with `mergeable`'s push timing (`forks`), a merge moving the base a second before `merged_at`, a deleted label's bump landing sooner than `updated_at_delay` (`new-repos`), and in `review-extras` GitHub's `review_comments` counter, a late bump, a `latestReviews` order and a node ID in an error message.

## The lab world

`internal/fidelity/lab` tells the `ghtwin-lab` organisation as [test-org.md](test-org.md) describes it, with the [story builder](base-world.md): the personas, the organisation and its settings, the four repositories, invitations and collaborators, then one chapter per writing capture (`pr-bumps`, `review-decision`, `bump-timing`, `ties`, `edges`, `diffs`, `diff-lines`, and from 2026-12-02 `merge-gate`, `push-lag`, `new-repos`, `merge-ok`, `review-extras`, `org-reads`, `forks` and, from 2026-12-03, `graphql-shape`, one file each), each act at the time GitHub's response gave. A contents API push is told at the repository's `pushed_at` after it (the commit's second or the response's `Date`), its commit dated as the response's commit. `org-users` only reads, but `GET /users`, `GET /user/{account_id}` and `GET /organizations` read all of GitHub, so its chapter tells the accounts they page through: GitHub's first users (`mojombo`, `defunkt`, `pjhyett`; mojombo's profile, as `GET /user/1` showed it, is told in the setup: `user_profile_changed` is a write's event, so an act of it in a capture's chapter would be left out of the replay), its first organisations, and the two strangers whose IDs fall between the personas'. `limits` and `scopes` only read, so they have no chapter; the setup carries the profile edits and plan `scopes` shows (bios, the org's description, real account times). It turns on GitHub's captured delays first (`updated_at_delay` 10 s, `mergeable_delay` 3 s, `mergeable_push_delay` 1 s, `push_visibility_delay` 2 s: [consistency](consistency.md)), so a read right after a review sees the stale `updatedAt` GitHub showed. It is separate from the curated `acme` base world. A write the twin has no event for is left out, with a comment, and its effect declared. Each chapter is named for its scenario (`lab.Chapters`), `setup` being the part no capture recorded.

The setup registers the lab's App `ghtwin-app-reader` (`lab/app.go`) a minute before its installation, installs it with the permissions it started with and widens them at the time the recordings saw, so `orgs/list-app-installations` and the installation's `permissions` compare. An App's `client_id` is kept as it is by the normaliser (like a colour), as its letters would otherwise be read as an ID.

**The App's credentials** (`org-apps`, 2026-12-09). The twin's App has the lab's own key (`lab.ReaderKey`, from `internal/appkey`), not GitHub's, which stays in 1Password. The persona that is the App as itself sends a JWT the replay signs at each step's time (`World.JWTs`), as the capture library made one: issued a minute before, expiring nine after, so no one token serves a whole replay. A persona that is one of its installation tokens sends the token the twin last minted in this replay (`World.Minted`: a 201 whose body has `token`), as the capture sent the one GitHub minted. The capture redacts the token GitHub sent, so `body.token` is declared (`causeRedacted`, nothing to fix: the capture never holds the value).

The gh CLI is checked against the same world separately, as a consumer: [gh against the lab](server.md#gh-against-the-lab-github-and-the-twin).

## Scenarios and scores

`internal/fidelity/scenarios.go` maps each scenario to its capture. `bump-timing` is not replayed yet (the delays it measured are what `updated_at_delay` models: [consistency](consistency.md)), nor `page-cap` (it reads `cli/cli`, which the lab doesn't hold; `edges` covers the cap). A scenario's `SkipPaths` leave out reads under a path the same way, step by step: `pr-orders` replays its sandbox reads and skips its 11 `cli/cli` reads (the deep-page cap, which `internal/github/rest`'s tests check instead), and the report says so.

`mise run fidelity` prints each scenario's score, reads and writes split, and the divergences by area and cause.

## Adding a scenario

1. Write a capture script ([raw captures](raw-captures.md)), with a `note` before each cause, and run it.
2. Add the scenario to `Scenarios()`, and a lab chapter named for it (`lab.chapters`) that tells its writes at GitHub's times.
3. `mise run gen`, then `mise run fidelity`. Fix the twin where it's wrong, with a test; declare the rest with a root cause and a backlog card.
4. Rules the replay confirms move from "believed" to "known" in the domain docs.

## Milestones

After the scenarios and causes, `mise run fidelity` prints a block per milestone ([milestones-scope](milestones-scope.md#how-a-milestone-is-scored)): the in-scope REST operations implemented (the operations table) and recorded in each API version, the in-scope GraphQL fields and mutations implemented (`fields.txt`), and the values of the scenarios whose `Milestone` is set, split into matched, not implemented, fixable, nothing to fix (`nothingToFix` in `internal/fidelity/milestones.go`) and unexplained. A milestone reads MET only when everything is implemented and recorded (including each in-scope GraphQL field and mutation selected in a recording) and nothing fixable remains. The operations table is the one source of truth for what is implemented: `GET /rate_limit` (`rate-limit/get`) is in it and served through ogen like the rest, so the scorer has no exceptions. Existing scenarios have `Milestone` 0 and aren't scored under one; their recorded requests still count towards operation coverage.

### Registry protocols

Milestone 8's block also has a line for each registry: the requests of its protocol that are in scope (`protocolRequests` in `internal/fidelity/protocol.go`, as no description of GitHub's lists them), how many are recorded as a viewer who may and how many as one who may not, and the values of the milestone's scenarios. It names what is missing once anything is recorded. A refusal is a 401 or a 403, or npm's 404. A few requests are refused to nobody, such as a download with its ticket. The milestone isn't MET while a line has a gap.

### GraphQL selection coverage

The report distinguishes implementation, selection, and **non-null evidence**. The last counts each concrete field or mutation returned with a non-null value at least once under the selected operation's response path. False, zero and empty lists count for the field itself; an empty list cannot establish anything about its elements. Attribution follows aliases, nested arrays and fragments. For type refinements on abstract results it conservatively needs an unaliased `__typename`. The CLI lists selected coordinates without this evidence separately. This is diagnostic, not a completion gate: a legitimate null may be the only observable state. Even a returned value is not proof that all states have been verified.

Run `MILESTONE=1 go run ./cmd/fidelity graphql-coverage` in the dev shell to list missing schema coordinates, sorted; choose milestones 1–4 (the default is 1). The report summarizes recorded and implemented fields and mutations separately. All requests in replayed scenarios' recordings count, including writes and steps excluded from replay, as with REST operation coverage; skipped scenarios and planned dry runs do not.

This measures **selection**, not correctness, response data, permissions, or successful execution. It reads JSON-object POST bodies at `/graphql`, validates each document against the pinned GitHub schema and counts only the named operation (or the sole operation); malformed, invalid, or ambiguous requests contribute nothing and are counted as ignored. GET and batched requests are not supported. Aliases use the underlying field name; named and inline fragments are followed. Selections with `@skip` or `@include` are conservatively excluded, regardless of variables. Fields selected on interfaces are not credited to concrete implementors: select them in concrete type fragments to cover those coordinates. Schema drift and deliberately invalid recordings can therefore leave coverage understated. GraphQL has no REST API-version dimension here.

## Faults

Error shapes are recorded like everything else, and the replay compares status, headers and body. `World.Faults` scripts [fault rules](faults.md) through `/__control/faults` before the first step, so a step can compare a scripted fault with a captured error. `TestReplayScriptedFault` does it for the anonymous GraphQL rate limit in `reads` (steps 6 and 65): the fault replays exactly as the twin's own answer does, and misplaced onto the next call it diverges there.
