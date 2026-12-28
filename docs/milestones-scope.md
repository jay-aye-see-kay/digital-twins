# Milestone scopes and what 100% means

> What each milestone covers (REST operations by operationId, GraphQL fields and mutations, git transports), what is out or later and why, who each operation is recorded as, and how `mise run fidelity` says a milestone is at 100% (decided 2026-12-03).

[Milestones](../tasks/milestones.md) go in this order, one domain at a time, reads and writes together: **1 organisations and users, 2 issues, 3 the git database, 4 pull requests, 5 checks and statuses, 6 branch protection, 7 webhooks, 8 packages, 9 Actions, 10 releases**. Copilot data and the Buildkite twin come later and aren't scoped here.

## The lists are generated

Nothing here is typed by hand per operation. The scope is a set of rules over GitHub's pinned specs, so a list can't go stale or miss an operation:

| File | What |
| --- | --- |
| [`internal/scope/rest.rules`](../internal/scope/rest.rules) | One rule per line: milestone, status (`in`, `out`, `later`), a `category/subcategory` or `op:operationId` glob, and a reason for anything not in. The last matching rule wins |
| [`internal/scope/graphql.rules`](../internal/scope/graphql.rules) | The same for GraphQL types, fields and mutations |
| [`docs/scope/rest.txt`](scope/rest.txt) | Every REST operation of each milestone: status, viewer profile, operationId, method, path, reason. **The capture checklist** |
| [`docs/scope/graphql.txt`](scope/graphql.txt) | Every GraphQL field and mutation of each milestone's types, with status and reason |

`mise run gen` rewrites the two lists (`go run ./cmd/scope`); `go run ./cmd/scope summary` prints the counts below, and `go run ./cmd/scope queries 2` prints milestone 2's field-by-field GraphQL reads (one document a type, each tested to validate against GitHub's schema) for `scripts/capture/issues-fields.sh`. A test fails if a list is stale, if a rule matches nothing, if an operation exists in one API version and not the other, or if a count in this page is wrong.

Both REST descriptions (`2022-11-28`, the default, and `2026-03-10`) list **the same 1,281 operations**; they differ in schemas, not in routes. So one list serves both versions, and "covered" means recorded in each.

## Counts

| Milestone | REST in | REST out | REST later | GraphQL fields in | out | later | Mutations in | out | later |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 Organisations and users | 139 | 70 | 92 | 489 | 51 | 251 | 19 | 47 | 0 |
| 2 Issues | 65 | 3 | 15 | 563 | 6 | 17 | 38 | 0 | 0 |
| 3 Git database | 44 | 0 | 0 | 233 | 2 | 1 | 6 | 0 | 0 |
| 4 Pull requests | 34 | 0 | 9 | 479 | 7 | 56 | 30 | 0 | 0 |
| 5 Checks and statuses | 15 | 0 | 0 | 171 | 1 | 2 | 5 | 0 | 0 |
| 6 Branch protection | 42 | 0 | 11 | 209 | 3 | 10 | 8 | 0 | 0 |
| 7 Webhooks | 35 | 0 | 4 | 0 | 0 | 0 | 0 | 0 | 0 |
| 8 Packages | 24 | 0 | 3 | 0 | 0 | 55 | 0 | 0 | 1 |
| 9 Actions | 101 | 2 | 17 | 103 | 0 | 2 | 6 | 0 | 0 |
| 10 Releases | 16 | 0 | 0 | 52 | 0 | 0 | 0 | 0 | 0 |
| In no milestone yet | 0 | 0 | 540 | 0 | 0 | 0 | 0 | 0 | 125 |

