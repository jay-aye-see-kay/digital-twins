# Raw captures

> Real GitHub exchanges captured from the test org and stored unnormalised: the evidence behind the twin's rules, and what the recordings are made from. What each capture holds, what it settled, and what is still to capture.

A capture is what real GitHub said, saved exactly as it arrived (apart from the [redactions](#redactions)). It is not a recording in the sense of [AGENTS.md](../AGENTS.md#fidelity): it isn't normalised. `mise run gen` normalises captures into recordings, which the [replay](fidelity.md) reads. Work that needs real GitHub's answers can go ahead from them on a machine that can't reach the [test org](test-org.md).

**Evidence level.** A rule a capture shows is **observed on the test org**, citing the capture file. That is stronger than "observed" elsewhere (a sample of other people's repositories, read by hand), because the cause is isolated and the exchange is kept. It becomes **known** when a recording made from the capture passes a replay. Don't edit a capture to make the twin pass; capture again.

## Layout

```
captures/<run>-<scenario>/NNN-<label>.json
scripts/capture/lib.sh          the capture library
scripts/capture/pr.sh           pull request helpers (the probe)
scripts/capture/redact.jq       redactions applied to every file
scripts/capture/registry.jq     how the package registries' exchanges are read, and redacted first
scripts/capture/<scenario>.sh   one script per scenario
scripts/capture/plans/          plans by role, for any account (capture-plans.md)
scripts/capture/config/         which organisation, accounts and Apps to use
```

`<run>` is the UTC start time (`20261129T034738Z`). Files are numbered in the order things happened. Each is one of:

- **A note** (`{"kind": "note", "text", "captured_at"}`), marking a step: the cause the following exchanges observe.
- **An exchange**: `kind: "exchange"`, `captured_at` (the capturing machine's wall clock, whole seconds), `persona`, `request` (`method`, `url`, `headers` as ordered `[name, value]` pairs, `body` parsed as JSON where it is JSON) and `response` (`status`, `headers` in the order GitHub sent them, lower-cased names, and `body`). The token is never saved: the request's `authorization` header names the persona (`Bearer <alpha token>`).

A scenario's PR number, branch names and IDs are in its files; nothing outside them is needed to read a run.

## Scenarios

| Script | What it captures | Writes to the test org |
| --- | --- | --- |
| `pr-bumps.sh` | One PR on `sandbox-a` taken through every cause in the [bump table](domain-pull-requests.md#updatedat), with a probe after each: P1, P2 (reactions), P5 (review times, replies), P7 (resolve), P8 (`mergeable` right after open, push and reopen), P15 (commits with old dates), and reviews with no rule (P4 rule 4) | A branch (deleted), a PR (squash-merged), a label and a milestone (deleted) |
| `review-decision.sh` | `reviewDecision` on `sandbox-b` under branch protection: the [eight rules](domain-pull-requests.md#review-decision), stale dismissal on and off, one then two required approvals (P4) | Branch protection on `sandbox-b`'s `main` (removed), a branch (deleted), a PR (closed) |
| `bump-timing.sh` | The delayed path `pr-bumps.sh` found: each slow cause after 30 s of quiet, then reviews at 3, 6, 9 and 12 s gaps, polling `updatedAt` on both APIs about every second | A branch (deleted), a PR (closed) |
| `ties.sh` | Same-second ties (P3): three PRs bumped in one second, five comments in one second, and the orders, cursors and `Link` headers a sync pages through | Three branches (deleted), three PRs (closed) |
| `reads.sh` | Read-only shapes: 404 against 403 on private repositories for each viewer, bad credentials, unknown routes, page-size edges, rate-limit headers, REST version headers, GraphQL validation errors | Nothing |
| `edges.sh` | Page edges and pagination under change: 101 issue comments on one PR, in same-second batches of ten, read at the 100 cap on both APIs; the repository-wide list sorted by `created` both ways; an edit between REST pages sorted by `updated`; a delete between pages of the PR's list, by page number and by cursor | A branch (deleted), a PR (closed), 101 comments (one edited, one deleted) |
| `diffs.sh` | A pull request's changed files (docs/diffs.md): two branches of one commit each, written through the Git Data API from `go run ./cmd/fidelity trees`, then the file list on both APIs and three review comments' `diff_hunk`. `diffs.sh diff-lines` does the same around the line cap, with no review | Blobs, two commits, two branches, a PR (closed) and a review, per run |
| `limits.sh` | Rate limits and conditional requests: what each REST request and GraphQL query spends (`/rate_limit` before and after), GraphQL `rateLimit` for flat, nested, sibling, fragment, dry-run and erroring queries, the 500,000-node limit both ways, `If-None-Match` and `If-Modified-Since` variants on a pull request, its files and lists, another viewer's ETag, and anonymous reads. `HEADER=` sends the conditional headers | Nothing (it reads the closed PR #7 of `diffs`) |
| `issues.sh` | Pull requests read through the issues API, on `sandbox-a`'s existing PRs: `state`, each `sort` and `direction`, `since`, the filters (`creator`, `assignee`, `labels`, `milestone`, `mentioned`), pages and the `after`/`before` cursors its `Link` gives (followed next, next, prev), each viewer, the 2026-03-10 version, and `issues/{n}` | Nothing |
| `scopes.sh` | Token scopes as the persona tokens show them: every implemented REST operation but the App's, as alpha, admin and charlie, with a 404 where one is easy to reach, and five reads anonymously; then GraphQL as alpha and admin: every implemented field of `User`, `Organization` and `Repository`, and the scope-gated fields alone, mixed, twice, aliased and behind fragments | Nothing |
| `page-cap.sh` | The REST page-size cap, on a public listing of more than 200 rows outside the test org (`cli/cli`'s tags): `per_page` 100, 101 and 1000, and GraphQL `first: 100` on its tags | Nothing |
| `merge-gate.sh` | Merging under a rule requiring one approval: `mergeable` polled from the open, refused merges (no approval, the author, a wrong `sha`, a bad `merge_method`), main moving under the PR (cleanly, then into a conflict), an approval and a head push that keeps the conflict | Branch protection on `sandbox-b` (removed), a branch (deleted), two commits to `main`, a PR (closed) and a review |
| `push-lag.sh` | When a push reaches its PR: three pushes through the contents API, each followed by REST, GraphQL and `/commits` reads for 8 s | A branch (deleted), a PR (closed) |
| `new-repos.sh` | New repositories: an empty public one and a private `auto_init` one read every way, again 5 s later, after a first commit; a label put on an issue and deleted with `bug`; both repositories deleted and read | Two repositories, an issue and a label (all deleted) |
| `merge-ok.sh` | Successful merges under protection: an approved merge commit, an admin's squash with no approval, an approved rebase, each read after | Branch protection on `sandbox-b` (removed), three branches (deleted), three PRs (merged) and two reviews |
| `pr-orders.sh` | PR orders: REST `sort` each way on both sandboxes, GraphQL `pullRequests` and `comments` `orderBy` with two pages, and `cli/cli`'s deep pages | Nothing |
| `review-extras.sh` | Review extras: a pending review then submitted, a file-level and a multi-line comment, a pending review deleted, a change request dismissed, read by alpha and bravo after each | A branch (deleted), a PR (closed), reviews and comments |
| `org-reads.sh` | Organisation reads: owner-only values and filters, a read member's collaborators reads, `users/{u}/repos` types, `user/repos` `since` and `before`, `permissionSources`, and charlie invited to `private-collab`, accepting and removed | A repository invitation (accepted, then the collaborator removed) |
| `forks.sh` | Forks: admin forks `sandbox-a`, opens a PR from a fork branch, pushes again, closes it and deletes the fork, with the fork, the source and the PR read after each | A fork (deleted), a branch on it, a PR (closed) |
| `validation.sh` | GraphQL parse and validation errors: one query per rule, pagination argument errors, variables, operations, introspection, and body shapes | Nothing |
| `root.sh` | The REST API root, `GET /` (run 2026-12-03): anonymously, as alpha, admin and charlie, and with a bad token; `/rate_limit` around it for the cost, the 2026-03-10 body, `If-None-Match` with its ETag, and `HEAD` | Nothing |
| `graphql-shape.sh` | Where GitHub's field-conflict check stops, and where a variable's mismatch in a fragment is reported (run 2026-12-03): gh's `PullRequestByNumber` `reviewRequests` query on a PR with a user and a team requested, then as alpha the smallest forms under two object types (return types, fields, a leaf and an object, arguments, a level down) and under one parent (one type twice, an interface and an object, arguments, a level down), a non-null variable where a list is expected, and a fragment's mismatch with the fragment before, between and after its operations, with `OPNAME` choosing the operation | A team (deleted), a branch (deleted), a PR (closed) |
| `media-types.sh` | REST media types (run 2026-12-03): the diff and patch of existing PRs (`sandbox-a` #7, #8 and #9, `sandbox-b` #3 and #4) as `gh pr diff` asks, the other forms of those types, their ETags, 304s and anonymous reads, errors under the diff type, the body and commit media types, a diff asked of operations without one, previews and the defaults. `ACCEPT=` sends the media type; a body that isn't JSON is kept as a string | Nothing |
| `org-users.sh` | Milestone 1's reads (run 2026-12-03): every in-scope read of organisations, members, invitations, blocks, roles, teams, users, the authenticated user, repositories (public and private), stars, watches, search and meta as `admin`, `alpha`, `bravo` and `charlie`, in both REST API versions, a short anonymous list (60 requests an hour), and GraphQL's types and viewer-dependent fields as the same four and anonymous, by name and by node ID | Nothing |
| `search.sh` | Search beyond `org-users` (run 2026-12-13, `20261213T180723Z-search`: admin had been flagged by then, so every repository search was refused "User flagged as spammy.", while alpha's user searches, the 422s and the star lag were captured): repository and user qualifiers, ranges and dates, every sort both ways, pages and the 1,000-result cap, the 422s GitHub gives (a scope that doesn't exist or can't be seen, too long, no `q`), qualifiers the twin answers 501 for, the `text-match` media type, and a star by alpha followed by `stars:>=1` searches at once, 5 s and 35 s later (whether search lags a write), undone at the end. Waits a minute between batches (30 searches a minute) | One star by `alpha` on `sandbox-a`, taken back |
| `org-writes.sh` | Milestone 1's writes, **in pieces**, one capture each (`<run>-org-writes-<piece>`, `PIECES=...`): `members-N` (a member's role changed and restored, public membership, invitation and member-removal refusals, the organisation's profile edited and restored), `create` (creation refused as a member, without credentials and for bad names; the shared repository `cap-writes` created and read as each viewer; admin's own account's refusals), `repo-N` (`cap-writes` updated, archived, made public and private, given topics, collaborators and invitations: charlie declining, one changed and cancelled, one accepted and charlie then removed as an outside collaborator; watched, starred; a follow; its settings put back), `teams-N` (a team and a child team with a member and `cap-writes`), `blocks-N`, `profile-N` (alpha's profile, keys and social account), `graphql` (the same as mutations on a repository `createRepository` makes, and `changeUserStatus`) and `delete` (`cap-writes` deleted). N is 1 for 2022-11-28 and 2 for 2026-03-10. Each write is asked as a permitted and a denied viewer and read after. `members-1` and 2022-11-28's creations are the partial run `20261210T031502Z-org-writes` | `cap-writes` (deleted by `delete`); teams and the GraphQL repository (deleted); alpha's profile and the org's description and location (restored) |
| `org-lifecycle.sh` | Milestone 1's invitation lifecycle (run 2026-12-09, `20261209T020633Z-org-lifecycle`, to be recaptured: it never reads charlie's user ID before re-inviting him, so the replay can't send it and every later step cascades; the script now reads `GET /user` first), once per REST API version: charlie trying to accept, his invitation cancelled by ID and by removing his membership, made again each time; bravo converted to an outside collaborator, removed as one, invited back and accepting, then removed as a member and back again, his grants restored. 8 invitations (10 if GitHub lets the flagged charlie accept) | bravo out of the org and back twice per pass; charlie's invitation remade (both end as they began) |
| `org-apps.sh` | Milestone 1's App operations (run 2026-12-09, `20261209T020328Z-org-apps`, the `org-apps` scenario), once per REST API version: the reader App's JWT reading `GET /app`, its installations and one, making a narrowed and a full installation token, using and revoking each, the 422s and 404s; the installation's repositories; `GET /apps/{slug}` as the App, members, the owner and no one; the JWT-only operations refused to users. `WRITER=1` adds the writer App | Installation tokens, revoked |
| `issues-rest.sh` | Milestone 2's REST operations for plain issues (`PASS=a` or `PASS=b` runs one API version): the whole issues surface as admin, bravo, charlie, anonymous, alpha (a member with read) and the reader App, with the events other actors cause, `since` on the events lists and `issues/list-dependencies-blocking` as admin. 173 writes a pass at one every 6 s | A throwaway repository (deleted) |
| `issues-graphql.sh` | Milestone 2's GraphQL mutations and reads (with the permitted duplicate, reopen and minimize cases on bravo's issue and comment, `createIssueType` after a scope check, and alpha and the reader App as viewers). 140 writes | Two throwaway repositories (deleted) |
| `issues-fields.sh` | Milestone 2's field-by-field GraphQL read: a fixture issue with an event of every kind, then one query a type from `go run ./cmd/scope queries 2` as each viewer that can read it. 78 writes, 257 reads | Two throwaway repositories (deleted) |
| `pr-metadata.sh` | Pull request, review and review comment metadata (run 2026-12-16, `20261216T141422Z-pr-metadata`): one GraphQL query as alpha for `review-extras`' `sandbox-a` #10 selecting 20 metadata fields. Refuses to run without `CAPTURE_PR_METADATA=YES`. GitHub hid the flagged admin's two reviews: 2 of the 4, no next pages | Nothing |
| `registries.sh` | The public package registries as nobody (run 2026-12-25, `20261225T053648Z-registries`; no recording is made from it, as the lab has no such packages), for the open questions K7, K9, K10, K11, K13, K16 and part of K25 of [packages](packages.md#open-questions): `ghcr.io/homebrew/core/hello` (its token, tags, an index and a platform's manifest by four `Accept`s, its config blob and the redirect, the catalog, and the first token again after 90 s and 330 s) and one npm package's metadata, with no token and with an invalid one, and its tarball if it is served. At most 30 `GET`s and `HEAD`s | Nothing |
| `public.sh` | What [public repositories show of CI](public-ci.md), as nobody (run 2026-12-26, `20261226T113921Z-public-ci`; no recording is made from it). Not a fixed list: it takes the paths to ask, at most 60 in a run, and saves each [reduced](#redactions-of-public-repositories) | Nothing |
| `public-npm.sh` | What [npm's public registry shows](public-npm.md), as nobody (run 2026-12-26, `20261226T162000Z-npm-public`; no recording is made from it): `registry.npmjs.org` and `api.npmjs.org`. As `public.sh`, it takes the paths to ask, at most 80 in a run, and saves each [reduced](#redactions-of-npms-registry) | Nothing |

The **probe** (`probe` in `pr.sh`) reads one PR the ways a sync does: REST `pulls/{n}`, `issues/{n}`, `issues/{n}/comments`, `pulls/{n}/comments`, `pulls/{n}/reviews`, and one GraphQL query for the PR with its reviews, comments, threads, reaction groups, `reviewDecision` and `mergeable`. Scenarios pause two seconds before each cause, so a bump shows as a change of second.

## Running

Which accounts a script uses is [configuration](capture-plans.md#configuration), by default the test org's. Capturing with that needs the persona gh logins in `~/.config/gh-ghtwin/<persona>` ([test-org.md](test-org.md#credentials)), `jq`, `curl` and bash 4 or later. Without them, read and build from the captures already committed.

```sh
scripts/capture/reads.sh             # read-only, about 30 s
scripts/capture/pr-bumps.sh          # writes, about 7 min; bump-timing about 6 min
```

**Acting as an App.** `reader-app` and `writer-app` act as the installation of `ghtwin-app-reader` or `ghtwin-app-writer`; `reader-app-jwt` and `writer-app-jwt` act as the App itself (an App JWT, for `GET /app` and `/app/installations`). The library reads the App's `app-id`, `installation-id` and `private-key.pem` from 1Password (`op`), signs a JWT with `openssl` (the key as a file descriptor), mints an installation token with it, keeps both in memory (re-minted before they expire), and revokes the installation tokens when the script exits. None reaches a command line, a file or the terminal; the saved request says `Bearer <reader-app token>`. `writer-app` fails with a message until the 1Password item exists ([card 046](../tasks/ready/046-test-org-personas.md)). `API_VERSION=2026-03-10 rest ...` records the other REST version. `scripts/capture/app-smoke.sh` is the smoke check (`APPS=0` skips the Apps).

**Dry runs**. `scripts/capture/dry-run.sh SCRIPT...` runs capture scripts, in the order given, against one local twin serving the lab world (`fidelity lab-snapshot`) whose clock runs, and never against GitHub: with `CAPTURE_TWIN=http://127.0.0.1:<port>` (which it sets, and `lib.sh` refuses any other origin) every request goes to the twin, a script's own `gh` calls (its precondition and undo) go there through a `gh` function, persona tokens are the dry run's (`gho_dry_<persona>`, with the [runbook's](test-org.md#runbook-milestone-1s-captures) scopes), the Apps sign JWTs with the twin's fixture keys (`cmd/app-key`) rather than 1Password, `op` refuses, `sleep` returns at once for a pause under 30 s (a longer one, such as `search.sh`'s minute between batches, waits out a limit the twin enforces on its wall clock, so it is kept), HTTPS goes to a closed port, and git clones from and pushes to the twin (`GIT_WEB`, with the dry run's token from a credential helper that reads no gh login). `lab_id <persona> <id>` gives a script an account's GitHub ID, or the twin's in a dry run. It prints each script's exit and the invitation-type changes it made (the twin enforces GitHub's 50 per 24 hours, `DRY_INVITE_LIMIT`), keeps the captures and logs in `DRY_RUN_DIR`, then runs `go run ./cmd/fidelity coverage` on them: the in-scope operations of a milestone (`MILESTONE`, default 1) without a recorded call in both REST API versions, which the dry run's captures call, and a failure if one is in neither. The twin's answers in a dry run are not evidence: a 501 where a script expects GitHub's 422 is the twin saying it doesn't know yet, which is what the capture is for. So `expect` goes on past a 501 in a dry run, with a `DRY RUN:` line in the script's log, and the summary counts them per script; any other unexpected status stops the script, as it would against GitHub. A script that reads outside the organisation (`page-cap.sh`, `pr-orders.sh`: `cli/cli`) gets the twin's 404 there. What the older scripts' dry runs show the twin doesn't do is in [the backlog](../tasks/backlog/older-dry-run-twin-gaps.md).

A script that asks the package registries needs `DRY_PACKAGES=1`, which adds the replay's [invented packages](fidelity.md#a-registrys-exchanges) to the lab. The twin serves both registries in any dry run, and `lib.sh` takes no other address for them.

**Registries.** `registry <anon|invalid> <GET|HEAD> <container|npm> <path>` asks `ghcr.io` or `npm.pkg.github.com`, and `follow <GET|HEAD> <NNN>` where exchange NNN was redirected to, as an exchange of its own with no credential. Files are in the [format the replay reads](fidelity.md#a-registrys-exchanges).

- **Sent**: an `Accept` only if `ACCEPT` is set, the user agent, and `Authorization` for `invalid`, or for `TOKEN_OF=<NNN>`: the registry token that exchange NNN gave. Nothing of the API's.
- **Refused before anything is sent**: any other method or persona, a token for more than to pull one repository, a host but the two and `*.githubusercontent.com`, and more than `REGISTRY_MAX` requests (30). A redirect to another host is noted, not followed.
- **Pace**: `REGISTRY_PAUSE` seconds (2) between requests. None is sent again. A 429, a refusal that names a limit or has `Retry-After`, or a second request with no answer stops the script.
- `token_says <NNN>` and `location_says <NNN>` note what a token decodes to and how long a signed URL lasts, without either.

It only reads: a push, and signing in as a persona, are [still to build](../tasks/backlog/capture-library-registries.md). `registries.sh` is a probe with it, and runs only with `REGISTRIES_GO=YES`. `mise run t -- ./scripts/capture` runs it against an invented GitHub on loopback, and checks that no secret is in a file, the output or a command line.

**Pacing** (2026-12-10). With `CAPTURE_WRITE_GAP=<seconds>` set, `lib.sh` spaces every write (any method but `GET` and `HEAD`, and a GraphQL mutation) at least that far from the last, counts them (`CAPTURE_WRITES`), and stops the script, so its EXIT trap cleans up, on any answer that names a rate limit (a 403 or 429, or `RATE_LIMITED` in a 200). The milestone 1 scripts (`org-writes.sh`, `org-lifecycle.sh`) are run with `CAPTURE_WRITE_GAP=8`, about 7 writes a minute; the milestone 2 scripts pace themselves with their own `WRITE_GAP` and leave it unset. No capture sends requests in parallel except `rest_bg`'s same-second batches.

Each run writes a new `captures/<run>-<scenario>/` and refuses to overwrite one. The writing scenarios notify the personas (emails to the plus-addresses) and leave closed PRs behind, which is what the test org is for. To add a scenario, copy one: `capture_start`, then `note` before each cause, `rest`, `gql` or `rest_bg` (parallel, for ties) to act and read, `expect` after each write, and `last` to read the response. Write a note per step that says what the cause is, because the replay harness will read those notes.

## Redactions

`redact.jq` runs on every exchange before it is saved. It removes what identifies the capturing machine, and nothing GitHub-shaped:

- With `CAPTURE_REDACT_EMAILS=1`, which the [capture plans](capture-plans.md) set, an email address becomes `<email>`, unless it is a noreply one or at `github.com` or `example.com`.
- IPv4 addresses in any string become `<client ip>` (the anonymous rate-limit message names the caller's address), but for [what somebody pushed to a registry](#what-was-pushed).
- `x-github-edge-region` becomes `<redacted>`.
- Anything shaped like a GitHub token (`ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_`, `github_pat_`) or a JWT (`eyJ….eyJ….…`) becomes `<redacted token>`, in case a response echoes a credential. The library never writes the ones it uses.

Tokens never reach a file. A registry's exchange goes through `registry.jq` first, which redacts what it doesn't know:

| What | Saved as |
| --- | --- |
| The registry token in `/token`'s answer | `<the token of NNN>`. Of its other members, `expires_in`, `issued_at`, `scope` and `errors` are kept, and the rest are names only |
| A redirect's `Location`, and the URL of the request that follows it | Alike in both: the host, a digest and path segments made of words and numbers (another is `<36 characters>`), and each parameter's name. Its value only if it is a time and looks like one (`st`, `se`, `skt`, `ske`, `Expires`, `X-Amz-Date`, `X-Amz-Expires`), and of a JWT its `nbf`, `iat` and `exp` |
| The query of any other URL in an answer | The same |
| A value redacted from a signed URL, or a token, wherever else an answer repeats it; anything like a registry token (base64 of `v1:`) | `<redacted>`, `<redacted token>` |
| `Set-Cookie`, a header named for a secret, `X-Served-By` and `CF-Ray` (the edge nearest the caller) | `<redacted>` |

The note on a token has its fields but no number: only how many digits it has and, if it is a time, that time to the minute. A file that would still hold a secret isn't written, and the script stops. Not even a temporary file has one.

### What was pushed

In a registry's exchange, a body keeps what looks like an IPv4 address, such as a version of four parts, if the SHA-256 of its exact bytes is the digest it was asked for by (the last segment of the URL's path) or the one its `Docker-Content-Digest` names. It was fixed when it was pushed, so it can't hold the caller's address. `lib.sh` computes the hash: a false header changes nothing. Only a 200 counts, as an error is made for its caller even if it names its own digest.

Everything else in such a body is redacted as above, and searched for secrets before it is saved. Its exchange's headers and URL, and every other body (a packument, which has no digest, among them), lose their addresses.

### Redactions of public repositories

`public.jq` runs after `redact.jq` on what `public.sh` saves, as those repositories and the people in them are other people's. So these files aren't what GitHub said, exactly: each has `"reduced"` with the filter's name.

- An account that isn't an App's or an organisation's is `<user N>` in every string, the same N through a run.
- Titles, messages and another App's check output are their lengths; a branch that isn't a line of development is `<branch>`.
- A repository, pull request, commit or account is only the members a question needs, a job's steps are those that didn't pass and a count, and most URLs are left out.

The head of `public.jq` has the whole list, and `mise run t -- ./scripts/capture -run Public` checks the files.

### Redactions of npm's registry

`public-npm.jq` does the same for `public-npm.sh`, whose packages and people are others' too.

- Whoever published, maintains, wrote, starred or approved a package is `<user N>` in every string, with no address or page. The accounts of machines and organisations in its list (`robots`) keep their names.
- A readme, a description and any long string is its length. Homepages, repositories and bugs are left out.
- Of a packument's versions the ends, the tagged and one deprecated one are kept, each with its members' names; of days, versions' counts and packages by access the ends, with a count and a sum; of search results three.

The head of `public-npm.jq` has the whole list, and `mise run t -- ./scripts/capture -run PublicNPM` checks the files.

### A new redaction

If a new kind of identifying value turns up, add it to `redact.jq` and run the filter over existing captures (`jq -f scripts/capture/redact.jq`, and for a registry's exchanges `jq --argjson pushed true -f scripts/capture/redact.jq`, or it takes the versions their bodies kept): that is the only edit a capture may get.

## What the captures show

The runs of 2026-11-29 to 2026-12-02, all as the personas with gh OAuth tokens and `X-GitHub-Api-Version: 2022-11-28` unless the note says otherwise:

| Run                                | PRs                             | Files |
| ---------------------------------- | ------------------------------- | ----- |
| `20261129T034738Z-pr-bumps`        | `sandbox-a` #1 (squash-merged)  | 412   |
| `20261129T034940Z-reads`           | none                            | 65    |
| `20261129T035127Z-review-decision` | `sandbox-b` #1 (closed)         | 138   |
| `20261129T035539Z-bump-timing`     | `sandbox-a` #2 (closed)         | 364   |
| `20261129T040123Z-ties`            | `sandbox-a` #3, #4, #5 (closed) | 72    |
| `20261129T125854Z-page-cap`        | none                            | 6     |
| `20261129T135213Z-edges`           | `sandbox-a` #6 (closed)         | 135   |
| `20261201T082010Z-diffs`           | `sandbox-a` #7 (closed)         | 65    |
| `20261201T082222Z-diff-lines`      | `sandbox-a` #8 (closed)         | 44    |
| `20261201T131250Z-scopes`          | none                            | 184   |
| `20261202T040121Z-merge-gate`      | `sandbox-b` #2 (closed)         | 156   |
| `20261202T040335Z-push-lag`        | `sandbox-a` #9 (closed)         | 50    |
| `20261202T040356Z-new-repos`       | none                            | 82    |
| `20261202T040527Z-merge-ok`        | `sandbox-b` #3, #4, #5 (merged) | 80    |
| `20261202T040720Z-pr-orders`       | none                            | 87    |
| `20261202T040836Z-review-extras`   | `sandbox-a` #10 (closed)        | 121   |
| `20261202T041114Z-org-reads`       | none                            | 83    |
| `20261202T041227Z-forks`           | `sandbox-a` #11 (closed)        | 48    |
| `20261202T041348Z-validation`      | none                            | 89    |
| `20261216T141422Z-pr-metadata`     | `sandbox-a` #10 (read only)     | 2     |

The rules they settle are in the domain docs, each row marked **captured**:

- **`updatedAt`**: [the bump table](domain-pull-requests.md#updatedat). Two paths: most causes bump at once; reviews, replies, review body edits, review comment deletes, dismissals and repository label deletes bump **about 10 s late, and a second delayed bump while one is pending is dropped**. Never bumped: reactions (all four subjects), review comment edits, thread resolve and unresolve, label renames, branch protection changes. Pushes bump at the push's time, whatever the commit dates (2020 and 2021 dates captured).
- **`reviewDecision`**: [the rules](domain-pull-requests.md#review-decision), including a correction: without a rule requiring reviews, an approval does give `APPROVED`. The author's own approval is a 422. Stale dismissal, required counts and rule changes behave as documented, at once.
- **`mergeable`**: [unknown first](domain-pull-requests.md#mergeability), about 2 s after opening, a push and a reopen; `null` after a merge.
- **Ties**: [by ID in the sort's direction](domain-pull-requests.md#pagination-and-ordering), and a sort key that lags `updatedAt` for a few seconds (but see `edges` below for the repository-wide comment lists).
- **Reactions**: adding the same reaction again answers 200 with the existing reaction (the first answers 201).

From `reads` (organisation domain and transport; they mostly confirm [domain.md](domain.md)'s observed rules):

- A private repository is 404 `Not Found` to anonymous callers and to `charlie` (an authenticated non-member) on REST, and GraphQL `NOT_FOUND` "Could not resolve to a Repository with the name 'ghtwin-lab/private-sandbox'." with `data.a: null`, exactly as for a repository that doesn't exist. A well-formed unknown token is 401 `Bad credentials` on REST and GraphQL alike.
- **Anonymous GraphQL** answered 403 "API rate limit exceeded for &lt;client ip&gt;. (But here's the good news: Authenticated requests get a higher rate limit. ...)", not a 401 "requires authentication". Whether that is the shared IP's anonymous quota or GitHub's answer to every anonymous GraphQL call needs a capture from another network.
- REST `per_page` of 101, 0, -1 or `abc`, and `page` of 0 or -1, all answer 200 with the first page (five rows, so the size used didn't show: `page-cap` settles it below); `page=999` answers 200 `[]` with a `Link` of `prev`, `last` and `first` (no `next`). The `Link` URLs use `/organizations/{id}/repos`.
- GraphQL `first: 101` is `EXCESSIVE_PAGINATION`; `first` with `last` is an error with no `type`; a connection with neither, asking only `totalCount`, is allowed; an `after` that isn't a cursor gave no error (the query asked only `totalCount`, so whether it is ignored is open). Validation errors (unknown field, argument or type, missing argument, wrong type, parse error, bad variable) come back as 200 with `errors` that have no `type` but an `extensions.code` (`undefinedField` and so on) and a `path` starting with the operation (`query UnknownField`); the bodies are in the files, mapped in [GraphQL codegen](graphql-codegen.md#validation-errors).
- REST versions: no header selects `2022-11-28` (`x-github-api-version-selected`); `2026-03-10` is accepted; an unknown version is 400 with `errors` as a **string** naming the supported versions. `PATCH /issues/{n}` under `2022-11-28` carried `Deprecation: Tue, 10 Mar 2026`, `Sunset: Fri, 10 Mar 2028` and a `Link` with `rel="deprecation"`; no read did.
- `/rate_limit` and every authenticated response carry `x-ratelimit-limit` 5000 for an OAuth token, `-remaining`, `-reset`, `-used` and `-resource` (`core`; `graphql` on `/graphql`).

From `page-cap`: `per_page` over 100 (101 and 1000) is **capped at 100**, not the default 30: 100 rows and a `Link` whose `last` page is the one for 100 a page. The `Link` URLs keep `per_page` as the request sent it (`per_page=101&page=2`). GraphQL `first: 100` on 213 tags gave `hasNextPage: true`.

From `edges` (replayed as the `edges` scenario of the [fidelity replay](fidelity.md); the comment bodies are numbered in the order they were sent, and IDs follow arrival, so "Edge comment 10, edited." is the tenth by `updated_at`, whose body had said 8):

- **The nested page edge at 100**: 101 comments read with `per_page=100` gave 100 and a `Link` of `next` and `last` (page 2), and page 2 the one left with `prev` and `first`; GraphQL `comments(first: 100)` gave 100 with `hasNextPage: true` and `totalCount` 101, and `after` its `endCursor` the last one with `hasNextPage: false`, `hasPreviousPage: true`. The `Link` URLs use `/repositories/{id}/`.
- **REST pages are offsets.** Deleting the fifth comment between reading page 1 and page 2 (50 a page) **skipped** the comment that was 51st: page 2 started at the old 52nd, and had no `next` (100 left). Editing the tenth comment between pages of the repository list sorted by `updated` moved it to the end: page 2 skipped the old 51st, and page 3 held only the edited comment, **a duplicate**. GraphQL `after` the page-1 cursor, after the delete, gave the old 51st onwards: **keyset, no gap**, `totalCount` 100.
- **Ties on the repository-wide lists follow no rule.** On `GET /repos/{o}/{r}/issues/comments?sort=created` (both directions) and `sort=updated`, comments created in the same second came back in an order that isn't by ID, isn't reversed by `direction`, and differs between seconds (13:52:30 by descending ID in `asc` and ascending in `desc`; 13:53:44 ascending in both, bar one). The per-PR list and GraphQL broke the same ties by ID. So the ID tie-break holds for the per-PR list, not the repository-wide sorted ones.

From `diffs` and `diff-lines` (2026-12-01, replayed as scenarios of the same names):

- **Every patch GitHub showed is the twin's, byte for byte**, headings and inter-hunk joins included, and so are the review comments' `diff_hunk`s, CRLF lines with their `\r`, a last line without a newline, and control characters (literal `\u0000` text and real ESC and SOH bytes all came back as written).
- **Renames** as git finds them: unchanged, edited (different basename), 60% similar (renamed) and 40% (a removal and an addition), and two identical sources (the first in path order taken).
- **Two caps on the patch**, both strict: under 3000 changes (additions plus deletions: 2999 added lines and 1499 rewritten shown, 3000 of either not) and under 102,400 bytes (102,399 shown, 102,400 not). Past either, the file keeps its counts.
- A binary file (added or modified) and an empty file have no patch.

From `limits` (2026-12-01, replayed as the `limits` scenario; the rules are in [rate limits](rate-limits.md)):

- **REST**: every request costs 1 on `core`, 404s and 400s too; `/rate_limit` costs 0; a 304 costs 0 for a token and 1 anonymous. A window opens at the first spend and resets an hour later. The counts interleave between two counters with different resets.
- **GraphQL cost** is requests / 100, rounded half up, at least 1 (probes at 150 and 149 requests); `nodeCount` is the sum of the page-size products; fragments count per spread. `rateLimit` alone and `dryRun: true` spend nothing; a dry run answers only `rateLimit`. Parse, validation and `EXCESSIVE_PAGINATION` errors cost 1.
- **The node limit** (500,000) has two messages, one naming the first connection over by itself (with its location), one the total; neither has data.
- **Conditional requests**: `If-None-Match` is exact (`W/` on a strong tag is a 200, a list or `*` matches); `If-Modified-Since` is a 304 for the same second or later. A 304 keeps `ETag`, `Last-Modified`, `Cache-Control` and `Vary`, drops `Link`, and drops `Content-Type` except anonymous. ETags differ per viewer; an ETag is weak exactly when the response had no `Content-Length`.
- **Anonymous**: `public` caching, `Accept-Ranges: bytes`, and `authorAssociation` `COLLABORATOR` for `alpha`, a concealed member with a grant (`MEMBER` to members).

From `scopes` (`20261201T131250Z-scopes`, 2026-12-01, 184 files, replayed as the `scopes` scenario; the rules are in [server](server.md#token-scopes)):

- **OAuth headers**: `X-OAuth-Scopes` is the token's scopes; `X-Accepted-OAuth-Scopes` is per operation (and per 404 for a few); `X-OAuth-Client-Id` is gh's app. A 302, a 304 and an anonymous caller get none; GraphQL always accepts `repo`.
- **`INSUFFICIENT_SCOPES`**: one error for each selection of `User.email` (without `user:email` or `read:user`) or the two `admin:org` fields, no data and no path; a fragment narrowing an interface or union skips the check, and alpha then got `pendingMembers` (an empty connection, as GitHub hides flagged charlie's invitation even from the owner).
- **Profiles and counts**: the personas' bio, the org's description, real account times, `Last-Modified` on accounts, `Organization.name` defaulting to the login in GraphQL, `filled_seats` counting a pending invitation, and charlie asking about its own membership getting the 404, not the 302. Charlie's lower rate limits on the minor resources come from the flag.

From `issues` (2026-12-01, replayed as the `issues` scenario; the rules are in [REST pull requests](rest-pull-requests.md#issues)):

- **A pull request read as an issue** has its own `id` (another kind), the pull request's `node_id`, `state_reason` `null` even when closed or merged, and `closed_by` the closer or merger, `null` again after a reopen. The list item equals the single GET; only `issues/get` sends `Last-Modified`. 2026-03-10 drops `assignee`.
- **The list pages by cursor**: `next` carries `after`, `prev` `before`, each the boundary row's, as standard base64 of `cursor:v2:` and MessagePack `[sort key, issue id]` (milliseconds, or the comment count); no `first` or `last`.
- **Validation**: an unknown `state` or a `milestone` with no milestone is a 422 naming the field; an unknown `sort` or `direction` is ignored; an unknown `creator` is an empty list; `since` that isn't ISO 8601 is a 422 with its own message.
- **`sort=comments`** is `totalCommentsCount`; ties within a count came in an order with no rule.

From the runs of 2026-12-02 (all replayed as scenarios of the same names). `merge-gate` and `push-lag` overlapped, on different repositories.

- **`validation`**: every answer is a 200 but a body that isn't JSON (400 "Problems parsing JSON") or isn't an object (400 "Body should be a JSON object"), REST-shaped. Static validation errors have no `data`, a `path` starting with the operation (`["query UnknownField", "viewer", "nope"]`, `[]` for document rules) and a camelCase `extensions.code` with rule-specific fields, several together; parse errors only `message` and `locations`; variable coercion errors `extensions.value` and `problems`, no `path`; pagination argument errors are execution errors with `data` and a `type`; body-level errors ("A query attribute must be specified and must be a string.", "No operation named", "An operation name is required") have their own messages. Introspection works.
- **`merge-gate`**: with one approval required, bravo's and alpha's merges are 405 "At least 1 approving review is required by reviewers with write access."; a wrong `sha` 409; a bad `merge_method` 422; a conflict 405 "Pull Request has merge conflicts" for bravo and admin, approved or not. Just opened, REST read `mergeable` null for about 2 s, GraphQL `MERGEABLE`/`BLOCKED`/`REVIEW_REQUIRED` with a `potentialMergeCommit` at once. After each commit to main, both read unknown for about a second and came back with a **new test merge commit**, while **`base.sha` and `baseRefOid` kept main's SHA from the open**; the conflicting commit made it `CONFLICTING`/`DIRTY` with no test merge commit. A head push that didn't resolve it stayed `false` on REST and was `UNKNOWN` once on GraphQL. `updatedAt` didn't move on base moves. The last merge attempt (file 152) sent `merge_method: "nope2"`, so it is another 422, not a test of the approval made before the push.
- **`push-lag`**: each push's commit is dated a second before the contents API answers, and the repository's `pushed_at` is the commit's date. REST read the old head one second after the commit and the new one two to three seconds after, with `updated_at` a second after the commit; `mergeable` was `null` once, about 3 s after the third push, and `true` again by 5 s.
- **`new-repos`**: GitHub gives every new repository ten default labels (`accessibility`, `bug`, `documentation`, `duplicate`, `enhancement`, `good first issue`, `help wanted`, `invalid`, `question`, `wontfix`). The empty repository has `pushed_at` and `updated_at` 2 s after `created_at` with no commit, `branches` `[]`, `commits` 409 "Git Repository is empty.", `contents/` 404 "This repository is empty." and `readme` 404; the `auto_init` one's `updated_at` and `pushed_at` are a second after `created_at`. Deleted repositories are 404 to everyone and gone from the organisation's list.
- **`merge-ok`**: an approved merge commit (with a custom `commit_title`), an admin's squash with no approval and an approved rebase all succeed, and merging an already merged PR answers the same 200 again. The base branch's `pushed_at` is a second before `merged_at`; head branches stay until deleted.
- **`pr-orders`**: the sorts and orders, with their cursors, on both sandboxes. Deleting a branch through the git refs API **moves the repository's `pushed_at`** (sandbox-a's was push-lag's teardown). On `cli/cli`, `per_page=1` pages up to 30000 are 200 and 30001 is 422 "In order to keep the API fast for everyone, pagination is limited for this resource." (so is `per_page=100&page=301`), while `pulls?per_page=100&page=1000` is a 200 with no rows.
- **`review-extras`**: bravo's pending review is visible to bravo and a 404 to alpha, but its comment counts in alpha's `review_comments`; submitted 23 s later, the comment keeps its pending `created_at`. A file-level comment has `subject_type: file` and `line: 1` on REST, `line` null on GraphQL. A deleted pending review answers 200 with the review.
- **`org-reads`**: a member with read on a private repository gets 404 for `collaborators`, `collaborators/{u}` and its permission, with an empty `X-Accepted-OAuth-Scopes`; `/users/{u}/repos?type=all` lists public repositories the user has a direct grant on; alpha's GraphQL `collaborators` with `permissionSources` is `INSUFFICIENT_SCOPES` (needs `admin:org`); the invitation's states are [open question 19's answer](domain.md#open-questions).
- **`forks`**: the fork has `has_issues` false, its source's `pushed_at` at the moment it was forked, and its parent and source as full repositories without `permissions`; the PR's head fields name the fork until it is deleted, then `head.repo` and `headRepository` are null.

From `registries` (`20261225T053648Z-registries`, 2026-12-25; the rules are in [packages](packages.md#captured)): what the container and npm registries say to a caller with no credential, or one nobody issued. **Its index isn't byte for byte**: the four `<client ip>`s in 010, 042 and 045 are the first four parts of versions of Apple's Command Line Tools (`clt`, such as `26.3.0.0.1.1771626560`), which the IPv4 redaction took for addresses. With those four put back and the JSON indented by two spaces, the body has the digest GitHub gave. The manifest (015) and the config (021) have theirs as saved, indented so.

**Next captures**, in order of value: the rest of P1, P4, P5 and P8 listed under [open questions](domain-pull-requests.md#open-questions); whether the repository-wide tie order is stable between two reads; the reader App's view of the same PRs.

## Card 049 progress

Milestone 1 (organisations and users, card [049](../tasks/ready/049-capture-organisations.md)), captured on `ghtwin-lab` as the accounts that exist: `admin` (owner), `alpha` and `bravo` (members with write), `charlie` (flagged, a pending invitee standing in for the non-member) and `anon`, and the reader App in `org-apps`. No read-only member, clean non-member or writer App exists ([persona substitutions](test-org.md#persona-substitutions)). Every in-scope REST operation is recorded in both versions. Still to do: `org-lifecycle`'s recapture and `restore-org.sh`, both as admin, so not until the flag is lifted ([runbook](test-org.md#runbook-milestone-1s-captures)).

**`org-users`** (`captures/20261203T131638Z-org-users`, 1,270 exchanges): every in-scope read, as `admin`, `alpha`, `bravo` and `charlie`, once per REST API version. `anon` has 60 requests an hour, so it read a short list (28 in 2022-11-28, 25 in 2026-03-10). GraphQL, once: `viewer`, `user`, `organization`, `repositoryOwner`, `repository` (three repositories), `rateLimit`, teams, `topic`, `resource`, `node` and `nodes` by ID, as the same four, and anonymously (refused). The organization roles probe is a 404 on Free. It reads every in-scope type through `Query` but not each field: a field-by-field read per type, as owner and as the App, is still to do. What it settled:

- **Emails and profiles.** Every persona's `GET /user/emails` was a 404, as their tokens lack `user:email` (accepted `user, user:email`), so the addresses' bodies are still believed; `GET /user/public_emails` was `[]` with no scope asked; `GET /users` pages by `since` with `rel="first"` as a URI template; the hovercard shows `Member of @org` as `GET /user/orgs` decides and `Joined GitHub this month` 5 days after sign-up across a month's end, and answers 422 for the flagged `ghtwin-charlie`. Still to capture: `GET /user/emails` with a `user:email` token, a public primary address, a hovercard with a `repository`, `issue` or `pull_request` subject, for a user in two organisations and for an account older than a month, `bioHTML`, `companyHTML` and `websiteUrl` of a full profile, and `User.organization` and `organizationVerifiedDomainEmails`.
- **Follows and keys.** Every persona follows no one and has no keys or social accounts, so those lists are `[]`, the follow checks 404 with the operation's `documentation_url` and an empty `X-Accepted-OAuth-Scopes`, `GET /user/keys` and `/user/ssh_signing_keys` (and by ID) 404 to tokens without the key scopes, naming them, and `GET /user/social_accounts` answers with no scope. Still to capture: `PublicKey`'s node ID, the provider and `displayName` of a Mastodon, Bluesky and generic URL, and `GET /user/keys` with a `read:public_key` token.
- **Stars and watching.** Every read was empty (no persona had starred or watched anything, and none was subscribed automatically, creators and members with push included); `/users/{u}/subscriptions` with none is a 204 with no body; charlie gets a 404 on `sandbox-a`'s stargazers and subscribers, though it is public ([domain](domain.md#stars-and-watching)).

**`org-apps`** (`20261209T020328Z-org-apps`) **and `org-lifecycle`** (`20261209T020633Z-org-lifecycle`): what they settled is in [REST organisation](rest-organisation.md#what-each-viewer-gets) (the App's JWT and tokens, who sees a private App, `remove-member`'s 404 and deprecation, the membership writes' scopes) and in the [operations table](../internal/github/optable/optable.go).

**Invitations.** GitHub allows **50 invitation-type changes per organisation per 24 hours**, and role changes count: `PUT /orgs/{org}/memberships/{user}` answered 403 "You have exceeded the organization invitation rate limit of 50 per 24 hours", and `POST /orgs/{org}/invitations` 422 "Over invitation rate limit" well before 50 (seen 2026-12-03; neither exchange is kept, and both are worth recording as owner-only answers). A repeated invitation of the same pending user answered **201** with the existing invitation, and cancelling an invitation twice **204** both times.

**`org-writes`**, in pieces (2026-12-10 and 2026-12-13, a write every 8 s):

- **How many repositories one account creates in a short time is limited, whatever the pace.** Admin's third creation request was refused by the secondary content-creation limit on 2026-12-09 (02:10:41Z, and again an hour later on the first) and on 2026-12-10 (03:20:33Z), a 403 with no `Retry-After`; the partial capture `20261210T031502Z-org-writes` ends in it. Over GraphQL it is `RATE_LIMITED` "You have created too many repositories, too quickly." on `createRepository`, 3.5 hours after the last creation (`20261213T170131Z-org-writes-graphql` 044, replayed as the `repository_creation_limit` fault). So the pieces share one repository, `cap-writes`.
- GitHub let alpha, a plain member, **create a team** (201) and delete it as its maintainer (204), and remove a team's repository grant while a member of that team (204).
- `PATCH /repos` took `{"has_issues":"yes"}` (200, not 422); a second identical `POST /user/social_accounts` was a 201; removing charlie as an outside collaborator kept his org invitation.
- GitHub took an 81-character status message; `updateSubscription` needs `notifications` (a `repo` token refused) and `removeOutsideCollaborator` `admin:org` (`write:org` refused); an org member is `FORBIDDEN` there, not `UNPROCESSABLE`.
- `delete` (`20261213T170509Z-org-writes-delete`): alpha's 403 and admin's 204 named no accepted scope (the repository was private), and the 404 after named `repo`.

**`search`** (2026-12-13, 18:07Z) found **admin flagged** ([things we learned](test-org.md#things-we-learned)): each of admin's repository searches was a 422 "User flagged as spammy.", user search no longer finds admin, and an anonymous `GET /users/ghtwin-admin` is a 404. The rest settled: user search hides a flagged account, a negated `type:` filters nothing, a login keyword's last word matches by prefix, a user sort's ties come in best-match order whichever the direction, an anonymous search's 422 has no `Accept-Ranges`, and the index lags a star (a search in the same second missed it, 6 s after found it; in the second of the unstar still found it, with `stargazers_count` already 0, 31 s after not). A star's `X-Accepted-OAuth-Scopes` on a public repository is `public_repo, repo`. All of it is modelled, the lag as `search_delay` reaching stars ([REST organisation](rest-organisation.md#search), [consistency](consistency.md#search)).

## Card 050 progress

Milestone 2 (issues, card [050](../tasks/ready/050-capture-issues.md)), captured 2026-12-03 (15:00Z to 15:27Z) as `admin` (owner), `bravo` (a collaborator with write), `charlie` (the flagged non-member, with no pending invitation) and `anon`. `alpha` was an owner that day, so she is not used. Two scenarios, each in its own throwaway public repository:

- `issues-rest` (`captures/20261203T151350Z-issues-rest`, 627 exchanges), the whole list **once per REST API version** on fresh issues, labels and milestones: create as bravo, charlie, admin and its refusals (422, 401, 404); edit each field and a no-change edit, each followed by a read of the issue (where an `updated_at` bump shows); close with each state reason (none, `not_planned`, `duplicate`, `completed`), reopen (with and without `reopened`); lock and unlock with each viewer; comments (create, edit, delete, get, list with `since` and paging, the repository list with sorts, pin and unpin); issue labels and repository labels; assignees and the assignable checks; milestones, and what deleting one does to an issue; reactions on issues and comments; events (repository, issue, one event) and the timeline; sub-issues and dependencies; org and repository issue types; every list filter and sort of `GET /repos/.../issues`, the `Link` header followed in all five rels; `GET /issues`, `/user/issues`, `/orgs/{org}/issues`; `search/issues` and `search/labels`.
- `issues-graphql` (`captures/20261203T150556Z-issues-graphql`, 157 exchanges), once: all 38 mutations, each as a permitted and a denied viewer where the viewer could be made to differ (but the four below), and reads of `Repository.issues` with every argument (`states`, `orderBy`, `filterBy`, `first` 100 and 101, `last`, `after` and a bad cursor), `issue`, `issueOrPullRequest`, comments, `timelineItems` (with `itemTypes`), labels, milestones, issue types, `search(type: ISSUE)`, `viewer.issues`, `node` and `nodes`, as admin, bravo and charlie.

What the captures showed, beyond what the [issues domain](domain-issues.md) says:

- **charlie's content is invisible to everyone else.** Its issue is created (201) and it can read its own, but admin and bravo get 404 for it and GraphQL says "Could not resolve to a node" (`closeIssue`, `minimizeComment` and the like fail for admin). A flagged account's content is shadowed, so `author_association` and non-member authorship were not recorded as others see them. Declared as the flagged-account cause.
- **User accounts have no issue types**: `GET /user/issue-types` answers 403 "Must have admin rights to Repository." to admin and bravo, so its create, update and delete are `out` of scope.
- admin's token (`admin:org`, `repo`, `gist`, `delete_repo`) lacks the scope for GraphQL `createIssueType`; REST create and update work.
- A locked issue refuses a non-collaborator's comment with 403 "Unable to create comment because issue is locked."; a collaborator with write may comment.
- Anonymous GraphQL is 403 "API rate limit exceeded" (not the usual refusal) once the machine's 60 anonymous REST requests an hour are spent; the capture's anon budget is 38 requests across both versions, and something else on the machine had spent 53 in the hour before (the run waited for the window to reset).

**Not recorded yet:**

| Operation or surface | Why |
| --- | --- |
| `issues/list-dependencies-blocking` in 2026-03-10 | the anonymous budget ran out in the second pass; ask as `admin` or `bravo` |
| Every operation as the read-only member, the outside collaborator and the Apps | `delta`, `outsider` and the writer App (card 046), the reader App (1Password) |
| The permitted case of four GraphQL mutations: `unmarkIssueAsDuplicate`, `minimizeComment`, `unminimizeComment` (admin could not see charlie's issue and comment), and `createIssueType` (scope); `closeIssue` as a duplicate and `reopenIssue` of charlie's issue failed for the same reason | re-run with bravo's issues; `createIssueType` needs a token with `write:org` |
| Issue transfer by REST (no operation), the writer App as an author, the non-member's _visible_ comment | card 046's personas |
| GraphQL field-by-field reads per type (`graphql.txt`'s 563 fields) | the queries read the core fields only |
| Timeline events for rename, cross-reference, mention and subscription by other actors; issue templates; pinned issues list; `since` on events | not asked yet |

Every row but the personas' has a script step now, in `issues-rest.sh`, `issues-graphql.sh` and `issues-fields.sh` (every in-scope field of 78 types), run in [the runbook's sittings](test-org.md#runbook-milestone-2s-captures). Keep the first runs: they hold what an owner-alpha and a flagged charlie see. Then the `later` previews (`artifacts`, `issue-field-values`, `relates_to`, suggestions) can be probed as admin and moved in or out.

## Card 051 progress

Milestone 3 (the git database, card [051](../tasks/ready/051-capture-git-database.md)), captured as `admin` (owner), `bravo` (a collaborator with write, an org member), `charlie` (the flagged non-member, with no pending invitation) and `anon`.

**`git-rest`** (2026-12-03, 15:34Z to 15:47Z, `captures/20261203T153415Z-git-rest`, 668 files), **once per REST API version**, in a throwaway public repository (`cap-git-<run>`, auto-init) and a private one (`-priv`):

- **blobs**: create as bravo, admin (utf-8, base64, default encoding, empty, unicode, duplicate content) and its refusals; read as all four viewers, base64 and `raw` media, unknown, malformed and short SHAs, a tree or commit SHA.
- **trees**: create with a base tree, inline `content`, modes 100644, 100755, 120000, 040000 and 160000, nesting, deletion (`sha: null`), no base tree, empty; 14 refusals (unknown blob, bad mode, no path, `..`, `.git`, wrong type, both `sha` and `content`, bad base tree); read plain and `recursive` (`1`, `true`, `0`), by tree SHA, commit SHA and branch name, unknown, wrong type.
- **commits**: create as bravo and admin with the default identity, custom author and committer dates (an offset date), root, merge, no `parents`, author only; refusals (unknown tree and parent, blob as tree, tree as parent, bad date, no email, no message, no tree, a `signature`); read each, unknown, short SHA, by branch name.
- **refs**: create (branch, nested branch, lightweight tag, `refs/notes`, `refs/custom`, a blob or tree target) and the 422s; get, `matching-refs` with prefixes and paging; update (fast-forward, non-fast-forward, `force`, unknown, non-commit, nonexistent, default branch); delete and delete again.
- **tags**: annotated tag objects (custom and default tagger; of a commit, blob, tree and tag), their refs, `GET git/tags`, `GET tags`, the 422s.
- **protected branch**: branch protection (a `later` operation) set as scaffolding with `enforce_admins` on and off, then update, force-update, delete and a contents write by bravo and admin; removed after.
- **the neighbours**: contents (create, update, delete, a stale `sha`, a missing one, get as file, directory and root, `ref` as branch and SHA, `raw` and `object` media, readme, the tarball and zipball 302s), branches (list, get, rename, merge, a refused rename), commits (list with `sha`, `path`, `author`, `since` and `until`; get; compare with three dots, two dots and the same ref; `branches-where-head`), `hash-algorithm`, `contributors`, `search/commits`.
- Each repository-scoped read is asked as all four viewers for the public repository and as admin, bravo, charlie and anon for the private one, so the 404 against 401 split is on the record; every write is also asked as charlie and as anon, and once with an invalid token.

What it showed, beyond what the [git domain](domain-git.md) says:

- **The API is not strict where one expects it to be.** A blob with `encoding: "latin1"` or a base64 blob that isn't base64 is **201** (stored as is), as is an annotated tag whose `type` does not match its object or is not a type (`foo`), and a commit with a bogus `signature` (its `verification` is `{verified: false, reason: "no_user"}`). Tree refusals are 422 with specific messages (`tree.sha ... is not a valid blob`, `Must supply a valid tree.mode`, `tree.path contains a malformed path component`).
- **`verification` of API-made commits**: a commit from `POST git/commits` is `{verified: false, reason: "unsigned", signature: null, payload: null, verified_at: null}`; one made by the contents API or by `auto_init` is committed by `GitHub <noreply@github.com>`, `verified: true`, `reason: valid`, with the web flow's PGP signature, payload and `verified_at`. The default author and committer of an API commit are the authenticated user's noreply address, and their dates carry the profile's UTC offset (`+1100` here), not `Z`.
- **Refs**: an update that isn't a fast-forward without `force` is 422 `Update is not a fast forward`; a ref that already exists, 422 `Reference already exists`; a bad name or one without `refs/`, 422 with the name in the message; an unknown or non-commit object, 422 `Object does not exist` or `Object is not a commit`; deleting a missing ref, 422 `Reference does not exist`. `GET git/ref/heads` (a prefix, not a ref) is 404.
- **Protected branch** (a public repository on the Free plan can be protected): update, force-update, delete and a contents write all fail as **422 `Changes must be made through a pull request.`** (409 for the contents write; delete: `Cannot delete this branch`), for bravo and for admin when `enforce_admins` is on.
- **Viewer without write**: charlie (a non-member of a public repository) gets **404** (not 403) for every git database write, 401 with no credentials (`Requires authentication`) and 401 `Bad credentials` for an invalid token; reads of the public repository work for all four. In the private repository charlie and anon get 404.
- **Commit reads by short SHA, branch name, tree or blob SHA** are 404 or 422 (`The sha parameter must be exactly 40 characters...`, `Invalid object requested. SHA must identify a commit or a tree.`); `GET git/trees/<branch>` works.
- `search/commits` with `q=repo:owner/name+word` is **422** for admin (a repository in the org is not searchable at that moment, or needs a text term the index lacks): recorded as is. `compare` with two dots is 404; a rename leaves the old name a 301 (`Moved Permanently`) in the second pass.
- GitHub's **secondary rate limit** blocked content creation at 15:51Z, after about 330 writes in 13 minutes on top of the issue captures' hour: 403 "You have exceeded a secondary rate limit and have been temporarily blocked from content creation" (no `Retry-After`). It still refused the first write at 16:15Z, 16:40Z and 17:46Z. The capture scripts stop on it ([budgeting the writes](test-org.md#budgeting-the-writes)); all the milestone's scripts together need about 450 writes.

**Not recorded yet (the next batch):**

| What | Why |
| --- | --- |
| `git-graphql` (`scripts/capture/git-graphql.sh`, written, not yet run): `Repository.object` by oid and by expression, `Commit`, `Tree`, `TreeEntry`, `Blob`, `Tag`, `Ref`, `refs`, `compare`, `blame`, `history`, the six mutations, as admin, bravo, charlie, anon | the secondary rate limit above |
| `git-push` (`scripts/capture/git-push.sh`, written, not yet run): smart HTTP advertisements as each caller, clone, push (fast-forward, new branch with an executable, symlink and binary, tags, non-fast-forward, force, delete, protected branch, callers without write, no credentials), and the API after each; saved as notes (the replay does not send git) | the same limit |
| `repos/merge-upstream`, `repos/create-using-template`, `repos/create-fork` in 2026-03-10; the happy-path `repos/delete-file` (its capture's sha came from the wrong response: only the 409 is recorded here) | not scripted yet (a fork and a template need a second repository: `forks.sh` and `new-repos.sh` did the first); fix the delete step in `git-rest.sh` |
| Every operation as the read-only member, the outside collaborator and the Apps; SSH | no such persona; SSH is out of scope |
| Blob truncation (a large file), a file over 1 MB through contents, `refs/pull/N/merge` (served, believed), a protected branch with required checks or restrictions, signed pushed commits, tags of tags through `git push` | not asked yet |
