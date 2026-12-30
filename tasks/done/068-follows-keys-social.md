# 068: Follows, keys and social accounts: reads

Depends on: 067

Needs test org: to confirm non-empty answers. Every persona follows no one and has no keys or social accounts, so the recordings show only empty lists and 404s; `org-writes.sh` follows, and a capture that adds a key and a social account (card 080) confirms the shapes.

## Goal

The 14 REST reads of followers, SSH and signing keys and social accounts are served from events, with the GraphQL connections that show the same data, so that card 079 and 080's writes have something to change.

## Context

- Recorded in `org-users`, both versions, every persona: `users/list-followers-for-authenticated-user`, `list-followed-by-authenticated-user`, `check-person-is-followed-by-authenticated`, `list-followers-for-user`, `list-following-for-user`, `check-following-for-user`, `list-public-ssh-keys-for-authenticated-user`, `get-public-ssh-key-for-authenticated-user`, `list-public-keys-for-user`, `list-social-accounts-for-authenticated-user`, `list-social-accounts-for-user`, `list-ssh-signing-keys-for-authenticated-user`, `get-ssh-signing-key-for-authenticated-user`, `list-ssh-signing-keys-for-user`.
- The lab's answers are empty lists, 404s for checks and for a key ID that doesn't exist (card 063 keeps `/user/keys/1` an ID). Shapes for non-empty answers come from the description and docs: believed.
- No event exists for any of these yet ([event log](../../docs/writes.md#adding-an-event-type), [not yet in the log](../../docs/writes.md#not-yet-in-the-log)).

## In scope

- Events, each recording its actor and checked when loaded: `user_followed` and `user_unfollowed` (a user follows a user; an organisation can be followed too, for GraphQL's `followOrganization`), `ssh_key_added` and `ssh_key_removed` (authentication or signing, with title, key and `read_only` as the docs give), `social_account_added` and `social_account_removed` (the URL, with the provider derived as GitHub does, believed from the docs). The story builder gets methods for them, and the base world uses them so the agreement suite compares non-empty lists.
- The 14 REST reads, with `followers` and `following` counts on users derived from the events (today constants), and a key's fingerprint derived from its key, never stored.
- GraphQL: `User.followers`, `User.following`, `FollowerConnection`, `FollowingConnection`, `User.isFollowingViewer`, `viewerIsFollowing`, `viewerCanFollow`, `Organization.viewerIsFollowing`, `User.publicKeys`, `PublicKey*`, `User.socialAccounts`, `SocialAccount*`. Into `fields.txt` and the agreement suite.
- [Domain model](../../docs/domain.md#actor) and a new doc section for these entities.

## Out of scope

- The writes (follow, unfollow, add and delete a key or social account: cards 079 and 080). GPG keys (later, with signed commits).

## Done when

- [ ] The 14 operations are implemented in both versions and match `org-users`.
- [ ] The events exist, and the base world has follows, keys and social accounts that both APIs agree on.
- [ ] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-08, offline from `captures/` and the specs. An interrupted agent's WIP (on 067) was reviewed, rebased onto main (066, 070, 072, 075, 078 and the review fixes) and finished. The test org wasn't reachable, so every non-empty answer is believed (listed below). `RecordingVersion` is unchanged (7).

- **Events** (`orgdomain/events_social.go`, with `social.go` for providers and `sshkey.go` for keys). Each records its actor, who must be the user, and is checked on load:
  - `user_followed` and `user_unfollowed` `{login, target}`: the target is a user or an organisation (GraphQL's `followOrganization`), never the follower. Following twice is `ErrExists`; unfollowing whom one doesn't follow is `ErrReference`.
  - `ssh_key_added` `{login, use, title, key, read_only}` and `ssh_key_removed` `{login, id}`: `use` is `authentication` or `signing`, `read_only` only for authentication, a title is required. The key must parse as OpenSSH's one line, of a type GitHub accepts (RSA, ECDSA, Ed25519 and the security-key forms; DSA refused), with a blob that names its type. The comment is dropped. A key in use for the same use on any account is `ErrExists`. The key's ID is the event's. Its fingerprint (`SHA256:`, as `ssh-keygen -l -E sha256`) is derived, never stored.
  - `social_account_added` and `social_account_removed` `{login, url}`: an http(s) URL. The provider is derived from the host (`x.com` and `twitter.com` are twitter, `bsky.app` bluesky, and so on through GraphQL's `SocialAccountProvider`, ignoring `www.` and `m.`), a `/@name` path elsewhere is mastodon, else generic. `hometown` is never derived. At most four per profile (GitHub's docs).
  - The story builder gets `World.Existing(login)` with `Follow`, `Unfollow`, `SSHKey`, `RemoveSSHKey`, `SocialAccount` and `RemoveSocialAccount` (`story/user_social.go`).
- **Blocks (card 078, merged).** Either kind of block ends the blocked user's follow of the blocker, in the domain (`unfollowBlocker`) and in the projection (one line in `apply_block.go`). `user_followed` then refuses with `ErrInvalid` and `ErrBlocked`. `User.viewerCanFollow` is false for a viewer the user has blocked. The blocker's own follow stays. All of this is believed, from GitHub's docs on blocking a user. The organisation's case is inferred. Pinned by `TestBlockEndsFollows`, `TestBlockEndsFollowInProjection` and `TestBlockedViewerCannotFollow`. [domain: blocks](../../docs/domain.md#blocks) says so.
- **Projection.** `follows`, `ssh_keys` and `social_accounts` (`schema_social.go`, `apply_social.go`), joined to 066's schema split. The Reader gains `Followers`, `Following` (users only), `Follows`, `FollowCounts`, `SSHKeys`, `SSHKeyByID` and `SocialAccounts` (`read_social.go`), with every list in the order the items were added. Follows and keys bump nothing. A social account bumps the user, as part of the profile (believed; `bump_social.go`).
- **REST, the 14 reads, both versions** (`service_social.go`). See [REST organisation: follows, keys and social accounts](../../docs/rest-organisation.md#follows-keys-and-social-accounts).
  - Users' and organisations' `followers` and `following` are counted, no longer constants. That includes team-organization's on the team routes (`teamOrg` takes the counts since the rebase onto 070).
  - The viewer's key reads need `read:public_key` and `read:ssh_signing_key` (or `write:`/`admin:`). Without the scope they answer a 404, as captured. `accepted_scopes.txt` has all 14.
- **GraphQL** (`resolver_social.go`). The card's fields are in `fields.txt`: `User.followers`, `following`, `isFollowingViewer`, `viewerIsFollowing`, `viewerCanFollow`, `publicKeys`, `socialAccounts`, `Organization.viewerIsFollowing`, and the `Follower`/`Following`/`PublicKey`/`SocialAccount` connections, edges and nodes.
  - `PublicKey`'s `isReadOnly`, `createdAt` and `updatedAt` are for its owner only, and `accessedAt` is null. Its node ID is `PK_` (believed), and `node(id:)` finds it.
  - `SocialAccount.displayName` is believed from GitHub's profile pages.
  - Signing keys have no GraphQL type.
- **Base world** (`world/base_social.go`, told last after 070's teams, so the seeds shifted): follows among alice, bob, erin, frank, owen, mia and dana (and dana follows `acme`), keys for alice (including a signing key), bob and frank, and social accounts for alice, bob and frank. See [base world](../../docs/base-world.md).
- **Agreement.** Eleven entities (`social_entities.go`) on a new `social` shard (eleven packages, ten shards):
  - the four follow lists, the follow check, the viewer's and the user's follow flags, the organisation follow flag, the user's public keys, and both social account lists;
  - `userCols` gains the counts;
  - one declared difference, `missingIsNoFollow`;
  - one change step (follows, a key and social accounts changing);
  - `restUnmatched` names the five key reads no base-world token can make (no key scope) or GraphQL lacks (signing keys), each tested in `rest/social_test.go`.

  This changes what the suite selects (new entities, shard and change step). Mutants: run by the orchestrator after merge.

- **Rebase.** Hand-merged: `state.go`, `module.go`, `bump.go` (`socialBumpRules` beside 070's `teamBumpRules`), `schema.go`, `registry.go` (`slices.Concat`), `shards.go`, `gqlgen.yml`, `fields.txt`, `constants.go`, `coverage_test.go`, `bump_test.go`, `orgproj_test.go`'s story, `base.go`, `rep_account.go` (`orgFull` takes the counts) and the three docs. Every list was unioned in file order. The generated files and seeds were main's, regenerated with `mise run -f gen`. The recordings didn't change. The WIP had also left a missing `strconv` import in the agreement entities.
- **Docs.** [Domain](../../docs/domain.md), [event log](../../docs/writes.md), [projection](../../docs/state.md), [REST organisation](../../docs/rest-organisation.md), [GraphQL organisation](../../docs/graphql-organisation.md), [API agreement](../../docs/api-agreement.md), [base world](../../docs/base-world.md) and [raw captures](../../docs/raw-captures.md). The constants rows for `followers` and `following` are gone.
- **Believed, not captured.** Each would be confirmed on a machine with the test org:
  - every non-empty body and its order: follow lists, keys (`verified`, `read_only`, `last_used`), signing keys and social accounts. `org-writes.sh`'s follow pass (card 079) and card 080's capture of a key and a social account confirm them;
  - the counts after a follow, an organisation's `followers`, and `following` leaving out organisations;
  - the provider rule and `displayName`, `PublicKey`'s owner-only fields and its `PK_` node ID;
  - the 4-account limit, the duplicate-key rule across accounts, and that a social account bumps `updated_at`;
  - `GET /user/ssh_signing_keys/{id}` with the scope;
  - the block interplay above, as `org-writes.sh`'s `block_pass` with a follow before it.
- **Fidelity, milestone 1:**
  - before (main after 078): REST 68 of 139 implemented, GraphQL 231 of 501 fields, 1 of 19 mutations; values 145,842 of 156,500 matched, 9,559 not implemented, 396 fixable, 703 nothing to fix, 0 unexplained;
  - after: REST 82 of 139 implemented, recorded 93 (`2022-11-28`) and 84 (`2026-03-10`); GraphQL 269 of 501 fields, 1 of 19 mutations; values 146,786 of 156,300 matched, 8,415 not implemented, 396 fixable, 703 nothing to fix, 0 unexplained;
  - `org-users` went from 93.2% to 93.9%, and the total over every scenario from 76.5% to 76.7%;
  - not MET;
  - mojombo's follower counts stay under `causeFirstUsers`.
- **Checks.** `mise run check` found two `funlen` issues, now fixed (`followLists` and `socialSteps` split out). After that, `mise run verify` passes every step: gen, fmt, `go mod tidy`, golangci-lint (0 issues), oxfmt and the full `go test ./...`. `mise run fidelity` exits 0 with the numbers above.

For later cards:

- **071** (search): `Reader.FollowCounts` gives the `followers:` qualifier and the `followers` sort.
- **079** (follow writes): the events and their refusals exist. GitHub's follow is idempotent, so the handler should read `Reader.Follows` first: already following answers 204 with nothing appended (the domain's `ErrExists`), and an unfollow of someone not followed answers 204 (`ErrReference`). Self is `ErrInvalid`, and a block is `ErrBlocked` (believed 404 or 403: record it). `followOrganization` is `UserFollowed` with an organisation as the target.
- **080** (key and social writes): `SSHKeyAdded` requires a title, though GitHub's API takes none (decide what GitHub shows). It refuses a key in use (`ErrExists`, believed 422 "key is already in use"), a malformed key or DSA (`ErrInvalid`), and a fifth social account. `SocialAccountRemoved` matches the URL case-insensitively.
- **083**: card 068 leaves nothing of its own. `viewerCanFollow` already reads blocks.
