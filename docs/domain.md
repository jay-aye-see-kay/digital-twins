# GitHub domain model

> What the twin models of GitHub, domain by domain: entities, causes, derived state, and the GraphQL and REST shapes served from one projection. Written from GitHub's specs and docs, so every rule is **believed** until a recording settles it. Sections: [organisation domain](#organisation-domain), [pull request domain](#pull-request-domain) (in [its own doc](domain-pull-requests.md)).

## How to read this

- **Known** means a recording against the [test org](test-org.md) settled it and the twin passes its [replay](fidelity.md). Known for this domain (`reads`): what each viewer gets for a private, a collaborator's and a missing repository (404 for anyone who can't see it, the same on GraphQL as `NOT_FOUND`), a bad token's 401, unknown routes and numbers, the 100 page cap and tolerated bad `per_page` and `page`, the `Link` header, the REST API version errors, and GraphQL's pagination errors (including a cursor ignored when no page is selected). A row that still says "observed" or "believed" there has not been replayed.
- **Observed** means seen by hand against real GitHub, with the date, but not stored as a recording. Stronger than believed; the first fidelity pass re-records it.
- Every other rule below is believed, and its source is the spec or doc named beside it.
- **Core fields** are the ones the twin models. Every other field, operation and endpoint on the type returns an explicit "not implemented" error (see [AGENTS.md](../AGENTS.md)).
- **Causes** are the events that change an entity. Events record causes, never effects. Derived state is computed by the projection.
- GraphQL names are `camelCase`, REST names are `snake_case`. Where a table gives one name, both sides use it in that form.

### Sources