- A milestone's `out` and `later` operations are the ones in its categories that it doesn't cover, so a reader sees what was weighed. The 540 operations in no milestone are the rest of Actions, Copilot, security, and the other categories nothing has scoped yet; `rest.txt` counts them by category.
- GraphQL fields are those of object types a rule names, plus every mutation. A field's milestone is the later of its type's and its return type's: `Repository.issues` is milestone 2's though `Repository` is milestone 1's, so each milestone's list is what its captures read and its implementation resolves. A field of an `in` type that returns a type no milestone models is `later`; a deprecated one is `out`. Fields of `out` types (Enterprise, audit entries, sponsors) are not listed one by one. Interfaces and unions are covered through the object types that implement them.
- Milestone 1 is large because its `in` list holds everything an organisation or a user is: the repository as a container (`repos/repos`, 33 operations, and all its fields), teams, collaborators and invitations, stars and watches, App installations, social accounts and keys.

## Milestone 1: organisations and users

| Group (REST category/subcategory) | Status | Why |
| --- | --- | --- |
| `orgs/orgs`, `orgs/members`, `orgs/outside-collaborators`, `orgs/blocking` | in | the domain |
| `orgs/organization-roles`: list and get | in, a **plan probe** | custom roles need a paid plan; record whatever Free answers, the error shape included |
| `orgs/organization-roles`: assign and revoke | out | needs custom roles |
| `orgs/delete` | out | would delete the only test org |
| `orgs` immutable-releases settings | later | releases domain |
| `orgs/webhooks`, `repos/webhooks`, `apps/webhooks`, `activity/events` | [milestone 7](#milestone-7-webhooks) |  |
| `orgs/custom-properties`, `repos/custom-properties` | later | no consumer reads them yet |
| `orgs/personal-access-tokens`, `orgs/artifact-metadata`, `orgs/attestations`, `users/attestations`, `repos/attestations` | later | fine-grained tokens, packages and supply chain |
| `orgs/api-insights`, `orgs/network-configurations`, `orgs/security-managers` | out | Enterprise Cloud, or deprecated and paid |
| `teams/teams`, `teams/members` (the `/orgs/{org}/teams/...` operations) | in | membership and review requests need teams; the organisation domain left them out of v1 and this milestone brings them in |
| `/teams/{id}` legacy operations | out | deprecated by GitHub |
| `users/users`, `followers`, `blocking`, `keys`, `ssh-signing-keys`, `social-accounts`, `emails` (list, visibility) | in | the domain |
| `users/emails`: add and delete | out | mail to an address the test org doesn't control |
| `users/gpg-keys` | later | with signed commits in milestone 3's verification fields |
| `apps/apps`, `apps/installations`: reads, `create-installation-access-token`, installation token revoke, `get-*-installation` | in | the App as an actor; its JWT operations are checked as `app` |
| `apps` delete installation | out | only Jack can restore the installation, by hand |
| `apps` suspend and unsuspend installation | [milestone 7](#milestone-7-webhooks) |  |
| `apps` user-to-server operations, OAuth Apps, manifests, marketplace | out | need a token or a secret no capture actor has, or not a consumer surface |
| `repos/repos` (lifecycle, settings, lists, topics, teams), `collaborators/*`, `op:repos/list-forks` | in | the repository as the container the domain's permissions apply to |
| `repos/transfer` | out | a transfer to a user needs that user's emailed acceptance |
| `repos/list-public` | out | pages through all of GitHub |
| Dependabot and vulnerability toggles, `list-languages`, `list-activities` | later | security, linguist, events |
| `activity/starring`, `activity/watching` | in | stars and watchers are fields of the repository |
| `activity/notifications` | later | the inbox needs a consumer first |
| `search/users`, `search/repos` | in | the search service lags writes; that lag is a declared nothing-to-fix cause |
| `search/code`, `search/topics` | out | their own index and ranking |
| `meta/meta`, `rate-limit` | in | `meta/root` is done; the rest is cheap |

GraphQL: `Query` (`viewer`, `organization`, `user`, `repositoryOwner`, `repository`, `node`, `nodes`, `rateLimit`, `topic`, `resource`), `Organization`, `User`, `Bot`, `App`, `Team`, `OrganizationInvitation`, `RepositoryInvitation`, `Repository`, stars, followers, collaborators, members, topics, and the 19 mutations that act on them (`createRepository`, `updateRepository`, archive and unarchive, `removeOutsideCollaborator`, follow and unfollow, `addStar`, `removeStar`, `changeUserStatus`, `updateTopics`, `updateSubscription`, `updateTeamsRepository`, and a few settings). GraphQL has no invitation or membership mutations: those are REST only, and the lists say so by not listing any. Out: `ActorLocation`, which only audit log entries reach, `UserEmailMetadata`, which only SAML and SCIM identities reach, and `User`'s four `viewerCopilotAgent*Channel` fields, live-update channels for Copilot agent sessions, which the twin can't serve.

## Milestone 2: issues

| Group | Status | Why |
| --- | --- | --- |
| `issues/issues`, `comments`, `labels`, `milestones`, `assignees`, `events`, `timeline`, `sub-issues`, `issue-dependencies` | in | the domain |
| `orgs/issue-types`, `repos/issue-types`, `users/issue-types` (the list) | in | issue types are on Free |
| `users/issue-types`: create, update, delete | out | a user account has no issue types (the list answers 403; card 050, 2026-12-03) |
| issue reactions: create, list, delete, for issues and issue comments | in | the reactions of this domain |
| `search/issues-and-pull-requests`, `search/labels` | in | issue search |
| `issues/artifacts`, `issue-field-values`, `relates_to`, suggestions | later | previews; whether Free offers them is unverified. Card 050's capture may move them in |
| `orgs/issue-fields`, `users/issue-fields` | later | public preview |
| `activity/events` for issues | [milestone 7](#milestone-7-webhooks) | the events feed |

GraphQL: `Issue`, `IssueComment`, `Label`, `Milestone`, `IssueType`, `Reaction`, the issue timeline items (events), `SubIssuesSummary`, and 38 mutations (create, update, close, reopen, delete and transfer issues; comments and their pins and minimizing; labels; assignees; lock; reactions; sub-issues; blocked-by; issue types). `transferIssue` has no REST operation: card 050 needs a second repository for it. Pull requests are issues over REST, so the same operations serve a pull request's issue facet; milestone 4 doesn't list them again.

## Milestone 3: the git database

| Group | Status | Why |
| --- | --- | --- |
| `git/blobs`, `trees`, `commits`, `refs`, `tags` | in | the domain |
| `repos/contents` (including readme, tarball and zipball) | in | the contents API writes commits; recordings compare the 302; [local downloads](domain-git.md#contents) must also work through an ordinary redirect-following client |
| `branches/branches` (list, get, rename, merge, merge-upstream) | in | branches are refs |
| `commits/commits` (list, get, compare, branches-where-head) | in | commits |
| `repos/list-tags`, `list-contributors`, `get-hash-algorithm`, `create-fork`, `create-using-template`; `search/commits` | in | they read or copy git content |
| `commits/commits` pull requests for a commit | milestone 4 |  |
| `branches/branch-protection` | later | its own milestone: the rules that gate merges. Milestone 4's merge-gate scenarios set protection through the lab story |
| `commits/statuses` | milestone 5 |  |
| `commits/comments` | in | [commit comments](domain-git.md#commit-comments): built offline, and believed until [captured](../tasks/backlog/capture-commit-comments.md) |

GraphQL: `GitObject` (through `Repository.object`), `Commit`, `Tree`, `TreeEntry`, `Blob`, `Tag`, `Ref`, `GitActor`, the signature types, `Comparison`, `Blame`, and the mutations `createRef`, `updateRef`, `updateRefs`, `deleteRef`, `createCommitOnBranch` and `mergeBranch`.

### Git transports

| Transport | Status | Why |
| --- | --- | --- |
| Smart HTTP read: clone, fetch, `ls-remote`, protocol v0 and v2, shallow and partial clones, anonymous and with a token | in | served today by `git http-backend` ([git](git.md)); needs an authenticated and a private recording |
| Smart HTTP write: push (`git-receive-pack`), and what the API shows after it (refs, `pushed_at`, commits) | in | the milestone's write path for real git. Built ([pushes](git.md#pushes)) |
| SSH, clone and push | **later** | below |
| `git://` and dumb HTTP | out | no consumer uses them |

**SSH is later, not in milestone 3.** The bytes of a clone or a push are the same `upload-pack` and `receive-pack` over either transport, so HTTP fidelity covers the protocol; SSH adds only key authentication and host keys. The pipelines this twin serves authenticate with tokens and App installation tokens, which work over HTTPS only (an App has no SSH key), so a consumer that needs SSH has not appeared. Recording SSH would store a persona's SSH key and GitHub's host fingerprints on Jack's machine for a surface nothing reads, and serving it means an embedded SSH server and its own auth model in the twin. The keys REST API (`users/keys`) is in milestone 1 as data. SSH becomes its own card the day a consumer clones over `git@`.

## Milestone 4: pull requests

| Group | Status | Why |
| --- | --- | --- |
| `pulls/pulls`, `comments`, `reviews`, `review-requests` | in | the domain, with merge, update-branch and the async merge |
| review comment reactions: create, list, delete | in |  |
| `repos/list-pull-requests-associated-with-commit` | in |  |
| `pulls/stacks`, `pulls/agent-merge`, `pulls/copilot-code-review` | later | previews and Copilot |

GraphQL: `PullRequest` and what hangs off it (reviews, threads, review comments, commits, changed files, review requests, timeline items), and 30 mutations. The merge queue's are [milestone 6](#milestone-6-branch-protection)'s. Most of this milestone is served read-only already ([REST pull requests](rest-pull-requests.md), [GraphQL pull requests](graphql-pull-requests.md)); getting to 100% is the writes, both API versions, and the gaps `mise run fidelity` shows. Its captures reuse the 20 existing scenarios and add what's missing; a capture card is made when milestone 3's implementation is done.

## Milestone 5: checks and statuses

The model is [checks](domain-checks.md); the cards are 139 to 148.

| Group | Status | Why |
| --- | --- | --- |
| `commits/statuses` (create, list, the combined status) | in | the domain: what a CI system without an App posts, and what a pipeline gating on CI reads |
| `checks/runs`, `checks/suites` (runs with their output and annotations, suites, rerequests, the suite preferences) | in | the domain. Creating and updating a run or a suite needs a GitHub App installation with `checks:write`; a user's token is refused, and the twin says so as GitHub does |
| `actions/workflows`, `workflow-runs`, `workflow-jobs` | [milestone 9](#milestone-9-actions) | here a workflow run is only the check suite GitHub Actions makes, so gh's `checkSuite { workflowRun { workflow { name } } }` reads |
| deployments, `CheckRun.deployment`, `pendingDeploymentRequest`, `CheckSuite.push` | later | no milestone models deployments or pushes as objects |

GraphQL: `Commit.status`, `statusCheckRollup` and `checkSuites`, `PullRequest.statusCheckRollup`, `StatusCheckRollup` and its `contexts` (`StatusContext`, `CheckRun`) with the counts by state, `Status`, `CheckRun`, `CheckSuite`, `CheckAnnotation`, `CheckStep`, `isRequired`, and the 5 mutations `createCheckRun`, `updateCheckRun`, `createCheckSuite`, `rerequestCheckSuite` and `updateCheckSuitePreferences`. Of `WorkflowRun` and `Workflow` only their identity (names, numbers, event, dates, URLs, the suite); of `BranchProtectionRule` only the pattern and the review and status check settings, through `Ref.branchProtectionRule` and `Repository.branchProtectionRules`, the rest [milestone 6](#milestone-6-branch-protection)'s. `Workflow.runs` is the only way to reach `WorkflowRunConnection` and `WorkflowRunEdge`, so their six fields follow it to the Actions milestone. GitHub has no GraphQL mutation for a commit status.

**Recording it.** Statuses are posted by the write personas (alpha, bravo). A check run can only be made by an App, and the writer App can't be installed (2026-12-09), so the check runs on record are those GitHub Actions makes from a workflow alpha pushes: Actions is on in the test org. An App's own check runs, suites and preferences, and required checks (an admin setting while admin is flagged), wait; card 147 says which.

## Milestone 6: branch protection

The models are [branch protection](domain-branch-protection.md), whose cards are 166 to 179, [rulesets](rulesets.md), whose cards are 224 to 238, and the [merge queue](merge-queue.md), whose cards are [listed](../tasks/backlog/merge-queue-cards.md).

| Group | Status | Why |
| --- | --- | --- |
| `branches/branch-protection` (33 operations: the whole rule, and each of its settings) | in | the domain: what an admin, or an App with `administration:write`, sets to gate merges and pushes |
| `repos/codeowners-errors` | in | a rule can require a code owner's review, so the file is modelled |
| `repos/rules` (8 operations: a repository's rulesets, their history, and a branch's rules) | in | a second gate beside protection, which combines with it |
| `repos/rule-suites` | later | a refused push or merge is no event, so the log can't give them ([why](rulesets.md#rule-suites)) |
| `orgs/rules`, `orgs/rule-suites` | later | they need a paid plan, which the test org hasn't |

GraphQL: the settings of `BranchProtectionRule` milestone 5 doesn't read, its `branchProtectionRuleConflicts` and its four allowance connections, `Ref.refUpdateRule` (what a viewer who isn't an admin reads), and the mutations `createBranchProtectionRule`, `updateBranchProtectionRule` and `deleteBranchProtectionRule`. `requiredDeploymentEnvironments` waits for deployments. For rulesets: `Repository.ruleset` and `rulesets`, `Ref.rules`, the ruleset with its rules, conditions and bypass actors, the parameters of the rules the twin serves, and `createRepositoryRuleset`, `updateRepositoryRuleset` and `deleteRepositoryRuleset`. Later: an organisation's rulesets and the conditions only they have. For the merge queue: `Repository.mergeQueue`, `PullRequest.mergeQueue` and `mergeQueueEntry`, the queue with its configuration and entries, the rule's parameters, the two timeline events, and `enqueuePullRequest` and `dequeuePullRequest`; its two estimated times are later, for no document gives GitHub's rule. Auto-merge stays in milestone 4: `PullRequest.autoMergeRequest` and its two mutations are in, `AutoMergeRequest`'s fields later ([auto-merge](../tasks/done/222-auto-merge.md)).

REST has no operation for a merge queue. It is asked for by `pulls/merge-async` (milestone 4), turned on by a ruleset's rule, and told of by `merge_group` webhooks, which [milestone 7](#milestone-7-webhooks)'s block doesn't count.

**Recording it.** Protection needs an admin, and admin waits ([test org](test-org.md#runbook-milestone-5s-captures)); some of the 33 operations are on record already, as scaffolding of milestone 3's and 4's captures. The rest is [capture-branch-protection](../tasks/backlog/capture-branch-protection.md), [capture-rulesets](../tasks/backlog/capture-rulesets.md) and [capture-merge-queue](../tasks/backlog/capture-merge-queue.md).

## Milestone 7: webhooks

The model is [webhooks](webhooks.md); the cards are 180 to 192, for the App's part, then 250 to 253, 263 to 267 and 268, for the other domains' events, a repository's and an organisation's own webhooks, and the events feed.

| Group | Status | Why |
| --- | --- | --- |
| `apps/webhooks` (5 operations: the App's webhook, its deliveries, a redelivery) | in | the domain, as an App needs it. Recorded as `app`, with the App's JWT |
| `apps` suspend and unsuspend installation | in | [who gets a delivery](webhooks.md#who-gets-a-delivery) depends on it. Recorded as `app`: by the documents the App restores what it suspended with the same JWT |
| `repos/webhooks` (12 operations) | in | [a repository's own webhooks](webhooks.md#a-repositorys-own-webhooks), for consumers that aren't Apps |
| `orgs/webhooks` (11 operations) | in | [an organisation's own webhooks](webhooks.md#an-organisations-own-webhooks), likewise |
| `activity/events` (5 of 9 operations) | in | [the events feed](events-feed.md), another view of the same causes. The network's, an organisation member's and what a user received are later: what is in them isn't documented |

GraphQL has nothing here: no type, field or mutation for a webhook or its deliveries. So the block counts 0 fields and 0 mutations, and only REST and the scenarios' values can hold it back.

**Deliveries aren't operations**, so the block doesn't count them: MET would say that the operations are recorded and replay, and nothing about the [events](webhooks.md#events) a webhook is sent. The milestone isn't at 100% until those are recorded too. A payload is evidence only when a delivery recorded from GitHub, of the same cause, matched what the twin renders. Agreeing with GitHub's schema, with the published samples or with the twin's own `GET` isn't, so every payload is believed until [the captures](../tasks/backlog/capture-app-webhooks.md), which read deliveries back through `GET /app/hook/deliveries/{id}`.

## Milestone 8: packages

The model is [packages](packages.md); the cards are 198 to 220, the container registry first, then npm.

| Group | Status | Why |
| --- | --- | --- |
| `packages/packages` (24 operations: list and get packages and their versions, delete and restore them, each for an organisation, a user and the caller) | in | the domain, for `container` and `npm` packages. An App is refused them all, and that refusal is recorded too |
| the three `docker/conflicts` lists | later | what the legacy `docker.pkg.github.com` couldn't migrate to the container registry that replaced it |

GraphQL: nothing in. `Package` and the types around it, the `packages` fields of `Organization`, `User` and `Repository`, and `deletePackageVersion` are later, because GitHub's GraphQL packages API [doesn't serve](packages.md#later) registries with granular permissions, as both of these have.

### Registry protocols

| Protocol | Status | Why |
| --- | --- | --- |
| The [container registry](packages.md#the-container-registry): signing in, pulls, pushes, tags | in | how a consumer publishes and installs an image; REST can do neither |
| The [npm registry](packages.md#the-npm-registry): packuments, tarballs, publishes, dist-tags | in | the same, for npm |
| Maven, Gradle, NuGet, RubyGems, the legacy Docker registry | [later](packages.md#later) | other permission models and protocols |

**A registry's requests aren't operations** in GitHub's description, so the block counts them [on lines of their own](fidelity.md#registry-protocols). MET needs each request the design has `in` recorded from `ghcr.io` or `npm.pkg.github.com`, as a viewer who may and one who may not, and the twin answering the same. It says nothing of one thing more that 100% needs:

- The [`registry_package`](packages.md#webhooks) deliveries are recorded, as [milestone 7](#milestone-7-webhooks) asks of any payload.

Until then the protocols are believed. `docker`, `crane` or `npm` working against the twin isn't evidence: it shows that the client accepts the answers, not that GitHub gives them. An anonymous probe of a public package is evidence only of what such a caller sees.

## Milestone 9: Actions

The model is [GitHub Actions](actions.md), whose cards are [listed](../tasks/backlog/actions-cards.md).

| Group | Status | Why |
| --- | --- | --- |
| `actions/workflows`, `workflow-runs`, `workflow-jobs` (23 of 30 operations) | in | runs, their jobs, attempts and logs, and what starts, stops and repeats them |
| billable time (2 operations) | out | GitHub is closing it down |
| approvals, pending deployments, custom gates, approving a fork's run (5) | later | environments are [a design of their own](actions.md#later) |
| `actions/artifacts` (5) | in | [what a run's jobs leave](actions.md#artifacts), such as test reports |
| the default workflow permissions, of a repository and an organisation (4) | in | what [a job's token](actions.md#job-tokens) may do where the workflow doesn't say |
| whether Actions is on, of a repository and by its organisation's policy (8) | in | [no workflow runs where it is off](actions-config.md#whether-actions-is-on) |
| the retention of artifacts and logs, and whose fork pull requests wait for approval (8) | in | [retention](actions-config.md#retention), [approvals](actions-config.md#fork-pull-requests-that-wait-for-approval) |
| `repos/create-dispatch-event` | in | [an event of the caller's own](actions.md#dispatches), which starts workflows |
| concurrency groups (3) | in | [who waits for whom](actions.md#concurrency-over-rest) |
| `actions/variables`, a repository's and an organisation's (15 of 20) | in | [configuration variables](actions-config.md#variables) |
| `actions/secrets`, a repository's and an organisation's (15 of 20) | in | [secrets](actions-config.md#secrets), sealed for a key of the twin's |
| an environment's variables and secrets (10) | later | once environments are built |
| the other settings, runners, caches, OIDC, policies | in no milestone yet | slices after the first, or [last](actions.md#decisions-to-make) |
| `deployments/deployments`, `deployments/statuses`, `deployments/environments`, `deployments/branch-policies` (16) | in | [deployments and environments](domain-deployments.md), a domain of its own that Actions uses: here until it has a milestone |
| `deployments/protection-rules` (5) | later | custom protection rules, an App's |

GraphQL: `Workflow.runs` and its connection, `WorkflowRun.file` and `WorkflowRunFile`; `Deployment`, `DeploymentStatus`, `Environment` and its protection rules, their connections and their six mutations. The other fields of `Workflow` and `WorkflowRun` are milestone 5's.

## Milestone 10: releases

The model is [releases](domain-releases.md).

| Group | Status | Why |
| --- | --- | --- |
| `releases/releases` (8): the list, a release by ID, by tag and as the latest, making, updating and deleting one, and [its generated notes](domain-releases.md#generated-notes) | in | the domain |
| `releases/assets` (5): the upload, the list, one asset, its update and its deletion | in | [a release's files](domain-releases.md#assets), and their downloads |
| the reactions to a release (list, create, delete) | in | [six emoji](domain-releases.md#reactions) |
| the settings of immutable releases | [milestone 1's](#milestone-1-organisations-and-users) `later` | cards after these |

GraphQL: `Release` and `ReleaseAsset` with their connections, and `Repository.release`, `releases` and `latestRelease`. It has no mutation for a release. `Release`'s HTML, mentions and reactions, and `ReleaseAsset.url`, aren't served.

## Who each operation is recorded as

Every operation in `rest.txt` carries a profile (the second column). A recording is **one exchange per viewer in the profile**, and each repository-scoped operation is also asked of a public and a private repository, so the 404 against 403 split is on the record.

| Profile | Operations | Viewers |
| --- | --- | --- |
| `read` | a GET of organisation or repository data | `anon`, owner (`ghtwin-admin`), member with write (`alpha`, `bravo` or `delta`), **read-only member** (`delta`, downgraded for the capture), non-member (`ghtwin-outsider`), outside collaborator (`outsider` on `private-collab`), reader App, writer App. Until `delta` and `outsider` exist (on hold since 2026-12-08), the [persona substitutions](test-org.md#persona-substitutions) stand in |
| `write` | a POST, PUT, PATCH or DELETE | the same viewers: success where permitted, and GitHub's refusal where not; each write is followed by a read that shows its effect, as a permitted and a denied viewer |
| `self` | `/user...` | owner, a member, the non-member, `anon` (401), reader App and writer App (403 or 401 as GitHub gives) |
| `app` | `/app...`, `/installation...` | reader App and writer App by JWT or installation token, `anon`, the owner's PAT (401 or 403) |

`ghtwin-charlie` (flagged) is recorded only for milestone 1's reads of organisations, members, invitations, users and private repositories, the one case where its flag shows (see [test org](test-org.md)). The Free plan limits which viewers exist: no `internal` visibility, no SAML, no enterprise policies ([known gaps](test-org.md#known-gaps-against-enterprise-cloud)).

**Error cases per operation, where GitHub has them:**

| Case | What to record |
| --- | --- |
| 404 | a missing resource, and a private one the viewer can't see (the same answer) |
| 403 | a viewer without permission; the "Resource not accessible by integration" answer for an App; a secondary rate limit |
| 401 | `anon` where a token is needed; an invalid token |
| 422 | a missing required field, a value out of range, a duplicate (`name already exists on this account`), an unknown login, in GitHub's `errors[]` shape |
| 409 | a state conflict (an empty repository, a ref that moved, a merge conflict) |
| 304 and 301 | a conditional read that hasn't changed; a renamed or transferred resource |
| Paging | `per_page` 100 and 101, a page past the end, the `Link` header, a stale cursor (GraphQL) |

GraphQL is checked per type, not per field: one query per in-scope type reading every in-scope field as the owner and as the reader App (`anon` is refused outright), then the viewer-dependent fields (`viewerPermission`, `viewerCanAdminister`, `pendingMembers`, `membersWithRole`, invitations) as each viewer kind. Every mutation is recorded as a permitted and a denied viewer, with one validation error, and a read afterwards. Every query is also asked by node ID (`node`, `nodes`).

**A recording must exist in both API versions.** A script runs once per `X-GitHub-Api-Version`; the second pass of a write script restores what the first changed.

**An operation that can't be recorded** (the Free plan refuses it, it needs a secret, it can't be undone) is moved to `out` in `rest.rules` with the reason, by the capture card that found out, so the number the milestone is held to shrinks in the open, never silently.

## How a milestone is scored

`mise run fidelity` prints, after the per-scenario scores, a block per milestone (example for organisations and users):

    1 Organisations and users: not met
        REST operations   139 in scope: 139 implemented, recorded 139 in 2022-11-28, 139 in 2026-03-10
        GraphQL           489 fields: 489 implemented, 148 recorded; 19 mutations: 19 implemented, 12 recorded
        GraphQL evidence  126 fields and 9 mutations returned non-null data at least once
        requests          1 unsupported or pruned in milestone scenarios
        values            190310 compared: 189270 matched, 8 not implemented, 119 fixable, 913 nothing to fix, 0 unexplained

With scenarios, the last line is `N compared: A matched, B not implemented, C fixable, D nothing to fix, E unexplained`.

A milestone is at **100%** when its block reads **MET**, which means all of:

| Condition | Where it comes from |
| --- | --- |
| Every `in` operation is implemented | The [operations table](../internal/github/optable/optable.go) against `rest.txt` |
| Every `in` field and mutation is implemented | `internal/github/graphql/fields.txt` against `graphql.txt` |
| Every `in` GraphQL field and mutation is selected by a valid recorded operation | [GraphQL coverage](fidelity.md#graphql-selection-coverage); non-null evidence is reported separately |
| No request in the milestone's scenarios needs pruning or gets an unsupported answer | the original requests, before any partial credit for reduced queries |
| Every `in` request of a registry's protocol is recorded as a viewer who may and one who may not (milestone 8) | [the protocols' lines](fidelity.md#registry-protocols) |
| Every `in` operation has a recorded call in **both** API versions | the recordings' requests, matched to operations by method and path template |
| Every scenario belonging to the milestone (its `Milestone` in `Scenarios()`) replays with no unexplained divergence, no value the twin calls not implemented, and no divergence under a cause the twin could fix | the replay |

What 100% allows: divergences under a cause in `nothingToFix` (`internal/fidelity/milestones.go`): GitHub's own nondeterminism (rate-limit counters, the few weak or strong ETags no rule fits, the `Go drops Content-Type from a 304` limit, the `mergeable` window, orders that follow no rule, repeated `X-OAuth-Client-Id`) the flagged account, and GitHub's world beyond the test org (the histories of GitHub's first users; topics only repositories outside it have). These still count against the value score, so a milestone's percentage is below 100.0 and "MET" is the verdict. Every other declared cause, and every "not implemented", is work.

Two limits to know. GraphQL selection does not guarantee execution: see the separate non-null evidence counts. Recordings of milestone 0 scenarios count towards operation coverage, but their values are not scored under a milestone until a capture card gives its scenarios a `Milestone`.

## Consequences for the capture cards

- **Prefer small, resumable batches.** Read existing fixtures first, without writes or new personas. Use the gap reports to plan follow-up captures for unobserved states, versions and viewers. Keep setup writes separate, and stop on account restrictions or throttling. `mise run fidelity` shows afterwards which in-scope operations still have no recorded call.
- Each capture card sets `Milestone` on its scenarios in `Scenarios()`, so their values are scored under it.
- Plan probes (milestone 1's organization roles) are recorded once as the owner; the card decides from the answer whether they stay in.
