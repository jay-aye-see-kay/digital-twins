# Base world

> The example world of `github-twin`: who is who, which token is which viewer, its pull requests, and the stories that can be told on top of it: boundaries, [App writers](#app-writers), [an App reviewer](#app-reviewer), [code owners](#code-owners) and [packages](#packages).

`acme` is a small organisation with a handful of people and three repositories, shaped like the [test org](test-org.md) so that recordings and the twin cover the same kinds of viewer, with the twin's own names:

    go run ./cmd/github-twin --example-world

The clock starts at its last event, so all of it is visible. It is told in Go ([`internal/world`](../internal/world/base.go), with the [story builder](../internal/story/doc.go)) as the twin starts, and is the same each time. A [world of your own](your-own-world.md) is better for a test: small, and changed by nobody else.

## Who is who

| Login | Viewer kind | In `acme` | Test org stand-in |
| --- | --- | --- | --- |
| `owen` | Owner | Owner | `ghtwin-admin` |
| `alice` | Member, public membership | Member; write on `acme/api` and `acme/ops` (direct grants), and on `frank/notes` | `ghtwin-alpha` |
| `bob` | Member, private membership | Member; write on `acme/api` and `acme/ops` | `ghtwin-bravo` |
| `dana` | Member with the base permission only | Member; no direct grants | none yet (the test org plans to downgrade `alpha` temporarily) |
| `mia` | Member with maintain | Member; maintain on `acme/api` (a direct grant) | none: card 046's personas have no maintain role |
| `tom` | Member with triage | Member; triage on `acme/ops` (a direct grant) | none: card 046's personas have no triage role |
| `carol` | Pending invitee | Invited, never accepted | `ghtwin-charlie` while its invitation is pending |
| `dave` | Outside collaborator | Not a member; write on `acme/billing` | planned: `charlie` or a temporarily removed `bravo` |
| `erin` | Non-member | Nothing | the authenticated non-member (`charlie`), as `ghtwin-outsider` was never created |
| `frank` | User account that owns repositories | Nothing | none |
| `acme-reader[bot]` | App installation | Installed on all repositories, read on contents, issues, members, metadata and pull requests (it could write pull requests until this world's last two events) | `ghtwin-app-reader` |
| `acme-ci[bot]` | CI App installation | Installed on all `acme` repositories with `checks:write`, `statuses:write` and `metadata:read` | none |
| `github-actions[bot]` | GitHub Actions, the built-in App | In every world without a registration event; it acts through the twin, which makes a workflow run's jobs, through what a harness says of them, and by a job that a harness gave [its token](actions.md#job-tokens) | the lab's Actions runs (card 147) |
| anonymous | No credential | n/a | n/a |

## Organisation and repositories

`acme` is a Free plan org (the plan numbers are believed), with the base permission `read`, two-factor authentication required, and members unable to create repositories, as in the test org. Every user has two-factor on (an authenticator app) but Bob, who uses SMS (`filter=2fa_insecure` lists him), and Frank and Erin, who have it off; those states are told last, so they don't move any other event's ID. After them come the profiles, also last for the same reason: alice filled in everything (a bio, company Acme, Wellington, a blog, a Twitter username, pronouns, hireable, and a public primary address `alice@acme.test` with a second verified one), bob some of it (a bio, company, Auckland, not hireable, a private primary `bob@acme.test`), and frank a blog, a Twitter username, a private primary and an unverified old address. Everyone else's profile is empty, and every user has the derived noreply address. Last of all, frank gives `frank/dotfiles` the topics `dotfiles` and `shell` and `frank/notes` the topic `notes`; the organisation's repositories have none, so their `updated_at` orders, which the connection tests pin, are as they were. Then the follows, keys and social accounts, told last, after the profiles and the teams, by the story builder's `Existing` handles: bob, erin and frank follow alice, alice follows bob and owen, mia follows frank, dana follows `acme`, and tom followed alice and stopped; alice has an Ed25519 authentication key (Laptop) and a signing key, bob an RSA key, and frank an ECDSA key after removing an older Ed25519 one; alice links x.com, LinkedIn and Mastodon (hachyderm.io) accounts, bob a blog (generic), and frank Bluesky after taking down Twitter. No base-world token has a key scope, so `GET /user/keys` and `/user/ssh_signing_keys` are 404 to them, as on GitHub; a test that reads them issues its own token. `owen` created it, then the members joined, and `carol` was invited. Her invitation is from April 2025 and GitHub's expire after seven days, so the very last event is the harness setting the invitation lifetime to 0, never: she stays pending at whatever clock a test runs, and a test that wants expiry sets a lifetime through `/__control/invitation-limits` ([rate limits](rate-limits.md#invitations)).

| Repository | Visibility | Permissions | Test org stand-in |
| --- | --- | --- | --- |
| `acme/api` | public | `alice` and `bob` write and `mia` maintain (direct grants), everyone else read | `sandbox-a` (PR scenarios) |
| `acme/ops` | private | `alice` and `bob` write and `tom` triage (direct grants), other members read through the base permission; hidden from everyone else | `private-sandbox` (404 and 403 checks) |
| `acme/billing` | private | members read through the base permission, `mia` triage through the `platform` team, `dave` write as an outside collaborator | `private-collab` |
| `frank/dotfiles` | public | `frank` admin, read for the rest | none |
| `frank/notes` | private | `frank` admin, `alice` write; hidden from everyone else | none |

All have an initial commit on `main` (a README, made by the creator when the repository was created: real git objects, [pull request events](pull-request-events.md#git)). There is no second public repository (`sandbox-b`) yet; a card that needs one adds it. What each viewer sees of each repository is `TestEachViewerSeesWhatItsKindShould`.

**Stars and watches** (told last, after the follows, keys and social accounts, on 2025-06-03, so no other event's ID moves): `alice`, `bob`, `erin` and `frank` star `acme/api` (`dana` stars it and takes it back), `alice` stars the private `acme/ops` (which only acme's members see in her list), `dave` `acme/billing`, and `erin` and `alice` `frank/dotfiles`; `frank/notes` has none. A star bumps its repository's `updated_at`, so acme's are starred in the order they were last updated before (api, ops, billing) and keep it. `alice` watches `acme/api` and `acme/ops`, `dave` `acme/billing` and `frank` `frank/dotfiles`; `bob` ignores `acme/api`, which is no watch. Nobody is subscribed automatically ([stars and watching](domain.md#stars-and-watching)). The story builder's `Star`, `Unstar`, `Watch`, `Ignore` and `Unwatch` tell them.

## Teams

`owen` created acme's three teams, so he maintains each; they are told after the two-factor states, so no earlier ID moves. Only `mia` gains a permission through one: every other persona's is what it was before teams.

| Team | Privacy | Members | Repositories |
| --- | --- | --- | --- |
| `engineering` | closed | `owen` and `alice` maintain it, `bob` is in it | write on `acme/api` |
| `platform` | closed, `engineering`'s child | `owen` maintains it, `mia` is in it | triage on `acme/billing` (and `engineering`'s write on `acme/api`, below `mia`'s maintain) |
| `security` | secret, notifications off | `owen` and `mia` maintain it | read on `acme/ops` |

Members of acme see `engineering` and `platform`; only `owen` and `mia` see `security`. `dana`, `tom`, `carol`, `dave` and the rest are in none. The test org has no team; `org-writes.sh` makes one with a child, a member and a repository.

## Tokens

Every viewer has a bearer token, issued at the end. They are obviously fake (`fake-token-<login>`), so they can sit in docs and scripts, and nothing else accepts them:

| Viewer | Token |
| --- | --- |
| `owen`, `alice`, `bob`, `dana`, `mia`, `tom`, `carol`, `dave`, `erin`, `frank` | `fake-token-<login>`, for example `fake-token-alice` |
| `acme-reader[bot]` | `fake-token-acme-reader-installation` |
| `acme-ci[bot]` | `fake-token-acme-ci-installation` |
| anonymous | none: send no `Authorization` header |

A user's token has gh's default scopes plus `user` (`gist, read:org, repo, user`), and the owner's also `admin:org` and `delete_repo` (`world.Scopes`), so every implemented field reads for the viewer it's meant for, and only the owner passes GraphQL's `admin:org` check ([token scopes](server.md#token-scopes)). A test that needs a narrower token issues its own. The bot's token has none.

`acme-reader` is registered with a homepage, the permissions it asks for, and a public key. Its RSA key is derived from the App's slug (`internal/appkey`), so every run has the same key and nothing secret is committed: `go run ./cmd/app-key acme-reader` prints the private key in PEM, for signing the App's JWT by hand (`world.AppKey()` in tests). It reviewed `acme/api#3` when its installation had `pull_requests:write`; owen took that down to read in the last two events, so every test meets it read-only. The bot's fixed token stands in for an installation token; one made through `POST /app/installations/{id}/access_tokens` expires an hour after it is made ([server: Apps](server.md#apps)).

`acme-ci` is installed at the end. It uses the same slug-based fixture key derivation: `go run ./cmd/app-key acme-ci` prints its private key for local use, and tests can use `world.CIAppKey()` or the fixed installation token `world.CIAppToken`. It has reported no check runs of its own.

**GitHub Actions**: `acme/api` has a CI workflow, `world.CIWorkflow` (`.github/workflows/ci.yml`, named `CI`), which ran twice on the head of `acme/api#11` (`rework-routes`), as a workflow on both `push` and `pull_request` does: run 1 for alice's push (titled with the commit's subject, `Serve /metrics`) and run 2 for the pull request (titled with its title). Each has a `build` job (four steps, the first taking a second) and a `lint` job (three steps), all passing, with a [log](actions.md#logs) for each step, and each `build` leaves a JUnit report, the [artifact](actions.md#artifacts) `world.TestReport`. `main` and `acme/api#3` have no Actions checks; #3 keeps its statuses. The twin queues the jobs, and the story plays their runner: `w.Repo("acme/api").Workflow(world.CIWorkflow, "CI").By("alice").Plans("build", "lint")`, then `.Run(sha, "pull_request").Job("build").Steps(...).Logs(...).Artifacts(...).Starts().Succeeds()` ([checks](checks.md#github-actions)). No commit of the base world has the file, so none of its pushes [starts a run](actions.md#what-a-workflow-file-starts); of one that does, `.Started(sha, "push")` is the run.

`world.Viewers()` lists the shared test matrix (the CI App is used separately in CI workflows), and `world.Token(login)` builds a user's token:

    curl -H "Authorization: Bearer fake-token-erin" http://127.0.0.1:8080/orgs/acme

Dates are fixed, all in 2025 and in the order things happen: `frank` joins in January, `mia` and `tom` last, on 2025-03-31, `acme` is created on 2025-04-07, the repositories on 04-08, the reader App on 04-14 and its and the users' tokens on 04-15.

## Pull requests

Twenty pull requests, told in [`pulls.go`](../internal/world/pulls.go) from 2025-04-16 to 2025-06-03, after the tokens (the pull requests are the last events, so the default clock starts at 2025-06-03 09:30). The files are small Go and Markdown ([`pulls_files.go`](../internal/world/pulls_files.go)), so patches and review comments read like a project. A comment is placed on a line by its text, so editing a file doesn't leave it on the wrong line. The story only changes in one pull request files that nothing else merged in parallel changes, because the twin merges without finding conflicts. Their mergeability is the twin's own test merge.

Every repository has GitHub's ten default labels (`bug` among them); `acme/api` adds its own (`feature`, `docs`, `wip`, `release`), milestones `v1.0` (closed on 05-20) and `v1.1`, and a review rule on `main` (one approval, stale approvals dismissed). Main starts with a scaffold of alice's that owen pushes straight to it, as an admin the rule doesn't hold, so pull requests modify files. Authors are alice and bob (write), dave (write on billing as an outside collaborator) and frank (his own repositories). Others act as reviewers and commenters: dana (base read, so her approval doesn't count towards a rule), erin (a non-member, on public repositories), owen, and the App's bot (read).

| Pull request | Author | State | What it is for |
| --- | --- | --- | --- |
| `acme/api#1` Add a health check endpoint | alice | merged (merge commit) 04-16 | Small and complete: approved with an inline comment, branch deleted. Erin comments on it a month after the merge (that bumps `updatedAt`), bob reacts. In `v1.0` |
| `acme/api#2` Fix the pagination off-by-one | bob | merged (squash) 04-17 | Changes requested with an inline comment, replied to, thread resolved, then approved |
| `acme/api#3` Rework configuration loading | alice | open | The busy one: 5 commits in three pushes; reviews from bob (comments on three places, one a range), dana, erin and the bot; replies, one thread resolved, two outdated by a push; bob's approval, then a later push (a stale approval); dana's approval, which a rule doesn't count. Reactions on the PR, a comment and a review comment. In `v1.1` |
| `acme/api#4` WIP: Add rate limiting | bob | open, draft | A draft that stays one. Label `wip` |
| `acme/api#5` Remove deprecated v1 routes | alice | closed 04-24 | Changes requested, closed without merging |
| `acme/api#6` Update the README badges | bob | merged (rebase) 04-25 | Docs; approval with no body |
| `acme/api#7` Add request logging | alice | open | Opened as a draft and made ready; **a burst of comment, reaction, review comment and reaction in one second** (05-05 11:30:00) |
| `acme/api#8` Fix a typo in the README | bob | merged (squash) 05-06 | Opened, approved and merged within two minutes |
| `acme/api#9` Refactor the handlers | alice | merged (squash) 05-12 | Five commits, one authored by an email that maps to no account; bob's request for changes **dismissed** by alice, bob approves later; erin comments (edited) and reacts to a review comment. In `v1.1` |
| `acme/api#10` Add the OpenAPI spec | bob | merged (squash) 05-14 | **Commits dated November and December 2024**, closed and reopened, locked and unlocked. In `v1.1` |
| `acme/api#11` Serve /metrics | alice | open | A **force push** replaced its two commits with one; approved after; title edited |
| `acme/api#12` Hotfix: answer the health check with JSON | bob | merged (merge commit) 05-19 | **Base is `release`**, not `main` |
| `acme/ops#1` Add the deploy runbook | bob | merged (squash) 05-02 | A private repository |
| `acme/ops#2` Update the on-call rota | alice | open | Review requested of bob, who approved with an inline comment (which ended the request) |
| `acme/ops#3` Rotate the TLS certificates | bob | open, draft | dana comments (base read on a private repository), alice's inline review comment |
| `acme/billing#1` Add invoice export | dave | open | An **outside collaborator's** pull request; alice (base read) comments inline, dave replies; the thread is unresolved |
| `acme/billing#2` Fix rounding of totals | dave | merged (merge commit) 05-09 | Comment, merge and branch deletion **in one second** |
| `acme/billing#3` Spike: usage-based pricing | dave | closed 05-21 | A draft, closed |
| `frank/dotfiles#1` Add a fish config | frank | merged (squash) 06-02 | A user-owned public repository; erin comments and reacts |
| `frank/notes#1` Meeting notes (April) | frank | open | A user-owned private repository; alice (a direct grant) approves |

So later cards can say "acme/api#5" (closed, rejected), "acme/api#3" (the busy open one), "acme/api#9" (dismissed review), "acme/billing#1" (an outside collaborator, a private repository, an unresolved thread). `TestBasePullRequestCast` and `TestBaseWorldCoversWhatItPromises` in `internal/projection/prproj` pin the table and the variety above.

### Plain issues

Three plain issues ([`issues.go`](../internal/world/issues.go)), told among the last pull requests. Issues and pull requests share each repository's numbers, so each takes the number after its repository's last pull request, and no pull request's number moved.

| Issue | Author | State | What it is for |
| --- | --- | --- | --- |
| `acme/api#13` The health check answers 405 to HEAD | erin | closed (completed) 05-20, by bob | A non-member's issue on a public repository: bob comments, alice labels it `bug`, assigns bob and puts it in `v1.1`, erin reacts |
| `acme/api#14` Document the rate limits | dana | open | A base-read member's question, labelled `docs` by mia (maintain), unassigned |
| `acme/ops#4` Renew the staging certificate by hand | tom | closed (not planned) 05-28 | A triager's issue in the private repository, which erin and anonymous never see; alice comments |

`acme/api` has four open pull requests and one open plain issue, so REST's `open_issues` reads 5.

## Boundary stories

Small targeted stories, each told on top of the base world, that put a consumer at a boundary where syncs break. Each has a public repository of its own in `acme` (created by owen, alice and bob given write), and is dated after the base world and after the story before it, so any of them can be told together:

    go run ./cmd/github-twin --stories sync-window,backfill

They are in [`stories.go`](../internal/world/stories.go), and Go tests have them by `world.Tell(names...)`.

| Story | Repository | What it sets up |
| --- | --- | --- |
| `page-edge-pulls` | `acme/pages` | 101 pull requests by alice, #51 closed: exactly 100 open (REST's default `state`, GraphQL `states: OPEN`) and 101 in all |
| `page-edge-nested` | `acme/nested` | #1 has exactly 100, and #2 exactly 101, commits (one push), files, issue comments, reviews, review threads, comments in one review and comments in one thread. bob's review comments on every file; alice replies in its first thread n−1 times (each reply is a review), so REST's review comments of the pull request are 2n−1 |
| `sync-window` | `acme/sync` | Eight pull requests; #1 is updated a second before `SyncEdge()` (2025-08-04 12:00:00), #2 at it, #3 a second after, and #7, #5, #8, #4 and #6 in that order in the one second of `SyncTie()`, with five comments on #6 in that second |
| `backfill` | `acme/backfill` | Seven pull requests opened on 2025-09-01 at 09:00:00, 09:59:59, 11:00:00 (two in that second), 11:30, 14:59:59 and 15:00:00: the 10, 12 and 13 o'clock hours are empty. #1 is commented on at 13:30, so windows by `updatedAt` differ from windows by `createdAt` |
| `pagination-under-change` | `acme/churn` | Six pull requests a second apart, #6 with five files and five comments. Nothing changes in the story: its tests change an earlier page between pages |
| `old-commit-dates` | `acme/history` | #1's commits are authored and committed in 2019, authored in 2020 and committed at the push, and authored at the push but committed in 2021; a second push brings a commit dated 2018 |

The tests ([`stories_test.go`](../internal/world/stories_test.go)) read each over HTTP as a consumer does, with alice's token, through both APIs, following `rel="next"` and `endCursor` to the end. They assert what a sync relies on, and cite the evidence for each rule:

- **Page edges.** A page that is exactly full has no next page: no `Link` at all on a single full REST page, no `rel="next"` on the last, `hasNextPage: false` (captured at page sizes 1 and 2 in `ties`; at 100 it is the same arithmetic, believed). 101 is a full page and one, with nothing lost or repeated, on every nested connection and its REST list, and the two APIs list the same items in the same order. `per_page` over 100 is 100 with `per_page` kept in the `Link` (captured, `page-cap`); `first: 101` is `EXCESSIVE_PAGINATION` (captured, `reads`); `last: 100` of 101 has a previous page.
- **Sync windows and ties.** Walked newest and oldest first in pages of 1, 2 and 3, ties break by ID in the sort's direction whatever order the bumps came in, on both APIs (captured, `ties`); a sync that stops at the first pull request before the edge has everything at or after it. `since` keeps a comment at the edge, drops one a second before, and rounds a fraction up (observed, [REST pull requests](rest-pull-requests.md#query-parameters)); same-second comments come back by ascending ID. That is captured for a pull request's own comments and GraphQL (`ties`), but on the repository-wide `issues/comments` list it is the twin's choice: GitHub's same-second order there follows no rule (captured, `edges` 116–123; a declared divergence in the [fidelity replay](fidelity.md)).
- **Backfill.** Paging by creation or by update and bucketing into hours gives the empty hours empty, 09:59:59 in 09 and 11:00:00 in 11, and the same-second pair in ID order (by ID in the sort's direction: captured for `updated`, believed for `created`).
- **Pagination under change.** An oldest-updated-first sync reads #1 and #2, then #1 is commented on. GraphQL's keyed cursor goes on after #2 and meets #1 again at the end; REST's offset page skips #3 for this pass (believed: nothing captured yet changes a list between pages). The same for a deleted comment on an earlier page of #6's comments. A file pushed that sorts before the first page makes both APIs repeat one file, because GraphQL's cursor on files is a position (observed).
- **Old commit dates.** Author and committer dates are kept exactly on both APIs, in push order not date order, with the same SHAs, and the pull request's `updatedAt` is the second push's time (captured, `pr-bumps`), so a sync by `updatedAt` finds it.

Not covered: reactions at 100 and 101 (a pull request can have at most eight reactions from each of the base world's eleven accounts, 88 in all), and labels and assignees at the edge.

## App writers

`app-writers` ([`appwriters.go`](../internal/world/appwriters.go)) is a story like those above, but it sets up identities, not a boundary: Apps that automate pull requests, for [App writers](app-writers.md) and its [worked example](app-writers.md#a-review-gate).

| App | Grants, besides `metadata:read` | Differs from `gate` in |
| --- | --- | --- |
| `gate` (`world.Gate`) | contents read, pull requests write, checks write | the one to test |
| `critic` | the same | the actor: another App |
| `mender` | contents **write**, pull requests write, checks write | the grant for verdicts, dismissals and resolving |
| `watcher` | all three read | it writes nothing |

All belong to `acme` and are installed there on **selected** repositories, `acme/shop` and `acme/api`. `gate` is public, so it is also installed on all of `globex`, frank's organisation: one actor, two installations. Each has a homepage, permissions, a client ID (`world.WriterClientID(slug)`) and a synthetic key (`appkey.For(slug)`).

| Repository      | Visibility | For                                                              |
| --------------- | ---------- | ---------------------------------------------------------------- |
| `acme/shop`     | private    | The work. #1 is alice's open pull request, #2 dana's plain issue |
| `acme/api`      | public     | Selected and public: the base world's pull requests              |
| `acme/site`     | public     | **Not** selected: readable, not writable                         |
| `acme/vault`    | private    | Not selected: hidden                                             |
| `globex/portal` | private    | Only `gate`'s other installation reaches it                      |

The last three have an open pull request #1 each. `acme/shop#1` changes `price.go` and adds `price_test.go`. `release` left `main` a commit ago, so changing the base to it adds `CHANGELOG.md` to the diff and leaves the head. Around it: bob (a member with write) is asked to review and hasn't, dana (base read) left a comment-only review with a thread, dave (an outside collaborator with read) commented, and erin can't see it. There is no verdict and no branch rule: a test that needs either adds it. The story's last event puts `acme` on the Team plan, as a private repository has [branch protection](domain-branch-protection.md#causes) only on a paid one.

**Tokens.** There are none for these Apps. [`apptest`](../internal/github/apptest/apptest.go) makes them as a consumer does, by exchanging the App's JWT:

```go
f, apps := newAppWriters(t) // in the REST, GraphQL and server test packages
full := apps.Token(world.Gate, world.Org, apptest.Ask{})
narrow := apps.Token(world.Gate, world.Org, apptest.Ask{
	Repositories: []string{"shop"}, Permissions: map[string]string{"checks": "write"},
})
f.send(http.MethodPost, "token:"+full.Token, path, body) // REST; GraphQL: f.ask("token:"+full.Token, query)
```

Each call is a new token, good for an hour on the simulated clock. `apps.Token(world.Gate, world.OtherOrg, ...)` is the other installation's. The tests, `TestAppWriterReach` (REST), `TestAppWriterReachGraphQL` and `TestAppWriterIdentities` (the public server, with replay), prove the grants and the reach with check runs; `TestAppMarkerLifecycle` and its neighbours do so with [marker comments](app-writers.md#marker-comments), `TestAppReviewSubmission` and its neighbours with [reviews](app-writers.md#reviews), and `TestAppThreadLifecycle` and its neighbours with [inline comments and threads](app-writers.md#inline-comments-and-threads).

## App reviewer

`app-reviewer` ([`appreviewer.go`](../internal/world/appreviewer.go)) is for an App driven by its [webhook](webhooks.md).

- **The App**, `reviewer` (`world.Reviewer`), is private to `acme` and installed there on `acme/ledger` alone, with checks, contents and pull requests write, issues and metadata read. It subscribes to every event those let it have.
- **Its webhook** is active and sends JSON, signed with `world.ReviewerHookSecret`, to `http://127.0.0.1:8181/webhook`. `world.AppReviewer(url)` tells the same story with another URL, such as a test's own listener's.
- **`acme/ledger`** is private. alice and bob have write. #1 is alice's open pull request, changing `balance.go`; nobody is asked to review it or has.
- **acme is on the Team plan**, told last, as a private repository's branch protection needs it. The story protects nothing: its owner does, over the API.

There is no token for it: `apptest`'s `Token` makes one as above, and `JWT` signs as the App itself.

[`examples/reviewer`](webhooks.md#a-worked-example) is an App to run against it.

## Code owners

`code-owners` ([`codeowners.go`](../internal/world/codeowners.go)) shows [CODEOWNERS](domain-branch-protection.md#codeowners) end to end.

**`acme/checkout`** is public. alice, bob and dana have write, and so has the `engineering` team. `main` is protected: one approval, and a code owner's review. Its `.github/CODEOWNERS`:

```
# Who reviews what: the last line that matches a file wins.
*           @acme/engineering
/payments/  @dana @zoe
/docs/      @alice
```

Nobody is called zoe, so `GET /repos/acme/checkout/codeowners/errors` has her as an unknown owner, and dana alone owns `/payments/`.

The pull requests are all alice's, and each owner asked was asked by the file:

| # | Changes | Asked now | Reviews | `reviewDecision`, `mergeStateStatus` | Shows |
| --- | --- | --- | --- | --- | --- |
| 1 | the root and `/payments/` | dana, `engineering` | none | `REVIEW_REQUIRED`, `BLOCKED` | A user and a team asked, and waiting |
| 2 | the root | nobody | bob approved | `APPROVED`, `CLEAN` | A member's approval ends the team's request and is the owner's: it can merge |
| 3 | the root, then `/payments/` | dana | bob approved, before the second push | `REVIEW_REQUIRED`, `BLOCKED` | A later push brings in a second owner. The team isn't asked again, and the merge waits for dana |
| 4 | `/payments/` | nobody | none | `REVIEW_REQUIRED`, `BLOCKED` | A draft asks nobody. Marked ready, it asks dana |
| 5 | `/docs/` | nobody | bob approved | `REVIEW_REQUIRED`, `BLOCKED` | Its only owner is its author, so no approval is enough |

mia has write too, through `platform`, `engineering`'s child team. Her review of #1 is refused while `engineering` is asked ([P24](domain-pull-requests.md#a-teams-request)). [`TestCodeOwnersStory`](../internal/world/codeowners_test.go) reads each state over both APIs.

## Packages

`packages` ([`packages.go`](../internal/world/packages.go)) has [container and npm packages](packages.md) to pull, install, read and delete.

**`acme/depot`** is private. alice and bob have write, and other members read through the base permission.

| Package | Pushed by | Linked to | Versions, oldest first | Shows |
| --- | --- | --- | --- | --- |
| `acme/depot/server` | owen | `acme/depot`, by its label | `1.0`; one with no tag; `1.1`, `latest` and `nightly` | Tags that moved: `latest` left `1.0`, and `nightly` left a version with none. The three share a layer, and have a description and a licence |
| `acme/signer` | owen | nothing | `1.0` | A private package that no repository speaks for |
| `acme/cli` | owen | nothing | `linux/amd64` and `linux/arm64`, with no tag; their index, `1.0` and `latest` | A multi-platform image: three versions |
| `frank/shell` | frank | nothing | `latest` | A user's own package |
| `acme/handbook` | owen | nothing | `1.0` | An internal package |
| `@acme/label` (npm) | owen | nothing | `1.0.0`, `stable`; `1.1.0`, `latest`; `2.0.0-beta.1`, `next` | Dist-tags, a prerelease and a `bin` |
| `@acme/pallet` (npm) | owen | `acme/depot`, by its `repository` | `0.1.0`, `latest` | A dependency to resolve: `@acme/label` at `^1.0.0` |

Each is read by [another rule](packages.md#who-may-do-what), and [`TestPackagesStory`](../internal/world/packages_test.go) reads it as every viewer:

| Package | Visibility | Who reads it |
| --- | --- | --- |
| `acme/depot/server` | private | acme's members, through `acme/depot`, whose access it inherits as it was linked at its first publish. alice and bob write |
| `acme/signer` | private | owen, and dana, who was given read |
| `acme/cli` | public | Anyone, with no credential too |
| `acme/handbook` | internal | acme's members |
| `frank/shell` | private | frank |
| `@acme/label` | public | Anyone with a token; with none it is refused by name, where GitHub answers [401](packages.md#installing) |
| `@acme/pallet` | private | As `acme/depot/server` |

No token here has a packages scope, so to pull what isn't public, or to read any over REST, give somebody one that has `read:packages` ([accounts](server.md#accounts)). REST refuses by name to list acme's packages to a member unless they ask for `visibility=private` or `public`, because of `acme/handbook` ([K2](packages.md#open-questions)).

## Decisions

- **Three repositories, five with frank's.** The test org's four repositories become `api`, `ops` and `billing` (public, private, and private with an outside collaborator); a second public repository can be added when a card needs it.
- **A maintainer and a triager** (`mia` and `tom`), so the levels between write and admin and between read and write have a viewer: without them no comparison sees a `maintain` or `triage` flag, and a bug there goes unseen. Maintain is on the public repository and triage on a private one, so one is above push where everyone can read and the other below push where few can. Their rules are believed (GitHub's docs on repository roles): no persona in the test org has either level yet, and card 046's new ones don't either.
- **The pull requests come after everything else**, so the organisation domain's world is unchanged and its tests' dates still hold; one effect is that repositories' `pushed_at` now moves (a push or a merge), which the pushed-sort tests follow.
- **A story is layered, not a world of its own**: it starts from the base world and adds one repository, so the cast, tokens and viewers are the same everywhere, and a story's tests don't depend on another's.
- **Names are the twin's own, not `ghtwin-*`**: recordings normalise logins anyway, and a world you can talk about ("alice's PR in acme/api") is the goal. The mapping is in the tables above.