| Spec | Version | Stored in `specs/github/` |
| --- | --- | --- |
| GraphQL public schema (fpt, github.com) | Checksum in `pins.env`. docs.github.com serves it at an unversioned URL, so the committed copy is the pin | `schema.docs.graphql`, committed (1.6 MB, 76,600 lines) |
| REST OpenAPI descriptions, one per [API version](#rest-api-versions) (`api.github.com.2022-11-28.json` and `api.github.com.2026-03-10.json`, v1.1.4) | `github/rest-api-description` at commit `d560905` (2026-11-26), a checksum for each in `pins.env` | Not committed (14 MB each, and they change daily). `./specs/github/refresh.sh` fetches them and verifies the checksums; `refresh.sh update` moves the pins. The unversioned `api.github.com.json` matches neither version, so it isn't used |
| gemoji's emoji table (`github/gemoji`, `db/emoji.json`), the shortcodes GitHub renders emoji from (`UserStatus.emojiHTML`) | `github/gemoji` at commit `fadaeaf` (2026-12-14), a checksum in `pins.env` | Committed cut down to each emoji and its aliases, as `internal/emoji/gemoji.json` (80 KB). `refresh.sh` verifies it and `refresh.sh update` remakes it |

Both are public, unauthenticated downloads.

## Organisation domain

### Overview

```mermaid
erDiagram
    ORGANISATION ||--o{ REPOSITORY : owns
    ORGANISATION ||--o{ MEMBERSHIP : has
    ACTOR ||--o{ MEMBERSHIP : "user holds"
    ACTOR ||--o{ COLLABORATION : "user holds"
    REPOSITORY ||--o{ COLLABORATION : grants
    ACTOR ||--o{ REPOSITORY : "owns (user-owned)"
    APP ||--o{ INSTALLATION : "installed as"
    INSTALLATION }o--o{ REPOSITORY : "can access"
    ORGANISATION ||--o{ INSTALLATION : hosts
```

Organisations and users are both accounts that own repositories. Membership links a user to an organisation. A collaboration links a user to one repository, and is how an outside collaborator has access at all. An installation links an App to an organisation, and to some or all of its repositories.

### Viewers

Every read has a **viewer**: who the token acts as. The server resolves it from the credential on every request: a bearer token declared by a `token_issued` event, mapped to a user or an App's bot ([server](server.md#callers)). The matrix below is by viewer kind.

| Viewer | Test org account | Notes |
| --- | --- | --- |
| Owner | `ghtwin-admin` | Admin on every repo in the org, sees full org detail |
| Member | `ghtwin-alpha` (also `bravo`) | Base permission (read) on every org repo, plus any direct grant (write) |
| Outside collaborator | `ghtwin-charlie` on `private-collab`, if it can accept; else `bravo`, temporarily removed from the org | A non-member with a direct grant on a repo. Needs setup, see [persona substitutions](test-org.md#persona-substitutions) |
| Non-member | `ghtwin-charlie` (flagged, so mark recordings from it; clean once its org invite is withdrawn) | Public data only |
| Anonymous | no credential | REST only. GraphQL refuses it with a 403 (observed 2026-11-29, see [server](server.md#what-github-returns-observed-not-yet-a-recording)) |
| App installation, with the permission | `ghtwin-app-reader` | The reader has read on everything, so it only shows the "permitted" side |
| App installation, without the permission | none yet | Needs a narrower App ([backlog](../tasks/backlog/github-app-auth.md)) |

Teams grant repository permissions, and team members appear in collaborator lists at the level a team gives them ([Teams](#teams)). The test org has no team of its own, so team rules are believed from the docs and the one team `graphql-shape` created; the base world's teams are in [base world](base-world.md).

### Identifiers

| Thing | GraphQL | REST |
| --- | --- | --- |
| Database ID | `databaseId: Int` (`Repository` also has `fullDatabaseId: BigInt`) | `id` |
| Node ID | `id: ID!` | `node_id`, the same string |
| Users and orgs | One ID space: the test org (362307611) and its users (362305765, 362317378) are consecutive-ish ([test-org.md](test-org.md)) | Same |

Node ID format, believed from GitHub's "migrating global node IDs" doc: a type prefix, `_`, then URL-safe base64 of a MessagePack array `[0, databaseId]`. Examples (computed, not recorded): the org is `O_kgDOFZhgGw`, `ghtwin-admin` is `U_kgDOFZhY5Q`. Prefixes believed: `O` organisation, `U` user, `R` repository, `BOT` bot, `A` App. IDs above 2^32 use a 64-bit MessagePack integer.

**Legacy node IDs.** GraphQL takes a repository's ID in the format of before 2021 too (`MDEwOlJlcG9zaXRvcnkx`, base64 of `010:Repository1`), and an account's or an App's.

- **Observed** 2026-11-29, by hand, with no capture kept: `node(id:)` finds the repository, `id` is its new ID, and the response ends with a warning:

  ```json
  "extensions": { "warnings": [ { "type": "DEPRECATION", "message": "The id MDEw... is deprecated. Update your cache to use the next_global_id from the data payload.", "data": { "legacy_global_id": "MDEw...", "next_global_id": "R_kgDOV_KiMQ" }, "link": "https://docs.github.com" } ] }
  ```

- **Believed**: every argument that names a repository takes one, a mutation's included, and warns alike. There is one warning for each ID, however often it is given, in the order the document's fields name them, then as a field lists them. An ID that resolves is warned of even if the field then fails. A request that resolves none has no `extensions`; nor does one refused before it runs, one over the 100 `nodes` IDs, or a `rateLimit(dryRun: true)`.
- **Hidden** (believed): a repository the viewer can't see answers as one that doesn't exist, `NOT_FOUND` with no warning.
- **Accounts and Apps** (believed): found by either form, with no warning, as nothing shows one. Whether GitHub warns is open.
- **Not taken**: other types' legacy IDs, but for a commit's ([Git](domain-git.md)), and a repository's spelt any other way. Each is an ID that doesn't decode ([left to do](../tasks/backlog/graphql-legacy-node-ids.md)).

In the twin, database IDs come from the event sequence, so ordering by ID is creation order (see AGENTS.md). Node IDs are derived from the type and database ID, never stored.

### Organisation

An account that owns repositories and has members.

**Relationships.** Owns repositories. Has members (with role and state), outside collaborators (through repository collaborations), and App installations.

**Causes**

| Event | Actor | Effect |
| --- | --- | --- |
| Organisation created | A user, who becomes the first owner | Creates the org and the owner membership |
| Profile changed (name, description, email, location, and so on) | Owner | Bumps `updated_at` |
| Setting changed (base permission, 2FA requirement, member privileges) | Owner | Bumps `updated_at`. Base permission changes every member's effective permission |
| Plan set | The twin harness; GitHub billing in reality | Sets `plan` |
| App installed or its permissions changed | Owner | Changes what the App's viewer sees |

**Derived state**

| Field | Rule |
| --- | --- |
| `updated_at` / `updatedAt` | Believed: bumps on profile and setting changes. Whether membership or repository changes bump it is open |
| `public_repos`, `total_private_repos`, `owned_private_repos` | Counts of repositories by visibility, computed in the tick. The private counts are owner-only |
| `archivedAt` | Null until archived. Archiving an organisation isn't a modelled cause, so it's always null: GraphQL derives it in one place (`archivedAt` in `convert.go`) and a test fails if a cause appears. `User.isSiteAdmin` is always false likewise (no site-admin cause) |

**Core fields.** Present on both sides unless noted.

| Concept | GraphQL (`Organization`) | REST (`organization-full`, or `organization-simple` in lists) |
| --- | --- | --- |
| ID | `id`, `databaseId` | `node_id`, `id` |
| Login | `login` | `login` |
| Name, description | `name`, `description` | `name`, `description` |
| Public email | `email` | `email` |
| Location | `location` | `location` |
| URL | `url`, `resourcePath` | `html_url`, `url` (the API URL) |
| Avatar | `avatarUrl` | `avatar_url` |
| Timestamps | `createdAt`, `updatedAt`, `archivedAt` | `created_at`, `updated_at`, `archived_at` |
| Type | `__typename` | `type: "Organization"` |
| Base repository permission | **Not on `Organization`** (REST only) | `default_repository_permission` (`read`, `write`, `admin`, `none`; owner only) |
| 2FA required | `requiresTwoFactorAuthentication` | `two_factor_requirement_enabled` (owner only) |
| Plan | **Not on `Organization`** (REST only) | `plan` (`name`, `space`, `private_repos`, `seats`, `filled_seats`). **Observed 2026-11-29: a plain member gets it too**, a non-member and an anonymous caller don't (the docs say owner only, and Apps need the "Organization plan" permission) |
| Member privileges that affect reads | `membersCanForkPrivateRepositories` | `members_can_fork_private_repositories`, `members_can_create_repositories` and the other `members_*` flags (owner only) |
| Repo counts | derived from `repositories { totalCount }` | `public_repos`, `total_private_repos`, `owned_private_repos` |

Everything else (the many `*_enabled_for_new_repositories` flags, sponsors, projects, packages, audit log, IP allow lists, and so on) is not implemented. Several REST fields are required by the schema but aren't core (`has_organization_projects`): they are left out of the response, and [REST organisation domain](rest-organisation.md#how-a-body-is-made) says how each served field is decided. `public_gists` and `is_verified` are served as documented constants (`0`, `false`: nothing makes a gist or verifies); `followers` is counted from the follows and `following` is `0`, as an organisation follows no one.

**Connections and endpoints**

| What | GraphQL | REST |
| --- | --- | --- |
| Look up | `organization(login:)` | `GET /orgs/{org}` |
| Repositories | `Organization.repositories(first, after, privacy, visibility, affiliations, ownerAffiliations, isFork, isArchived, orderBy)` | `GET /orgs/{org}/repos?type&sort&direction` |
| Members | `membersWithRole` (edges carry `role`, `hasTwoFactorEnabled`) | `GET /orgs/{org}/members?role&filter` |
| Pending members | `pendingMembers` | `GET /orgs/{org}/invitations` |
| Outside collaborators | none on `Organization`; use `Repository.collaborators(affiliation: OUTSIDE)` | `GET /orgs/{org}/outside_collaborators` |
| Viewer's orgs | `viewer.organizations` | `GET /user/orgs` |
| Installation | none | `GET /orgs/{org}/installation` (App JWT) |

### Repository

**Relationships.** Owned by one account (organisation or user). Has collaborations, a default branch, and (later) pull requests and commits. May be a fork of another repository.

**Causes**

| Event | Actor | Effect |
| --- | --- | --- |
| Repository created | Owner, or a member if the org allows it | Creates the repo, with an initial commit if requested, a direct admin grant for a creating member who isn't an owner (derived from the actor, believed), and GitHub's ten [default labels](domain-pull-requests.md#labels-and-milestones) (not on a fork). In the test org, members can't create repos |
| Settings changed (description, homepage, features, default branch, merge options) | Repo admin | Bumps `updated_at` (believed), not `pushed_at`. The default branch must exist (a reference refusal). Refused on an archived repository |
| Visibility changed (public to private and back) | Org owner, or repo admin if the org allows it | Changes who can see the repo; bumps `updated_at`, not `pushed_at` (believed). `internal` is a known gap. Refused on an archived repository |
| Topics replaced (`repo_topics_replaced`) | Repo maintainer or admin (believed: GitHub's role table gives "Manage topics" to maintain) | The repository's topics become the event's names, in order: the whole list, as both APIs replace it, and an empty list clears them. A name is lowercase letters, digits and hyphens, not starting with a hyphen, at most 50 characters, at most 20 per repository, and the event holds them as GitHub saves them (lowercased, each once: `orgdomain.TopicNames`); anything else is refused (believed, from GitHub's docs). A topic is GitHub's, by name: the first event naming one creates it, and it outlives the repositories that had it (believed). Bumps `updated_at` (believed, as the settings: topics are edited beside the description), not `pushed_at`. Refused on an archived repository |
| Archived or unarchived | Repo admin | Sets `isArchived`; bumps `updated_at`, not `pushed_at` (believed). An archived repository refuses every other write to it |
| Commits pushed | Anyone with write | Sets `pushed_at`, makes the repo non-empty. Deleting a branch sets `pushed_at` too (captured 2026-12-02, through the git refs API) |
| Forked | Anyone who can read it, into an account they can create repos in | Creates a repo with `fork: true`, a `parent` and a `source` (the network's root), the source's branches (or only its default, `default_branch_only`), its `pushed_at` and `has_issues` false (captured 2026-12-02, `forks`; [pull requests from forks](domain-pull-requests.md#pull-requests-from-forks)). Refused to someone its owner [blocked](#blocks) |
| Deleted (`repo_deleted`) | Repo admin or org owner | The repository and everything in it go: REST 404 and GraphQL `NOT_FOUND` for everyone, gone from every list and the organisation's counts (captured 2026-12-02). Its name is free again. The twin refuses to delete a repository that has forks (what happens to them isn't modelled) |
| Starred, unstarred, watched, ignored, unwatched | A user who can read it | See [stars and watching](#stars-and-watching). A star or unstar bumps `updated_at` (believed); a watch bumps nothing |
| Renamed, transferred | Repo admin or org owner | Not modelled. Renames would need 301 redirects from the old name |

**Derived state**

| Field | Rule |
| --- | --- |
| `pushed_at` | Time of the last push or branch deletion. GitHub finishes creating a repository about 2 s after `created_at` ([`repo_setup_delay`](consistency.md#repository-set-up)), and `pushed_at` starts at that moment, push or none: never null. It never goes back: the domain refuses a push before the set-up, because GitHub answers the creation only after it (both new-repos creations: the response's `Date` a second after its `pushed_at`), and such a push would be dated before an `auto_init` repository's initial commit. A fork has no set-up time. Captured 2026-12-02: an empty repository's `pushed_at` and `updated_at` 2 s after `created_at`, an `auto_init` one's 1 s after, the README commit's own time; the lab's repositories 1 to 3 s |
| `updated_at` | Starts as `pushed_at` does, at the set-up moment; then believed: bumps on settings changes (never back to before set-up). Whether a push, an issue or a PR bumps it is open |
| `created_at` | The clock's time at the creation event |
| `isEmpty` | True until the first push; false from creation with `auto_init`. An empty repository reads `branches` `[]`, `commits` 409 "Git Repository is empty.", `contents/` 404 "This repository is empty." and `readme` 404 (captured 2026-12-02, `new-repos`; the reads are [the git domain](domain-git.md)'s) |
| Viewer's `permissions` / `viewerPermission` | The [effective permission](#repository-permissions) of the viewer |
| `private`, `isPrivate` | `visibility != public`. REST `private` is true for `internal` too |

**Core fields**

| Concept | GraphQL (`Repository`) | REST (`full-repository`, `repository`, `minimal-repository` in lists) |
| --- | --- | --- |
| IDs | `id`, `databaseId`, `fullDatabaseId` | `node_id`, `id` |
| Name | `name`, `nameWithOwner` | `name`, `full_name` |
| Owner | `owner: RepositoryOwner!` (`Organization` or `User`) | `owner` (`simple-user`; type says `Organization` or `User`) |
| Visibility | `visibility` (`PUBLIC`, `PRIVATE`, `INTERNAL`), `isPrivate` | `visibility`, `private` |
| Description, homepage | `description`, `homepageUrl` | `description`, `homepage` |
| Fork | `isFork`, `parent`, `forkCount`, `forks` | `fork`, `parent` and `source` (single-repo response only, without `permissions`), `forks_count`, `GET /repos/{o}/{r}/forks` |
| Archived, disabled | `isArchived`, `isDisabled` | `archived`, `disabled` |
| Default branch | `defaultBranchRef { name }` (null when empty) | `default_branch` |
| Features | `hasIssuesEnabled`, `hasWikiEnabled`, `hasProjectsEnabled`, `hasDiscussionsEnabled`, `hasPullRequestsEnabled` | `has_issues`, `has_wiki`, `has_projects`, `has_discussions`, `has_pull_requests` |
| Timestamps | `createdAt`, `updatedAt`, `pushedAt` | `created_at`, `updated_at`, `pushed_at` |
| URLs | `url`, `resourcePath`, `sshUrl` | `html_url`, `url`, `ssh_url`, `clone_url` |
| Viewer's access | `viewerPermission` | `permissions` (`admin`, `maintain`, `push`, `triage`, `pull`) |
| Template flag | `isTemplate` | `is_template` |
| Topics | `repositoryTopics` (`RepositoryTopic { topic { name } }`), `viewerCanUpdateTopics`; `Query.topic(name:)` | `topics`, `GET`/`PUT /repos/{o}/{r}/topics` (`names`) |

Not implemented: `size`, licence, security and analysis, custom properties and the merge-option flags (these come with the pull request domain). The `*_url` templates REST adds **are** served: each is a function of the full name and was observed. Stars and watchers are counted from their events ([stars and watching](#stars-and-watching)); the issue counts are documented constants (zero) and `language` and `mirror_url` empty ones (`topics` is modelled), until a cause exists ([constants](rest-organisation.md#how-a-body-is-made)); `forks_count` is the real fork count. REST's `open_issues` and `open_issues_count` include pull requests: the twin serves the number of open pull requests, since it has no issues.

**Ordering.** REST `GET /orgs/{org}/repos`: `sort` is `created` (default), `updated`, `pushed` or `full_name`. `direction` defaults to `asc` for `full_name` and `desc` otherwise (from the spec). GraphQL `RepositoryOrderField`: `CREATED_AT`, `NAME`, `PUSHED_AT`, `STARGAZERS`, `UPDATED_AT`. `STARGAZERS` is by `stargazerCount` (believed, from the schema's "Order repositories by number of stargazers") on every repositories connection. Ties break by ID in the sort's direction (believed: each order's cursor holds its key and then the ID, [observed](#graphql-connections-observed-not-yet-a-recording)). REST's forks `sort=stargazers` and `sort=watchers` are 501: the description says the first "will sort by star count" but not which way, and nothing of the second. Open: that direction, and whether `watchers` counts stars, as `watchers_count` does, or subscribers.

**Endpoints**

| What | GraphQL | REST |
| --- | --- | --- |
| Look up | `repository(owner:, name:)` | `GET /repos/{owner}/{repo}` |
| Org's repos | `Organization.repositories` | `GET /orgs/{org}/repos` |
| User's repos | `User.repositories`, `repositoryOwner(login:).repositories` | `GET /users/{username}/repos` |
| Viewer's repos | `viewer.repositories(affiliations, ownerAffiliations)` | `GET /user/repos?visibility&affiliation&type` (`affiliation` defaults to `owner,collaborator,organization_member`) |
| Installation's repos | none | `GET /installation/repositories` |

### Stars and watching

A user stars a repository they can read, and may take the star back; separately, they watch it (subscribe), ignore it, or neither. Events: `repo_starred`, `repo_unstarred` and `repo_subscription_set` (`subscribed`, `ignored` or `removed`), all by the user (an App's bot neither stars nor watches: the endpoints are the authenticated user's). The domain refuses a second star, an unstar of nothing and a subscription to the state it already has, so each event changes something; GitHub's writes answer 204 either way: nothing appended, the write's answer as if it had ([REST](rest-organisation.md#stars-watching-and-follows-writes), [GraphQL](graphql-organisation.md#stars-watching-and-follows)).

**GitHub's naming quirk.** REST's `watchers_count` and `watchers` are the **star** count, as `stargazers_count` (a name from before stars were called stars); the watchers proper are `subscribers_count` (on the full repository only) and `GET /repos/{o}/{r}/subscribers`. GraphQL is plain: `stargazerCount`, `stargazers`, and `watchers` for the subscribers. A user who ignores a repository is no watcher.

**Derived state.** The counts are counted from the stars and subscriptions when read, every one whoever made it (believed: the count is the repository's, not the viewer's); the lists show only what the viewer can see (a private repository's stargazers 404 to a non-member, and a user's starred list leaves it out). `starred_at` is the star's event time; a subscription's `created_at` is its latest change's (believed). A star is one row with the event's sequence as its ID, which orders same-second stars.

| Read | Order |
| --- | --- |
| Stargazers, REST and GraphQL's default | When they starred, oldest first (by the star's ID). GraphQL's `STARRED_AT` is the same order, either direction |
| A user's starred repositories, REST | `sort=created` (the default): when starred, newest first; `sort=updated`: by `pushed_at` (the spec: "when the repository was last pushed to"); `direction=asc` reverses |
| A user's starred repositories, GraphQL | As the stargazers: oldest first by default |
| Watchers | When they subscribed (believed) |
| Watched repositories | By repository ID (believed), with GraphQL's repository orders |

**Captured (2026-12-03, `org-users`, both versions):** every star and watch read was empty: no persona had starred or watched anything, and the counts were 0 everywhere, the repositories the lab's personas created and those they were given push on included (and the new repositories of `new-repos`, 2026-12-02). So GitHub's "automatically watch" settings subscribed nobody, and the twin makes no automatic subscription. `/users/{u}/subscriptions` with none to show is a **204** with no body, where `/user/subscriptions` is `200 []`; the starred check and `/subscription` 404 with the operation's documentation URL; the star history's weeks begin on Sunday at 00:00 UTC. The flagged `charlie` got a 404 on the public `sandbox-a`'s stargazers and subscribers, while its count and history answered (declared in fidelity, `causeFlagged`).

**Captured (2026-12-13, `org-writes` repo pieces):** starring and watching each move the repository's `updated_at` a second later (repo-2 073 to 076, 080 to 083), so both bump it (unstarring and the other subscription changes are believed to as well). A private repository's watchers 404 to alpha with read (075), where alpha with push got `private-sandbox`'s in `org-users`: the twin hides them below write (believed: triage wasn't seen apart).

**Removing a collaborator unstars the repository** (GitHub's description of remove-collaborator, believed): `collaborator_removed` takes back the removed user's star, in the domain and the projection, and bumps nothing; their subscription stays, as the description doesn't mention it.

**Going private erases a repository's stars and watchers** (believed, from GitHub's [Setting repository visibility](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/managing-repository-settings/setting-repository-visibility), which says they are "permanently erased"; from memory, as it isn't in the pinned specs: to be read again). `repo_visibility_changed` to `private` takes every star and every `subscribed` subscription, whoever could still read the repository, and making it public again brings none back. A subscription that ignores the repository stays, as its user is no watcher.

**Not modelled.** What becomes of a star or a subscription when its user alone loses read access (a member removed): the twin keeps them, and the counts count them, while the lists hide the repository from a viewer who can't see it ([open question 41](#open-questions)). The star history's per-day split beyond a week, the "participating" and custom notification settings, and a list's `isOverLimit` (always false).

### Actor

Anything that acts: a user, a bot (an App's identity), an organisation (as an owner), and, only in imports, a mannequin.

| Kind | GraphQL | REST `type` | Notes |
| --- | --- | --- | --- |
| User | `User` (implements `Actor`) | `User` | Test org: `ghtwin-admin`, `alpha`, `bravo`, `charlie` |
| Bot | `Bot` (implements `Actor`): `id`, `databaseId`, `login`, `url`, `avatarUrl`, `createdAt`, `updatedAt` only | `Bot` | REST login is `<slug>[bot]`; **GraphQL login is the bare `<slug>`** (observed 2026-11-29: `copilot-pull-request-reviewer[bot]` and `dependabot[bot]` on REST, `copilot-pull-request-reviewer` and `dependabot` on GraphQL) |
| App | `App` (a `Node` but not an `Actor`): `slug`, `name`, `clientId`, `logoUrl`, `description` | `integration` schema from `/app` | Not who comments; its bot is |
| Organisation | `Organization` (implements `Actor`) | `Organization` |  |
| Mannequin | `Mannequin` | none | Not modelled |

**Causes.** User created and profile changed (the user; `user_profile_changed` sets the name, public email, bio, location, company, blog, Twitter username, pronouns and hireable, each field only when given, an empty string clearing it). Email set (the user; `user_email_set`): adds or updates one address, verified or not; a primary address must be verified, has a visibility (`public` or `private`) and demotes the old primary, and no other address has one. Noreply addresses (`users.noreply.github.com`) are derived, never told. It bumps nothing (believed: the addresses are settings, not the profile). Two-factor set (the user; `user_two_factor_set`: `off`, `sms` or `secure`, `off` until set): read by the members' and outside collaborators' `2fa_*` filters and an owner's `hasTwoFactorEnabled`, and bumps nothing (believed: a security setting, not the profile). Flagged (`user_flagged`, told by the harness: GitHub's spam decision, not the user's): a flagged user can't accept an organisation invitation (422, captured: org-lifecycle, `ghtwin-charlie`); GitHub also hides a flagged account's profile and search entry, which isn't modelled yet and is declared. App registered, installed and removed (owner); its installation [suspended and unsuspended](server.md#apps) (an owner, or the App); the App's permissions changed (`app_permissions_changed`, its owner, from its settings: the installations keep what they hold until an owner of each accepts, `app_installation_changed`; captured, org-apps 002 and org-users 023); its [webhook](webhooks.md#configuration) configured (the App) or changed (its owner). All are seeded.

Followed and unfollowed (the follower; `user_followed` and `user_unfollowed`): a user follows a user or an organisation, never themselves; following twice, or unfollowing whom they don't follow, is refused. A user's and an organisation's `followers` and `following` counts are derived (`following` counts users only, as REST's `GET /users/{user}/following` lists them; believed). SSH key added and removed (the user; `ssh_key_added` and `ssh_key_removed`): an authentication or signing key with a title and, for authentication, `read_only`; a key in use for the same purpose on any account is refused, as GitHub does. The key is stored as its type and base64 blob, the comment dropped, and its fingerprint (`SHA256:` and the unpadded base64 of the blob's SHA-256, as `ssh-keygen -l`) is derived, never stored. Social account added and removed (the user; `social_account_added` and `social_account_removed`): a URL, at most four, the provider derived from the host (believed from GitHub's docs: [follows, keys and social accounts](rest-organisation.md#follows-keys-and-social-accounts)). None of the three bumps a user's `updated_at` but a social account (believed: it is on the profile). One `social_account_added` or `social_account_removed` carries a list of URLs (REST's writes take several at once): none twice, each linked (to remove) or not (to add), at most four in all.

Email visibility set (the user; `user_email_visibility_set`): the primary address made `public` or `private`; a user with no primary address is refused. Status changed (the user; `user_status_changed`): an emoji, a message (81 characters were taken, captured; no limit is known), limited availability, an expiry and an organisation the user is an active member of, replacing any status; with no emoji, message or limited availability it clears the status, and then may name no organisation or expiry. An expired status is hidden on the read clock, not by an event. Neither bumps anything (believed).

**Core fields.** `login`, `id`/`databaseId`, `node_id`, `avatarUrl`/`avatar_url`, `url`/`html_url`, `type`/`__typename`, `createdAt`/`created_at`, `updatedAt`/`updated_at`, `name`, `email` (public email, null if private), `site_admin`/`isSiteAdmin`. `followers` and `following` (counts and lists), public keys and social accounts; a status (GraphQL only). Not implemented: gists, sponsors, projects, contributions, and the REST `*_url` templates.

`User.email` in GraphQL is non-null (`String!`) and returns an empty string when the email is private. REST `email` is `null`. This is one of the places the two sides differ in representation (believed from the spec; confirm).

**The viewer.** A token acts as exactly one actor:

| Credential | REST `GET /user` | GraphQL `viewer` |
| --- | --- | --- |
| User token | The user | The user |
| App installation token | 403 "Resource not accessible by integration" (believed) | Error (believed). Acts as the Bot, but `viewer` is typed `User!` |
| None | 401 `Requires authentication` | 403 for the whole request, a rate limit of 0 (observed 2026-11-29; was believed a 401) |

### Membership

A user's relationship to an organisation.

**Roles and states**

|  | GraphQL | REST |
| --- | --- | --- |
| Role | `OrganizationMemberRole`: `ADMIN`, `MEMBER` | `role`: `admin`, `member`, `billing_manager`. `ADMIN` means owner |
| State | Members are active. Invited users are in `pendingMembers` | `state`: `active`, `pending` |
| Visibility | `membersWithRole` shows concealed members only to the viewer who may see them (open) | Public or concealed. `public_members` lists public only |

Membership is concealed (private) by default, so `orgs/ghtwin-lab/public_members` is empty (observed during setup, unrecorded).

**Causes**

| Event | Actor | Effect |
| --- | --- | --- |
| Member invited (with role, teams) | Owner | Creates a `pending` membership and an invitation, to a user or to an email address (which no API accepts). The teams are where the invitee goes on accepting. A live invitation can't be made twice; an expired one may be made again, renewing it |
| Invitation accepted | The invitee | Becomes `active` and joins the invitation's teams that still exist. Refused once the invitation has expired |
| Invitation cancelled | Owner | Removes the invitation and the pending membership |
| Role set | Owner | `admin` or `member`. The last owner can't step down |
| Membership publicised or concealed | The member (believed: only their own) | Changes `public_members` |
| Member removed | Owner, or the member leaving | Removes the membership, a pending one's invitation, and their team memberships. Their direct grants survive, so they are an outside collaborator (believed: GitHub's description says they lose "access to the organization's repositories" through the organisation) |
| Member converted to an outside collaborator | Owner | What their teams gave them on each of the organisation's repositories becomes a direct grant (unless a direct one is higher); then removed as above |
| Outside collaborator removed | Owner | Takes every grant and pending repository invitation the user has on the organisation's repositories, and their stars of the private ones. Refused for an active member |
| Invitation limits set | The harness | The invitation rate limit and lifetime ([rate limits](rate-limits.md#invitations)) |

An invitation expires `OrgInvitationLifetime` (7 days) after it was made, a rule on the clock with the lifetime in force read when asked: it then leaves the pending list for `failed_invitations`, and its invitee has no membership. Removing or converting a user who has forks of the organisation's private repositories isn't modelled (GitHub deletes the forks). `billing_manager` and reinstating a former member aren't modelled.

**Derived state.** Whether a user is an org member, an owner, or neither; the set of public members; `hasTwoFactorEnabled`, from the user's two-factor method (visible to owners only, null otherwise, per the schema description).

**Core fields.** REST `org-membership`: `state`, `role`, `user`, `organization`, `organization_url`, `url`. GraphQL edge: `role`, `node`, `hasTwoFactorEnabled`. Not implemented: `permissions`, `direct_membership`, `enterprise_teams_providing_indirect_membership`.

**Endpoints**

| What | GraphQL | REST |
| --- | --- | --- |
| List members | `Organization.membersWithRole` | `GET /orgs/{org}/members?role=all\|admin\|member` (`filter` for 2FA is not implemented) |
| Public members | none | `GET /orgs/{org}/public_members` |
| Is X a member | filter `membersWithRole` | `GET /orgs/{org}/members/{username}`: 204, 302 or 404 |
| X's membership | none | `GET /orgs/{org}/memberships/{username}` |
| Viewer's memberships | `viewerIsAMember` on `Organization` | `GET /user/memberships/orgs` |

### Blocks

An organisation or a user blocking a user (`orgdomain.UserBlocked` and `UserUnblocked`). GraphQL has no block fields in milestone 1; REST's eight operations are in [REST organisation](rest-organisation.md#blocks). Everything here is believed, from GitHub's docs on blocking a user from an organisation and from a personal account: no capture blocked anyone.

| Event | Actor | Refused when |
| --- | --- | --- |
| `user_blocked` (blocker an organisation) | An active owner | The user is an active member (the owner included), already blocked, not a user |
| `user_blocked` (blocker a user) | The user | The blocked user is themselves, already blocked, not a user |
| `user_unblocked` | As for the block | The user isn't blocked |

**What a block does**, applied with the event by the domain and the projection (the cause is the block; the effects are rules, not further events):

- An organisation's block removes the user's direct grants on the organisation's repositories, cancels their pending repository invitations there, the invitations they sent there as an admin collaborator (as `CollaboratorRemoved` does), and their pending invitation to join. Afterwards, inviting them to the organisation or as a collaborator, or adding them as one, is refused (`ErrInvalid` with `orgdomain.ErrBlocked`), as is joining when any active owner has blocked them. REST's `repos/add-collaborator` answers that refusal 422 "User is blocked" (believed wording; `refusals.blocked`).
- A user's block removes the blocked user's direct grants on the blocker's own repositories (with the invitations they sent there) and cancels the repository invitations between the two on either's own repositories. It removes the blocker's own direct grants on the blocked user's repositories too ("You are removed as a collaborator on their repositories", the personal account's page alone [6]). Only the grant is said to go: the blocker's stars, watches and assignments there stay (believed). Afterwards neither can add or invite the other as a collaborator, and the blocker's repositories refuse the blocked user.
- Either block ends the blocked user's follow of the blocker, and following it again is refused (`ErrBlocked`); `User.viewerCanFollow` reads false for a viewer the user has blocked. The blocker's own follow of the blocked user stays. Believed: GitHub's docs say a blocked user stops following you and can't follow you; for an organisation's block it is inferred.
- Either block also takes the blocked user's stars and watches on the blocker's own repositories (an organisation's, or a user's), and refuses new ones (`ErrBlocked`); taking a star back or removing a subscription stays allowed.
- Either block takes the blocked user off the assignees of every issue and pull request, open or closed, in the blocker's own repositories (an organisation's, or a user's): "The user's stars and issue assignments are removed from your repositories" [6]. That a pull request's go with an issue's is our reading. It is as [a removed collaborator's](domain-issues.md#assignees-and-reactions): no timeline event, no `updated_at`, and `unassigned` is `withheld` ([W205](webhooks.md#open-questions)); none of that is documented.
- Either block refuses the blocked user a fork of the blocker's own repositories (`ErrBlocked`, to a seed and a harness too), as a star: they cannot "Fork, watch, pin, or star" them [6]. Of a fork, its own owner's block counts, not the root's (believed: the pages don't say). A fork made before stays, and a repository made from a template isn't one.
- Nothing else changes for anybody: an owner's personal block takes nothing in the organisation's repositories, and no block reaches a third account's.
- Unblocking restores nothing (believed: neither page says). Blocks bump no `updated_at`. A block that takes nothing is its one event, as every block is.

**What a blocked user's writes answer** (each write's rule checks `Domain.Blocked`):

- Follows, stars, watches and forks: REST 403, GraphQL `FORBIDDEN` (believed; GraphQL has no mutation that forks). A fork's comes before what is wrong with where it would go.
- Issues and pull requests: [refused by name](#a-blocked-users-writes-to-issues-and-pull-requests). They can't be assigned in the blocker's repositories (an organisation's, or a user's own) either: they have no write there.
- Organisation invitations with teams: `member_invited` refuses a blocked invitee with `ErrBlocked`; `orgs/create-invitation` maps it to a 422, as `repos/add-collaborator` does, and a team maintainer adding a non-member (which invites them) is to be refused the same way. A block deletes the blocked user's invitation with its teams. Team grants need no rule of their own: a team's members are active members, whom an organisation can't block.
- Not modelled: interaction limits, a block's duration (REST's `block-user` takes none), and the hiding of a blocked user's existing comments.

#### A blocked user's writes to issues and pull requests

`blocks.Refused` ([blocks.go](../internal/github/blocks/blocks.go)) is the one rule, and both APIs ask it before anything is appended: whether the write is by someone the repository's owner has blocked, or someone the author of the thing written to, or a user it assigns, has. Such a write is not implemented, naming whose block it is (`501`, `NOT_IMPLEMENTED`): GitHub's docs say it can't be made and not how it answers, or say nothing of it. Only opening an issue is also the domain's rule, so a seed or a control-plane event may tell any other write of a blocked user, as history the block came after.

| Write | The repository's owner's block | The author's or assignee's block, in anybody's repository | From |
| --- | --- | --- | --- |
| Open an issue | Refused (`prdomain.IssueOpened`) | Taken | "Open issues" [1] |
| Open a pull request, from a fork | Refused | Taken | "Send, close, or merge pull requests" [1] |
| Comment on an issue or a pull request | Refused | Refused: the author of the issue or pull request | [1] "Comment on issues, pull requests, or commits"; [2] |
| Review, start or submit one, comment on a line, reply in a thread | Refused | Refused: the author of the pull request | The same words: our reading is that each is a comment on a pull request |
| React to a comment, a line's comment or a review | Refused | Refused: its author (a review is a comment, our reading) | [3]; the owner's: the docs are silent on the rest |
| React to an issue or a pull request itself; take a reaction back | Refused | Taken | The docs are silent; [3] names comments alone |
| Edit the title or body, or a pull request's base | Refused | Refused, to someone with write too: the author | [2]; one's own: the docs are silent |
| Close one's own pull request | Refused | Taken | "Send, close, or merge pull requests" [1] |
| Close one's own issue, reopen, make a draft or ready, stop auto-merge, resolve a thread | Refused | Taken | The docs are silent |
| Edit, hide or show one's own comment, edit one's own review or line's comment | Refused | Taken | The docs are silent |
| Mark a file viewed, subscribe to the conversation or unsubscribe | Refused | Taken | The docs are silent |
| Delete one's own comment, line's comment or pending review | Taken | Taken | [4] |
| Assign a user who has blocked them, on a new issue too | As for anyone without triage, which the block takes | Refused, to someone with triage: whoever is newly assigned | [5] |
| What takes a role (a label, a lock, a merge, another's title) | As for anyone without the role, which the block takes | Taken, with the role |  |

GitHub's words, each page's own, read 26 December 2026 on [blocking from an organisation](https://docs.github.com/en/communities/maintaining-your-safety-on-github/blocking-a-user-from-your-organization) and [from a personal account](https://docs.github.com/en/communities/maintaining-your-safety-on-github/blocking-a-user-from-your-personal-account):

1. Organisation: "In your organization's repositories, blocked users also cannot: Open issues; Send, close, or merge pull requests; Comment on issues, pull requests, or commits". Personal account: "In repositories you own, blocked users also cannot: Open issues; Send, close, or merge pull requests; Comment on issues, pull requests, discussions, or commits". (Both are lists; the semicolons are ours.)
2. Personal account only: "After you've blocked a user, they cannot:" and in its list "Comment on or edit issues or pull requests that you've created". It isn't limited to repositories the blocker owns, and says nothing of someone who has write there.
3. The same list: "React to your comments on issues, pull requests, and commits".
4. Organisation: "Blocked users can still delete their existing content." Personal account: "You may still see the activity of blocked users in shared spaces and blocked users can delete their existing content."
5. Personal account, the same list as 2: "Assign you to issues or pull requests".
6. When the block is made, both: "The user's stars and issue assignments are removed from your repositories". Personal account only: "You are removed as a collaborator on their repositories". Afterwards they cannot, organisation: "Fork, watch, pin, or star your organization's repositories"; personal account: "Fork, watch, pin, or star your repositories".

- An organisation's block is its repositories' owner's only, and what one of its owners blocks for themselves is a personal block: it reaches what they wrote, not the organisation's repositories.
- **Assigning** counts who wasn't assigned before: one who stays in a replaced set isn't assigned again, and unassigning is taken. If any of the new ones has blocked the viewer the whole write is refused, its title and labels too. Without triage the answer is the role's, with nothing said of a block: REST drops the assignees, as it does anyone's. `viewerCanAssign` is of assigning at all, so stays `true`.
- A write that changes nothing (closing what is closed, the same title) is refused as one that would. A repository the viewer can't see, and one that is archived, answers as it does without a block, so a refusal says nothing of one.
- GraphQL's `viewerCan*` fields say what the write would: `NOT_IMPLEMENTED` where the block is what refuses it, `false` where a role is missing, `true` for a deletion. `Repository.viewerCanCreateIssues` is the exception: `false` for a user the owner blocked, where `createIssue` is `NOT_IMPLEMENTED`. That they cannot "Open issues" is documented [1], and only the words of the refusal aren't known; and as the field can't be null, an error would leave them without the repository it is asked of.
- `TestBlockedWrites` has every row over both APIs, and `TestBlockedWritesAreAll` refuses a new write without one.
- A push to a fork's branch still moves its open pull request: the docs are silent.

**Each item of the two pages' lists.** Those marked P are the personal account's page alone, O the organisation's alone.

| When the block is made | In the twin |
| --- | --- |
| Stops following you (P) | Modelled |
| Stops watching the repositories; stars removed | Modelled |
| Unpins your repositories (P) | Nothing pins a repository |
| Issue assignments removed | Modelled, a pull request's too |
| Votes on discussions or comments deleted | Discussions aren't modelled; whether a vote on a comment is a reaction isn't said, and reactions stay |
| Removed as a collaborator from your repositories | Modelled |
| Contributions no longer counted, either way | Not modelled ([contributions](../tasks/backlog/user-contributions.md)) |
| You are removed as a collaborator on theirs (P) | Modelled |
| Sponsorship cancelled (P); removed from each other's projects (P); comments on security advisories hidden | None of the three is modelled |
| Pending invitations cancelled | Modelled, a repository's and an organisation's; an account successor's (P) isn't |

| Afterwards they cannot | In the twin |
| --- | --- |
| Send you notifications, by a mention included (P) | There are no notifications. A mention still subscribes the blocker and shows in the timeline ([backlog](../tasks/backlog/block-effects-extras.md)) |
| Comment on or edit issues or pull requests that you've created (P) | Refused, above |
| React to your comments (P) | Refused, above; a commit's comments aren't modelled |
| Follow you (P) | Refused |
| See your content in their activity feed (P) | A user's feed isn't modelled |
| Assign you to issues or pull requests (P) | Refused, above |
| Invite you as a collaborator on their repositories (P) | Refused |
| Invite you to a security advisory (P); sponsor you (P); add you to their projects, or change your public ones (P) | None of the three is modelled |
| Cross-reference your repositories in comments | Cross-references aren't modelled: the text is kept, and makes nothing |
| Fork, watch or star your repositories | Refused |
| Pin them | Nothing pins a repository |
| Open issues; send or close pull requests; comment on issues or pull requests | Refused, above |
| Merge pull requests | Takes write, which the block takes and nobody can give back while it stands |
| Comment on commits or discussions (discussions: P); on security advisories; add or edit wiki pages | None is modelled |

Open: [what a capture has to ask](../tasks/backlog/capture-blocked-writes.md).

### Issue types

An organisation's issue types (`orgdomain.IssueTypeCreated`, `IssueTypeUpdated` and `IssueTypeDeleted`, in `events_issue_type.go`; `orgproj`'s `issue_types`). They belong to the organisation, not to issues: an issue in one of its repositories carries one of its enabled types. A user account has none: GitHub answers `GET /user/issue-types` 403 "Must have admin rights to Repository." (captured), so the user's create, update and delete are `out` ([milestone scopes](milestones-scope.md#milestone-2-issues)).

| Event | Actor | Refused when |
| --- | --- | --- |
| `issue_type_created` | An active owner | The name is empty, over 50 characters (believed), or taken in the organisation in any case (believed); the colour isn't one of GitHub's eight |
| `issue_type_updated` (by `id`; only set fields change, a description of `""` removes it) | An active owner | No type of the organisation's has that ID; the new name or colour as for a create |
| `issue_type_deleted` (by `id`) | An active owner | No type of the organisation's has that ID |

- **Defaults.** A new organisation has GitHub's three, made with it (`OrgCreated`'s apply and `orgproj`'s `insertDefaultIssueTypes`), stamped two seconds after it, all enabled: Task (yellow, "A specific piece of work"), Bug (red, "An unexpected problem or behavior"), Feature (blue, "A request, idea, or new functionality") (captured: `issues-rest`, the lab's three, in this order). They need no event and take no sequence number: their IDs are children of `org_created`'s sequence (`orgdomain.DefaultIssueTypeID`), as a repository's default labels are of `repo_created`'s. The twin's exist at once, dated at the organisation's creation until the clock reaches those two seconds ([consistency](consistency.md#repository-set-up)); GitHub likely makes them asynchronously, so a read in those seconds may find none there (believed; not captured).
- **Keyed by ID.** `issue_type_updated` and `issue_type_deleted` name the type by its database ID, as both APIs do (REST's path, GraphQL's node ID), not by name: a rename landing between a handler's read and its append can't send the write to another type that has since taken the old name. The domain refuses an ID that isn't one of the organisation's types; `orgproj` updates and deletes the row by `id`.
- **IDs.** A created type's ID is the first child of its event's sequence (`orgdomain.IssueTypeID`), so ordering by ID is creation order across the defaults and the created ones, and lists use it. The node ID is `IT_` with `[0, organisationID, typeID]` (captured, like a team's).
- **Defaults of a create** (believed): no colour is gray; no description is none. REST answers a create 200, not 201 (captured), and its update is a PUT whose body requires the name and `is_enabled`.
- **Who sees them.** The organisation's list (both APIs) is its active members' (captured: REST's 404 to charlie, an outside collaborator); a repository's is its owner's enabled types, to anyone signed in who can read the repository (captured: REST's 404 anonymously, even on a public repository); a user's repository has none (believed). GraphQL's answer to a non-member's `Organization.issueTypes` wasn't recorded, so it is `NOT_IMPLEMENTED`.
- **Deleting a type in use** clears it from its issues, and nothing else changes on them (believed, from GitHub's docs on managing issue types). It is the issue domain's rule, applied by a `prproj` _system_ on `issue_type_deleted` (not a module: `orgproj` owns that event type's handler, and `projection.New` refuses a second): it sets `type_id = NULL` on the issues whose `type_id` is the event's `id`. It runs after `orgproj` has deleted the row, so it must take the ID from the event, not look the type up. Disabling a type leaves it on the issues that carry it (believed); only enabled types can be given.
- **On an issue.** An issue's type is the type's database ID, `orgdomain.Domain.IssueType(owner, name)` (any case; false for a user's repository or no such type) gives it and whether it is enabled, and `orgproj.Reader.IssueTypeByID(orgID, id)` reads the type for an issue's `type` (REST's `issue-type` schema, now served whole) and `issueType` (GraphQL's `IssueType`, `issueTypeModel`). The type's name can change, so events naming an issue's type should name it as REST's `type` does (by name, resolved at the write) and store the ID.
- Not modelled: issue fields and `IssueType.pinnedFields`, the deprecated `isPrivate`, and a limit on how many types an organisation may have.

### Repository permissions

How a user gets access to a repository, and what the viewer can see because of it.

**Permission levels.**

| Level | GraphQL `RepositoryPermission` | REST `role_name` | REST `permission` (legacy, collaborator endpoint) | REST `permissions` flag |
| --- | --- | --- | --- | --- |
| Read | `READ` | `read` | `read` | `pull` |
| Triage | `TRIAGE` | `triage` | `read` | `triage` |
| Write | `WRITE` | `write` | `write` | `push` |
| Maintain | `MAINTAIN` | `maintain` | `write` | `maintain` |
| Admin | `ADMIN` | `admin` | `admin` | `admin` |

The names differ: REST filters use `pull` and `push` where `role_name` uses `read` and `write`. GraphQL also has `MODERATE` (and the deprecated `TRIAGE_PLUS`), and the REST collaborator filter has `moderate`. Custom roles are out of scope. REST's `permissions` flags are cumulative: an admin has all five `true`. This is believed; the doc says the object "contains the base role permissions".

**Effective permission (believed).** For viewer V on repo R, the highest of:

1. Admin, if V is an owner of R's organisation.
2. The org's base permission, if V is a member of R's organisation (`none`, `read`, `write`, `admin`).
3. The direct collaboration on R, if any (an org member or an outside collaborator).
4. Read, if R is public (any viewer, including anonymous).
5. Every grant of every team V is in, and of each of those teams' ancestors (a child team inherits its parent's access), if V is an active member of R's organisation ([Teams](#teams)).

A team's grant is never a direct one: the collaborator writes (`Standing`), `affiliation=direct` and an organisation's `collaborators` count see only rule 3, which includes a creator's admin (`CreatorGrant`). A direct grant below a team's doesn't lower it.

The spec says there is "presently not a way to differentiate between an organization level grant and a repository level grant" from the collaborator endpoints. GraphQL has `permissionSources` on the collaborator edge, which does. The twin computes from the rule above and can serve both.

**Causes**

| Event | Actor | Effect |
| --- | --- | --- |
| Collaborator added (with level) | Repo admin, or org owner | A direct grant. For a member, GitHub's `PUT repos/<repo>/collaborators/<login>` grants at once; the twin also takes it for a non-member, as a seeding shortcut for an accepted invitation. A member can't be given less than the organisation's base permission ([GitHub's description](https://docs.github.com/en/rest/collaborators/collaborators#add-a-repository-collaborator); believed); a grant they have stays when the base goes above it |
| Collaborator invited (`collaborator_invited`) | Repo admin | For a non-member, `PUT .../collaborators/<login>` is a 201 with a pending invitation, not a grant (captured: `org-reads`). Refused for an active member (that is collaborator added), a collaborator or someone already invited |
| Invitation accepted (`collaborator_invitation_accepted`) | The invitee | The invitation becomes the direct grant at its level, which makes a non-member an outside collaborator (captured). Refused once it has expired, 7 days after (believed) |
| Invitation changed (`collaborator_invitation_changed`) | Repo admin | The permission it will grant, by the rules of a grant; its ID, time and expiry stay (believed) |
| Invitation removed (`collaborator_invitation_removed`) | A repo admin (cancelling) | The invitation is gone, expired or not (believed: not captured) |
| Invitation declined (`collaborator_invitation_declined`) | The invitee | The invitation is gone, expired or not, and nothing is granted (believed). Its own event, not a reason on removal: a different cause by a different actor, which later webhooks tell apart |
| Collaborator level changed | Repo admin | Changes the grant, for a member to no less than the base permission |
| Collaborator removed | Repo admin, or the collaborator themselves (GitHub's description) | Removes it, cancels the invitations to the repository they sent, takes back their star and [unassigns them](domain-issues.md#assignees-and-reactions) from its issues and pull requests (GitHub's description; believed). It also deletes their fork of a private repository, which isn't modelled: REST answers 501 for a collaborator who has one |
| Base permission changed | Owner | Changes every member's baseline |
| Member added or removed, role changed | Owner | See membership |
| Team given or denied a repository, member added or removed, team nested, moved or deleted | See [Teams](#teams) | Changes the grants of the team's members and its descendants' members |

**Derived state.** The viewer's effective permission (above), the list of collaborators with their highest role, whether a collaborator is "outside" (not an org member), `viewerCanAdminister`.

**Core fields.** REST collaborator: the `simple-user` fields, plus `permissions` and `role_name`. GraphQL `RepositoryCollaboratorEdge`: `node`, `permission`, `permissionSources` (`permission` and `source`, gated by `admin:org`; an organisation owner has the organisation's `ADMIN` then the repository's, a member the base permission from the organisation then any direct grant from the repository, anyone else their grant; captured on `org-reads`). REST invitation: `repository-invitation`, its `repository` the minimal identity and URL templates only.

**Endpoints**

| What | GraphQL | REST |
| --- | --- | --- |
| Collaborators | `Repository.collaborators(affiliation: ALL\|DIRECT\|OUTSIDE, login, query)` | `GET /repos/{owner}/{repo}/collaborators?affiliation=all\|direct\|outside&permission` |
| One user's level | filter `collaborators(login:)` | `GET /repos/{owner}/{repo}/collaborators/{username}/permission` |
| Viewer's level | `viewerPermission` (null for an App) | `permissions` on the repo |
| Outside collaborators of an org | `collaborators(affiliation: OUTSIDE)` per repo | `GET /orgs/{org}/outside_collaborators` |
| Is a collaborator | `collaborators(login:)` | `GET /repos/{owner}/{repo}/collaborators/{username}`: 204 or 404 |
| Pending invitations | not served | `GET /repos/{owner}/{repo}/invitations` (admins), `GET /user/repository_invitations` (the invitee's own) |

Listing collaborators needs write, maintain or admin on the repo (from the spec), and for an org repo the caller must be an org member. For org-owned repos the list includes owners, members with base permission, direct collaborators and outside collaborators.

### Teams

A team belongs to one organisation and groups its members; it may have a parent team in the same organisation. Team writes over the APIs are in [REST](rest-organisation.md#team-writes) and [GraphQL](graphql-organisation.md#team-writes).

**Rules (believed from GitHub's docs, unless marked).**

- A team's slug is its name, decomposed and stripped of accents, with every run of characters other than ASCII letters, digits and `_` made one `-`, trimmed and lower-cased (captured: "Capture shape 20261203T121125Z" is `capture-shape-20261203t121125z`, `graphql-shape`). Slugs and names are unique in an organisation, ignoring case.
- Privacy is `secret` (the default for a top-level team) or `closed` (visible to every member; the default, and the only choice, for a team with a parent). A secret team can have neither a parent nor children. Parents are in the same organisation and never form a cycle. The log refuses anything else on load.
- An owner, or any active member while `members_can_create_teams` is on (the default), may create a team, and becomes its maintainer (captured: `members_count` 1 on a new team). Nesting under a parent needs an owner or the parent's maintainer. An owner, or a maintainer of the team, edits it and its members; giving it a repository needs an owner, or a maintainer with admin on the repository. Only active members of the organisation join a team; leaving the organisation leaves every team, and coming back doesn't restore them. Deleting a team deletes its descendants.
- **Who sees a team.** An owner sees every team; a member sees the closed ones and the secret ones they are in; an App's installation token whose own permissions include members sees all of its installation's organisation's ; anyone else sees none. `GET /orgs/{org}/teams` is a 403 to a non-member (captured: `org-users` 124, "Must have admin rights to Repository."), and `Organization.teams` an empty list (captured: `org-users` 1255). A team the viewer can't see is a 404 (REST) or null (`Organization.team`).
- **Members.** A team's members include its child teams' members (REST: "Team members will include the members of child teams"), each with their role in the team itself, or else their highest role in the child teams. `members_count` counts the team's own members only. A membership is `active`, or `pending` for someone invited to the organisation with the team (the invitation add-membership makes for a non-member); an owner's reads as `maintainer` ("The role for organization owners is set to maintainer").
- **Repositories.** A team's list holds the repositories given to the team itself, with the team's permission (`role_name`, `permissions`), which the viewer can see; `repos_count` counts them all. The permission check (`teams/check-permissions-for-repo-in-org`) includes the ancestors' grants ("Repositories inherited through a parent team will also be checked"): 204 or 404. A repository's teams (`GET /repos/{owner}/{repo}/teams`) are those given it themselves, for its admins only (captured: `org-users` 486 to 561, a 404 to members with read).
- **Permissions.** Rule 5 of [effective permission](#repository-permissions): a team's grant reaches its members and every member of its descendants. GraphQL's `permissionSources` lists each team whose grant reaches the user, after the organisation's and the repository's.
- **Default permission.** A team has a permission for repositories given to it without one: `pull` unless it is made or edited with another (`pull`, `push` or `admin`; REST's closing-down `permission`: "The permission that new repositories will be added to the team with when none is specified"). Changing it leaves the grants the team has. GraphQL has no such field. Whether an edit that leaves it out resets it to the description's default, `pull`, is open; the twin keeps it (believed).
- **updatedAt.** Creating a team sets it; editing the team (name, description, privacy, notifications, parent, default permission) bumps it. Whether members, repositories, child teams or review assignment bump it is open: nothing does until a capture says so.
- **Review assignment** (GraphQL's `updateTeamReviewAssignment`): an owner or the team's maintainer turns it on or off and sets the algorithm (round robin or load balance), how many members, whether the team is notified, whether members already requested count, whether child teams' members are included, whether the team's request is removed, and members never assigned (each in the team or a child team). Unset ones take the input's defaults. The settings are stored and read back on `Team.reviewRequestDelegation*` (the algorithm and count are null while it is off, believed); assigning reviewers is milestone 4's.

**Causes**

| Event | Actor | Effect |
| --- | --- | --- |
| `team_created` | An owner, or an active member while `members_can_create_teams` is on | A team, with the creator as maintainer |
| `team_changed` | Owner or the team's maintainer | Name (and so slug), description, privacy, notification setting, parent (`""` for top-level), default permission |
| `team_deleted` | Owner or the team's maintainer; only an owner for a team with child teams (believed) | The team and its descendants are gone |
| `team_member_added` (member or maintainer) | Owner or the team's maintainer | Joins, or changes role |
| `team_member_removed` | The member, an owner or the team's maintainer | Leaves |
| `team_repo_added` (with a permission) | Owner, or a maintainer with admin on the repository | Grants, or changes the grant |
| `team_repo_removed` | As `team_repo_added` | Removes the grant |
| `teams_repo_granted` (several teams, one permission) | As `team_repo_added`, for every team | Grants each team, or changes its grant (GraphQL's `updateTeamsRepository`: one write, one event) |
| `team_review_assignment_changed` | Owner or the team's maintainer | The review assignment settings, replaced |

`team_created` can also name `maintainers` (active members) and `repos` (the organisation's, given at the team's default permission; an actor who isn't an owner needs admin on each), as REST's create does. Whether the actor may create a team is checked first, so a refusal doesn't depend on the maintainers' membership.

**Core fields.** REST `team`: `id`, `node_id` (`T_`, MessagePack `[0, organisation ID, team ID]`, captured), `name`, `slug`, `description`, `privacy`, `notification_setting`, `permission` (the default permission, or the team's grant in a repository's teams), `url` (`/organizations/{org id}/team/{team id}`, captured), `html_url`, `members_url`, `repositories_url`, `type` (`organization`), `organization_id`, `parent`. `team-full` adds `members_count`, `repos_count`, `created_at`, `updated_at` and `organization` (the organisation's public profile with `has_organization_projects` and `has_repository_projects`, captured). GraphQL `Team`: the same facts, its web URLs, `combinedSlug`, `viewerCanAdminister`, `organization`, `parentTeam`, `ancestors`, `childTeams`, `members` (edge `role`) and `repositories` (edge `permission`).

**Endpoints**

| What | GraphQL | REST |
| --- | --- | --- |
| An organisation's teams | `Organization.teams(privacy, notificationSetting, rootTeamsOnly, query, userLogins, orderBy)` | `GET /orgs/{org}/teams` |
| One team | `Organization.team(slug:)` | `GET /orgs/{org}/teams/{team_slug}` |
| Members | `Team.members(membership, role, query, orderBy: LOGIN)` | `GET .../members?role`, `GET .../memberships/{username}` |
| Repositories | `Team.repositories` | `GET .../repos`, `GET .../repos/{owner}/{repo}` |
| Child teams | `Team.childTeams(immediateOnly)`, `ancestors`, `parentTeam` | `GET .../teams` |
| The viewer's teams | `organization.teams(userLogins: [viewer])` per organisation | `GET /user/teams` |
| A repository's teams | each team's `repositories` | `GET /repos/{owner}/{repo}/teams` |
| Pending invitations | not served | `GET .../invitations` (the organisation's pending invitations that add their invitee to the team), `GET /orgs/{org}/invitations/{id}/teams` |

### Visibility matrix

What each viewer gets. Cell values: the HTTP status, and the content in short. `?` means the spec and docs don't settle it, and it is an [open question](#open-questions). **Everything here is believed.** "Public" and "private" refer to a repo in the org. The App columns are for an installation whose repository selection includes the repo.

Conventions: a missing or hidden thing is **404 on REST** and **`null` with a `NOT_FOUND` error on GraphQL** ([error shapes](#error-shapes)). A **403** means the thing exists but the viewer isn't allowed to ask. Anonymous GraphQL is always refused (a 403 with a rate limit of 0, observed 2026-11-29), so the Anonymous column reads "403" for every GraphQL row and the table gives the REST answer.

**Organisation**

| Read | Owner | Member | Outside collab. | Non-member | Anonymous (REST) | App, permitted | App, not permitted |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `GET /orgs/{org}` (profile fields) | 200 | 200 | 200 | 200 | 200 | 200 | 200 |
| `GET /orgs/{org}` (full-detail fields: plan, `default_repository_permission`, `members_can_*`, counts of private repos) | 200, all present (observed) | 200: plan, counts and `members_can_*` present, `default_repository_permission` and `two_factor_requirement_enabled` **null** (observed) | same as non-member (?) | **absent** (observed, as a non-member `ghtwin-charlie`) | **absent** (observed) | the non-member tier (?) | the non-member tier (?) |
| GraphQL `membersCanForkPrivateRepositories` (non-null), `requiresTwoFactorAuthentication` | value | `FORBIDDEN` "`<login>` does not have the right permission to view membersCanForkPrivateRepositories." and, as the field is non-null, `organization: null` (observed, for a member and a non-member) | same (observed) | same (observed) | 403 | `FORBIDDEN` (?) | `FORBIDDEN` (?) |
| Unknown org | 404 | 404 | 404 | 404 | 404 | 404 | 404 |

**Membership**

| Read | Owner | Member | Outside collab. | Non-member | Anonymous (REST) | App, permitted | App, not permitted |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `GET /orgs/{org}/members` | 200, all (public and concealed; observed) | 200, all (observed) | 200, public only (?) | 200, public only: an empty list (observed) | 200, public only: an empty list (observed) | 200, all, with `members` read (believed) | **403** "Resource not accessible by integration" with `X-Accepted-GitHub-Permissions: members=read` (believed) |
| `GET /orgs/{org}/public_members` | 200 | 200 | 200 | 200 | 200 | 200 | 403, as above (believed: GitHub's permissions page lists it under `members`) |
| `GET /orgs/{org}/members/{user}` | 204 or 404 (observed) | 204 or 404 (observed) | 302 to `/organizations/{id}/public_members/{user}` (?) | **302** to the same, even for a user that exists and is no member (observed); about themselves, the 404 (captured 2026-12-01) | **302** (observed) | 204 or 404 (?) | 302 (?) |
| `GET /orgs/{org}/memberships/{user}` | 200 (observed) | 200 (observed) | 403 (?) | **403** "You must be a member of `{org}` to see membership information for `{user}`." for a user that exists, 404 for one that doesn't (observed) | **401** `Requires authentication` (observed) | 200 (?) | 403 "Resource not accessible by integration" (believed) |
| `GET /orgs/{org}/invitations` (pending) | 200 (observed) | **403** "You must be an admin to view organization pending invitations." (observed) | 403 (?) | **403**, the same (observed) | **401** (observed) | 403 (?) | 403 (?) |
| `GET /orgs/{org}/outside_collaborators` | 200 (observed); lists an accepted invitee, not a pending one (captured); `filter=2fa_disabled` `[]` on the lab, where everyone has two-factor (captured) | **403** "You must be an owner of this organization to list outside collaborators." (observed) | 403 (?) | **403**, the same (observed) | **401** (observed) | 403 (?) | 403 (?) |
| GraphQL `membersWithRole` | all, `hasTwoFactorEnabled` set | all (observed 2026-11-29, as a plain member), `hasTwoFactorEnabled` null | public only (?) | public only: an empty connection, not an error (observed; no membership of the test org is public) | 403 | all, with the `members` permission (believed) | `FORBIDDEN` "Resource not accessible by integration" on the field, the rest of the data served (believed) |
| GraphQL `pendingMembers` | list | `INSUFFICIENT_SCOPES` without `admin:org` (captured); behind an abstract fragment a connection, not an error (captured; the same list, believed) | as a member (?) | as a member (?) | 403 | `FORBIDDEN` (?) | as a member (?) |

**Repositories**

| Read | Owner | Member | Outside collab. | Non-member | Anonymous (REST) | App, permitted | App, not permitted |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `GET /repos/{o}/{r}`, public repo | 200, `permissions` all true (observed) | 200, `permissions` from base and direct grants (observed: write is `push`, `triage`, `pull`) | 200, `permissions.pull` only | 200, **`permissions.pull` only** (observed) | 200, **no `permissions` key** (observed) | 200 | 200 (?) |
| `GET /repos/{o}/{r}`, private repo | 200 | 200 (base read; observed) | 200 once the invitation is accepted, 404 while it is pending (captured: charlie) | **404** (observed) | **404** (observed) | 200 | 404 (?) or 403 |
| `GET /repos/{o}/{r}`, repo that doesn't exist | 404 | 404 | 404 | 404, **the same body as a private repo, `documentation_url` included** (observed) | 404, the same (observed) | 404 | 404 |
| `GET /orgs/{org}/repos` | all repos (observed) | all (base read; observed) | public, and the repositories they hold a grant on (captured: charlie, after accepting) | public only (observed) | public only (observed) | all in the selection | public only (?) |
| GraphQL `repository(owner, name)` private | repo | repo | repo if granted, else `null` + `NOT_FOUND` | `null` + `NOT_FOUND` (observed, with the message of a missing repository) | 403 | repo | `null` + `NOT_FOUND` (?) |
| GraphQL `Organization.repositories` | all | all | public, and any repository they hold a grant on (the cell said "public only", which holds when they have no grant) | public only (observed) | 403 | all | public only (?) |
| `viewerPermission` | `ADMIN` (observed) | `READ` or the direct grant (observed: `WRITE` for base read plus direct push) | the grant, or `READ` if public | `READ` (public; observed) | 403 | `null` (schema says so) | `null` |
| REST `permissions` object | all five true (observed) | per the effective rule (observed for write and base read) | per the effective rule | `pull` true only (observed) | omitted (observed) | per the effective rule (?) | (?) |

**Permissions and collaborators**

| Read | Owner | Member | Outside collab. | Non-member | Anonymous (REST) | App, permitted | App, not permitted |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `GET .../collaborators` | 200, all sources (observed) | 200 with write or above (captured: `org-reads`, private-sandbox); with base read **404 on a private repository, with an empty `X-Accepted-OAuth-Scopes`** (captured: alpha and bravo on private-collab) and 403 on a public one (?) | the same rule: charlie, with read, got the 404 (captured) | **403** "Must have push access to view repository collaborators." on a public repository, **404** on a private one (observed) | **401** (observed) | 403 or 404 below write (?) | the same (?) |
| `GET .../collaborators/{user}/permission` | 200 (observed); `none` for a pending invitee (captured) | 200 with write or above; 404 for base read on a private repository (captured) | the same rule | **403** "Must have push access to view collaborator permission." (public), 404 (private) (observed) | **401** (observed) | (?) | (?) |
| `GET .../collaborators/{user}` | 204, or 404 for a pending invitee and a non-collaborator (captured) | 204 or 404 with write or above; 404 for base read on a private repository (captured) | the same rule | 404 (believed: the description gives no 403) | **401** (believed) | (?) | (?) |
| `GET .../invitations` | 200, the pending invitations, `[]` once accepted (captured) | **403** "Must have admin rights to Repository." (captured: alpha) | 403 (believed) | 404 for a private repository (believed) | **401** (believed) | (?) | (?) |
| `GET /user/repository_invitations` | the viewer's own | the viewer's own | the invitee's, naming the private repository they can't read yet (captured: charlie) | the viewer's own | **401** (believed) | (?) | (?) |
| `GET /users/{u}/repos?type=member` and `type=all` | for a user: the public repositories they hold a direct grant on (`all` adds their own), the same for every viewer (captured: alpha and bravo, read by admin, alpha and anonymous); `[]` for an organisation's login, and for a user with no grant (captured: admin, charlie) | the same | the same | the same | the same | (?) | (?) |
| GraphQL `collaborators` | connection | connection if write or above, else `null` with `FORBIDDEN` "You do not have permission to view repository collaborators." (observed: a member with base read) | the same rule, so a connection with a grant of write or above (?) | `null` + `FORBIDDEN`, even on a public repository (observed) | 403 | the same rule, from the installation's level (?) | `null` + `FORBIDDEN` (?) |

**Actors**

| Read | Owner | Member | Outside collab. | Non-member | Anonymous (REST) | App, permitted | App, not permitted |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `GET /users/{user}` | 200 (observed) | 200 | 200 | 200 (observed) | 200 (observed) | 200 | 200 |
| `GET /users/{app-slug}[bot]` | 200, the bot (believed) | 200 | 200 | 200 | 200 | 200 | 200 |
| `GET /user`, `viewer` | the user (observed) | the user | the user | the user (observed) | 401 on REST (observed), 403 on GraphQL | 403 on REST; on GraphQL `FORBIDDEN` "Resource not accessible by integration" and `data: null` (?) | same |
| `GET /user/orgs`, `GET /user/memberships/orgs`, GraphQL `viewer.organizations` | includes the org | includes the org (observed) | excludes the org (?) | excludes the org (observed); **a pending invitee has no `/user/orgs` entry but a `state: "pending"` membership in `/user/memberships/orgs`** (observed) | 401 (observed) | 403 (?) | 403 |
| GraphQL `user(login).organizations` | the user's visible memberships | a fellow member sees a concealed membership (observed) | public memberships | public memberships only (observed) | 403 | (?) | (?) |
| `GET /installation/repositories` | 403 "You must authenticate with an installation access token in order to list repositories for an installation." (observed, for every user token) | 403 | 403 | 403 (observed) | 401 (observed) | 200, the selected repos (body from the spec, not observed) | 200, fewer repos |

A public user profile is the same for every viewer, so only the viewer's own identity differs.

### Error shapes

Believed from GitHub's documented and common behaviour. The first fidelity pass records the real ones, and these tables are then replaced.

| Case | REST | GraphQL |
| --- | --- | --- |
| Not found, or hidden private | 404, `{"message": "Not Found", "documentation_url": "...", "status": "404"}` | HTTP 200, `data.repository: null`, `errors[0]` `{type: "NOT_FOUND", path: ["repository"], locations, message: "Could not resolve to a Repository with the name 'o/r'."}` (observed 2026-11-29, in that key order). `organization`: "Could not resolve to an Organization with the login of 'x'."; `user`: "Could not resolve to a User with the login of 'x'."; `node`: [see above](#graphql-connections-observed-not-yet-a-recording) |
| Not authenticated | 401, `{"message": "Requires authentication", ...}` on viewer-only endpoints. A bad token gives `{"message": "Bad credentials"}` (observed 2026-11-29, public routes too) | A bad token: the same REST-shaped 401, even for a valid query (observed). No token: 403 `API rate limit exceeded for <ip>` (observed) |
| Forbidden | 403, `{"message": "Must have push access to view repository collaborators.", "documentation_url": "<the operation's>", "status": "403"}` (message varies per endpoint; the ones observed are in [REST organisation domain](rest-organisation.md#what-each-viewer-gets)) | HTTP 200, `errors[0].type: "FORBIDDEN"`, the field is `null`, and a non-null field takes its parent with it (observed 2026-11-29: "ghtwin-alpha does not have the right permission to view membersCanForkPrivateRepositories."; "You do not have permission to view repository collaborators.") |
| App lacks permission | 403, `{"message": "Resource not accessible by integration", ...}`, and `X-Accepted-GitHub-Permissions` | `errors[0].type: "FORBIDDEN"`, same message, partial `data` |
| Not implemented (the twin) | 501, `{"message": "not implemented", "documentation_url": "<the doc for it>", "operation": "<operationId>", "status": "501"}` ([REST codegen](rest-codegen.md)) | HTTP 200, the field is `null`, `errors[0]` `{type: "NOT_IMPLEMENTED", path, locations, message: "not implemented: Type.field"}` ([GraphQL codegen](graphql-codegen.md)) |

The last row is the twin's own and isn't from GitHub, so it can't be recorded; it needs only to be unmistakable.

### Pagination

|  | GraphQL | REST |
| --- | --- | --- |
| Request | `first`/`after`, `last`/`before`; `first` max 100 | `per_page` (default 30, max 100), `page` |
| Response | `pageInfo { hasNextPage, endCursor }`, `totalCount`, `edges { cursor }` | `Link` header, rels in the order `prev`, `next`, `last`, `first` (observed; [rules](rest-organisation.md#pagination-and-the-link-header)) |
| Cursor | Opaque, and keyset: `cursor:v2:` and a MessagePack `[key, id]`, or `[id]` for the default order (observed 2026-11-29, below). The twin's cursors are exactly that, per AGENTS.md | none; `page` is an offset |

The org domain's lists are small, so 100-versus-101 boundaries aren't recordable here (see [the decision](organisation-domain-first.md)).

#### GraphQL connections (observed, not yet a recording)

Observed 2026-11-29 with the persona accounts against `ghtwin-lab` (four repositories, three members), read-only. The twin copies each of these; where only one case was tried, the generalisation to the other connections is **believed**. The twin serves them from [`orgproj.Reader`](projection.md) and [`internal/github/graphql`](graphql-organisation.md).

- **Cursors are keyset and GitHub's own format.** URL-safe base64, with padding, of `cursor:v2:` and a MessagePack array: `[id]` with no `orderBy` (and for `membersWithRole`, `collaborators` and a user's `organizations`), `[key, id]` with one, where the key is the timestamp (`"2026-11-28T11:44:42Z"`) for `CREATED_AT`, `UPDATED_AT` and `PUSHED_AT`, and the name for `NAME`. `STARGAZERS` uses `[0, id]`, the count as an integer. The direction doesn't change the cursor. Decoding `Y3Vyc29yOnYyOpHOV_KiMQ==` gives the repository's database ID, 1475519025.
- **Order**: repositories by database ID with no `orderBy` (the same as creation order); members, collaborators and organisations by the user's or organisation's database ID. `NAME` order puts `private-collab` before `private-sandbox` before `sandbox-a`: believed to compare lowercase, since every name tried was.
- **Argument errors** (HTTP 200, `data` null up the first nullable parent, `path` the connection, `type` first in the error):
  - `first: 101` is `EXCESSIVE_PAGINATION`, "Requesting 101 records on the `repositories` connection exceeds the `first` limit of 100 records." when `totalCount` is selected, and "on the connection" when only `nodes` is (recorded for `Organization.repositories` in `captures/20261129T034940Z-reads` and `20261202T041348Z-validation`, and for `Repository.pullRequests` in `20261201T083900Z-limits`; that explains an earlier unrecorded note that it said "the connection"). Believed: named when both are selected, the same for the other connections, and always "the connection" for `Repository.collaborators`. Same for `last`.
  - `first: -1` is `INVALID_PAGINATION`, "`first` on the `repositories` connection cannot be less than zero."
  - `first` and `last` together is an error with **no `type`**: "Passing both `first` and `last` to paginate the `repositories` connection is not supported.", named or not as for `first: 101` (both recorded for `Organization.repositories`).
  - Neither, when `edges`, `nodes` or `pageInfo` is selected, is `MISSING_PAGINATION_BOUNDARIES`, "You must provide a `first` or `last` value to properly paginate the `repositories` connection." `totalCount` alone needs no page size.
  - `first: 0` and `last: 0` are valid: no edges, null cursors.
  - A cursor that isn't one is `INVALID_CURSOR_ARGUMENTS`, "`garbage` does not appear to be a valid cursor."; a cursor of the wrong shape for the order (an `[id]` cursor with `CREATED_AT`) is "The cursor does not appear to be a valid cursor." A cursor of the right shape from another ordering is not refused: it is read as a position in this one, and gives a meaningless page (a `CREATED_AT` cursor under `NAME`). The twin refuses only the wrong shape.
  - `null` and `""` for `first`, `last`, `after` and `before` mean absent.
  - `privacy` and `visibility` together is `ARGUMENT_ERROR`, "Privacy and visibility cannot both be specified".
  - A missing direction in `orderBy` fails validation, which is the schema's.
- **`pageInfo`** (four combinations observed): the window is what `after` and `before` bound. Forward, `hasNextPage` is whether the window holds more than `first`, and `hasPreviousPage` is whether `after` was given **and `before` wasn't**. Backward, `hasPreviousPage` is whether the window holds more than `last`, and `hasNextPage` is whether `before` was given and `after` wasn't. So `first: 3, after: X` says `hasPreviousPage: true` even when `X` is the last row, and `last: 1, before: Y` says `hasNextPage: true`. `startCursor` and `endCursor` are null for an empty page.
- **Believed, not observed**: the order the argument checks run in (only single faults were tried); where a never-pushed repository sorts under `PUSHED_AT`, and its cursor key (the twin: first, key empty; every test-org repository has been pushed); `NAME` order for non-ASCII names (the twin compares ASCII-lowercased names); and the App-bot `viewer` being `FORBIDDEN` (no installation token was available).
- **`totalCount`** counts the whole listing the viewer can see, whatever the window.
- **`nodes`**: `node(id:)` and `nodes(ids:)` take a node ID whose type prefix is a hint, not a key: `U_` finds a user _or_ an organisation (one ID space), `O_` only an organisation (an owner's ID with `O_` is not found), and the object's own ID comes back. An ID that doesn't decode is `NOT_FOUND` "Could not resolve to a node with the global id of 'x'" with **no full stop**; one that decodes but isn't `[0, id]` is "Invalid global ID template"; a well-formed ID that finds nothing, or nothing the viewer may see, has the first message **with** a full stop. In `nodes`, each failure is an error at `["nodes", i]` and the item is `null`. More than 100 IDs is `ARGUMENT_LIMIT`, "You may not provide more than 100 node ids; you provided 101.", and the response has **no `data` key at all**. A repository's legacy ID resolves, with a warning ([Identifiers](#identifiers)).
- **`repositoryOwner(login:)`** for a login that doesn't exist is `null` with **no error**, unlike `organization` and `user`.
- **A repository the viewer can't see** is `NOT_FOUND`, "Could not resolve to a Repository with the name 'ghtwin-lab/private-sandbox'.", the same text as for one that doesn't exist, for a non-member (observed). So are `organization { repository(name:) }` and a node ID.
- **`affiliations` and `ownerAffiliations`** make no difference on `Organization.repositories` (every combination, including `[]`, listed the same repositories for an owner, a member and a non-member). On `User.repositories` (and `viewer.repositories`, `repositoryOwner`) they do; see [what the twin does](graphql-organisation.md#a-users-repositories).
- **Token scopes are enforced** before the query runs: `User.email`, `Organization.requiresTwoFactorAuthentication` and `pendingMembers` answer `INSUFFICIENT_SCOPES` (no `path`, and no `data`) to a token without `user:email` or `read:user`, or `admin:org`, except behind a fragment that narrows an interface or union (captured 2026-12-01; modelled: [server](server.md#token-scopes)). What a token without `repo` or `read:org` gets isn't known ([backlog](../tasks/backlog/token-scopes.md)).
- **`Organization.name`** is the login when the organisation has no profile name, where REST's `name` is null (captured 2026-12-01). A user's `name` stays null.

#### REST lists (observed, not yet a recording)

Observed 2026-11-29 with the persona accounts against `ghtwin-lab` (four repositories, three members), read-only; the generalisation beyond the cases tried is **believed**.

The [`Link` header, `per_page` and `page`](rest-organisation.md#pagination-and-the-link-header), [sorts, `type`, `filter` and the other parameters](rest-organisation.md#query-parameters), and [the profile tiers, member checks and invitation dates](rest-organisation.md#what-each-viewer-gets) are there. Beyond them:

- **Order**: `GET /user/repos` and `GET /users/{user}/repos` default to `full_name`, ascending. Members and collaborators are by user ID.
- **`GET /user`** is `public-user` plus a null `notification_email` (for a token without the `user` scope), and `GET /users/{user}` takes an organisation's login.
- **404 bodies carry the operation's `documentation_url`**, except `GET /users/{user}`, which sends the generic `https://docs.github.com/rest`; a 401 sends the generic one except on `GET /user/repos` and `GET /installation/repositories`.
- **Unauthenticated**: a repository's collaborators, invitations, outside collaborators, memberships and `/user/*` are 401 `Requires authentication`; the public reads (`/orgs/{org}`, its members and repositories, a public repository, a user) are 200.
- **Fields**: `GET /repos/{o}/{r}` carries the merge options only for a viewer with push; `has_downloads` and `use_squash_pr_title_as_default` disappear under `2026-03-10`; an invitation's node ID is `OI_` and base64 of the MessagePack `[0, organisationID, invitationID]`.

### Cross-cutting rules

- **Visibility first.** Every read resolves the viewer, then the effective permission, then the answer. A private repo the viewer can't read is indistinguishable from one that doesn't exist.
- **Known fields only.** Unimplemented fields, endpoints and arguments are errors, never defaults.
- **Same projection, two APIs.** REST and GraphQL read the same rows. The [agreement tests](api-agreement.md) assert that the same viewer gets the same facts from both.
- **REST tolerates bad query values.** Malformed or out-of-range values (`per_page=abc`, `page=abc`, `type=bogus`) are ignored with a 200 and the defaults, and `per_page` above 100 is capped (observed 2026-11-29). Unknown paths, and methods a path doesn't have, are 404s.
- **REST JSON formatting depends on the client.** curl's user agent gets indented JSON; other clients (Go's default, `gh`) get compact JSON (observed 2026-11-29). The twin always sends compact JSON.
- **Rate limits are per viewer** (observed for installation tokens: 5000 an hour core, with `X-Accepted-GitHub-Permissions`). The twin models them per caller and resource: [rate limits](rate-limits.md).

### REST API versions

REST is versioned by date, chosen per request with the `X-GitHub-Api-Version` header. GitHub supports `2022-11-28` and `2026-03-10`. Observed 2026-11-29 against `api.github.com`, with a token and without:

| Request | Response |
| --- | --- |
| No header | The `2022-11-28` version (also GitHub's docs) |
| A supported version | That version |
| Every response from a known route, including its 404s | `X-GitHub-Api-Version-Selected: <version>`. Not on the version errors, and not on an unknown route's 404 (the route is resolved before the version) |
| An unknown version (`2021-01-01`, `garbage`), with a token | 400, `{"message": "Bad Request", "errors": "The version you specified in the \"X-GitHub-API-Version\" request header, \"garbage\", is not a supported version. The following versions are currently supported: \"2026-03-10\" (most recent) and \"2022-11-28\".", "documentation_url": "https://docs.github.com/rest", "status": "400"}`. `errors` is a string here, not the usual array |
| A retired version | 410 Gone (believed, from GitHub's docs; no version has been retired, so it can't be observed). The twin's body copies the 400's, with `"Gone"` and "is no longer supported" (a guess) |
| A version before its release date (the twin's clock set back) | 400, as an unknown version, listing only the versions released by then (believed) |
| Without a token | Responses are cached per URL and the cache ignores the header (it isn't in `Vary`): whichever version filled the cache is served, even for `garbage`, with a 200. The twin doesn't model this CDN artefact ([backlog](../tasks/backlog/rest-version-cache-toggle.md)) |

**Retirement follows the clock.** GitHub supports a version for at least 24 months after its successor is released (believed, from the API versions doc). The twin retires a version once the simulated clock passes its successor's release date plus 24 months, so `2022-11-28` returns 410 from `2028-03-10`. Each version's release date and the window are configuration.

**What `2026-03-10` removes in our domains** (observed for the first two and `assignee`, otherwise from the spec's changelog): `has_downloads` from repositories, `merge_commit_sha` and the singular `assignee` from pull requests, `use_squash_pr_title_as_default` from repository settings, and `rate` from `GET /rate_limit`. The `beta` media type is deprecated. The full list is GitHub's `CHANGELOG.md` beside the descriptions. Both versions render the same projection: the generator makes a field that `2026-03-10` removes optional, a handler sets it only for the version that has it (`has_downloads`), and a test checks every served field against both pinned schemas ([REST organisation domain](rest-organisation.md#rest-api-versions)). `use_squash_pr_title_as_default` and the organisation's `secret_scanning_push_protection_custom_link_enabled` are not served.

### Unimplemented fields and operations

1. **A REST object leaves out the fields the twin doesn't serve**, never zero-filled or given a plausible default: **absent, not null**, so a consumer can tell a gap in the model from GitHub's own null, and each successful response lists the omitted top-level fields in an `X-Twin-Omitted-Fields` header ([REST organisation domain](rest-organisation.md#how-a-body-is-made)).
2. **A REST operation the twin doesn't serve** is a 501, `{"message": "not implemented", "documentation_url": <GitHub's doc for the operation>, "operation": <operationId>, "status": "501"}` ([REST codegen](rest-codegen.md)).
3. **A GraphQL field not in `fields.txt`** is `null` with a `NOT_IMPLEMENTED` error, in GitHub's execution-error shape ([GraphQL codegen](graphql-codegen.md)).
4. **The App's viewer in GraphQL**: `viewer` for an installation is `FORBIDDEN` (**believed**, not observed), "Resource not accessible by integration", and as `viewer` is `User!` the whole of `data` is null. Everything else an installation reads works as for a user, with `viewerPermission` null.

## Open questions

Settle by recording against `ghtwin-lab`. Grouped by the viewer whose recording settles each; the numbers are fixed, as code and docs name them. **Answered** ones keep their answer here. "Observed" without a date is REST, 2026-11-29.

**Owner (`ghtwin-admin`)**

1. The nullability of each key of `GET /orgs/{org}` for an owner. **Observed**: a plain member and an owner get the plan (`{"name":"free","space":976562499,"private_repos":10000,"filled_seats":4,"seats":0}` on the Free test org); an owner gets 31 more keys than a member, a non-member 29 profile keys only; the `members_can_*` flags are present for a member. GraphQL can read none of base permission and plan.
2. Does a `default_repository_permission` of `none` appear as `null` or `"none"`? Not tried; read reads `"read"` (observed).
3. **Answered (observed)**: `GET /orgs/{org}/repos` with no `sort` is by ID ascending, with a `sort` descending (full_name ascending); members by user ID; the `Link` shape is in [REST lists](#rest-lists-observed-not-yet-a-recording).
4. What bumps a repository's `updated_at` after its creation (a push, an issue, a PR, a settings change)? **Captured 2026-12-02 through the API** (`auto_init`): `updated_at` and `pushed_at` are the README commit's time, 1 s after `created_at` (2 s for an empty one, with no commit). The web UI isn't recorded.
5. The node ID format of a bot and an App, and REST's `node_id`. **GraphQL observed 2026-11-29: new format for an organisation, user and repository** (`O_kgDOFZhgGw` is the test org, as computed); a legacy ID is accepted on input.
6. **Answered (observed)**: `GET .../collaborators` on the public `sandbox-a` lists owners as `admin` and every member with their effective role (`read` by base permission, `write` by direct grant), `role_name` values `admin`, `write`, `read`; `affiliation=direct` omits the owner; `permission=push` keeps writers and admins.
7. Pending state: what `GET /orgs/{org}/memberships/{user}` and `/orgs/{org}/invitations` return for an invited user who hasn't accepted.
8. Does a membership change, a repo creation, or a collaborator change bump the org's `updated_at`?
9. **Answered (observed 2026-11-29)**: `membersWithRole` pages by keyset cursor (`[id]`). `pendingMembers` needs `admin:org`, which the persona tokens lacked.

**Member (`ghtwin-alpha`)**

10. **Answered (observed)**: a plain member sees the org's full-detail fields, with the two owner-only settings `null` ([REST lists](#rest-lists-observed-not-yet-a-recording)).
11. **Answered (GraphQL, observed 2026-11-29)**: a member sees concealed members in `membersWithRole`, with `hasTwoFactorEnabled` null (an owner sees `true`).
12. **Answered (observed)**: `GET /orgs/{org}/members/{user}` is a 204 for a member of the organisation, 404 for one who is not (a pending invitee too).
13. **Answered (observed)**: the collaborators of `private-collab` to a member with only base read are a REST **404**, for the list and for one user's permission, and a GraphQL `null` with `FORBIDDEN`; a member with push gets the list.
14. **Answered (observed)**: base read plus a direct push is `viewerPermission` `WRITE`, and `push`, `triage` and `pull` true; base read alone is `pull` only.
15. **Answered (observed)**: `GET /user/orgs` lists `organization-simple` objects, and `/user/memberships/orgs` `org-membership` with `direct_membership: true` (`false` while pending) and `enterprise_teams_providing_indirect_membership: []`.

**Outside collaborator (`charlie` as a collaborator on `private-collab`)**

16. **Answered (captured, `org-reads`, charlie after accepting read on private-collab)**: 200, `viewerPermission` `READ`; `GET /orgs/{org}/repos` and `GET /user/repos?affiliation=collaborator` both list it.
17. **Answered (captured)**: in `outside_collaborators` and `collaborators?affiliation=outside`, once accepted.
18. Do they get a 302 or a 404 on `members/{user}`, and a 404 or 403 on `memberships/{user}`?
19. **Answered (captured, `org-reads`, 2026-12-02; modelled)**: the invitation is a pending state. `PUT .../collaborators/{u}` for a non-member is a 201 with the invitation; the admin's invitations list has it (a reader gets a 403), the invitee's `/user/repository_invitations` names the repository, `collaborators/{u}` is a 404 and the permission `none`, and the repository is a 404 to the invitee until they accept. charlie was also a pending org invitee and flagged: that the org invitation made no difference is believed.

**Non-member (`ghtwin-charlie`, flagged, so mark the recordings)**

20. **Answered (observed)**: a private repository is a 404 with the same body (`documentation_url` included) as one that does not exist.
21. **Answered (observed)**: `permissions` on a public repo is `pull: true` only; an anonymous caller has no `permissions` key.
22. **Answered (observed)**: `members/{user}` is a 302 to `/organizations/{id}/public_members/{user}`; `memberships/{user}` a 403 for a user that exists; `invitations` and `outside_collaborators` a 403.
23. **Answered (observed)**: `GET .../collaborators` on a public repo is a 403, "Must have push access to view repository collaborators."; GraphQL `FORBIDDEN`, "You do not have permission to view repository collaborators.", the repository itself readable.
24. Does `membersWithRole` show a non-member the public members? **Observed 2026-11-29: an empty connection** (`totalCount` 0). No membership of the test org is public, so "public only" is the believed rule.

**Anonymous (no credential)**

25. **Answered (observed)**: 200 with the public tier of the body (29 keys for the organisation), `permissions` omitted, rate limit 60 an hour.
26. Is the anonymous GraphQL answer stable, or this address's limit? Observed 2026-11-29: 403 `API rate limit exceeded for <ip>...`, graphql rate limit 0 ([server](server.md#what-github-returns-observed-not-yet-a-recording)).
27. **Answered (observed)**: 401 `Requires authentication` for `/user`, `/user/orgs`, `/user/memberships/orgs` and `memberships/{user}`.

**App installation (`ghtwin-app-reader`)**

28. Identity: the bot's login (`ghtwin-app-reader[bot]`?), its `id` (the bot's, or the App's), and `type: "Bot"`; what GraphQL `viewer` returns, and what `GET /user` returns.
29. `GET /installation/repositories` for an installation token: the exact body, ordering and pagination (the twin serves `total_count`, `repository_selection` and `repositories`, from the spec). **Observed**: a user's token is a 403 and no token a 401, with the messages in [REST organisation domain](rest-organisation.md#what-each-viewer-gets).
30. The `permissions` object and `viewerPermission` (schema says null) for an installation, on public and private repos. Does `X-Accepted-GitHub-Permissions` appear on these routes?
31. Which org full-detail fields the App sees (does Administration or "Organization plan" read unlock them?), and whether it sees concealed members and pending invitations.
32. Which of the `?` cells for "App, not permitted" are right. The twin answers them from GitHub's per-operation permissions (each operation's `X-Accepted-GitHub-Permissions`: a 403 "Resource not accessible by integration" on REST, `FORBIDDEN` on the GraphQL field), not from the user-viewer tiers the cells guessed; a narrower App would confirm them ([backlog](../tasks/backlog/github-app-auth.md), [record App auth](../tasks/backlog/record-app-auth.md)).

**Any viewer**

33. Rate-limit headers and GraphQL `rateLimit` costs per viewer kind.
34. Whether REST `User` and GraphQL `User` agree on a private email (`""` against `null`).
35. Whether the REST org repo type filter `member` lines up with GraphQL's `ownerAffiliations`. **GraphQL observed 2026-11-29**: `affiliations` and `ownerAffiliations` have no effect on `Organization.repositories`; on `User.repositories` they are two filters ([graphql-organisation.md](graphql-organisation.md#a-users-repositories)).
36. A retired REST API version: the 410 body, and whether a request without a header moves to the next version or gets the 410. Unrecordable until GitHub retires `2022-11-28`.
37. An unknown REST API version without a token, from a URL that isn't cached.
38. **Answered (captured 2026-12-02)**: a repository created with an initial commit has a `pushed_at` a moment after `created_at`, the README commit's time (1 s in `new-repos`, 1 to 3 s over the lab's repositories). The twin uses 2 s ([`repo_setup_delay`](consistency.md#repository-set-up)) for both kinds, and dates the commit then.
39. Does a fork get default labels or the source's labels? (The twin gives it none, believed.) **Captured 2026-12-02, `forks`**: it has the source's `pushed_at`, its own `created_at`, and starts non-empty with the source's branches (the default only with `default_branch_only`).
40. Do outside collaborators count in the plan's `filled_seats`? **Captured 2026-12-01: pending invitations do** (3 members and charlie's invitation filled 4).
41. Stars and watches when access goes: does a star stay (and count) when its user loses read access; does a subscription? When the repository goes private, do they all go, as the page on visibility is remembered to say, and does someone who ignores it still? And does starring bump `updated_at` (believed yes), and do a creator and a user given push get subscribed automatically (none was, in `org-users`; the setting may have been off)?

## Pull request domain

In [its own doc](domain-pull-requests.md). It reads [repository permissions](#repository-permissions) for visibility and [membership](#membership) for `authorAssociation`, and shares the [conventions](#how-to-read-this), [error shapes](#error-shapes), [pagination](#pagination) and [REST versions](#rest-api-versions).
