# REST scope checks that disagree with `X-Accepted-OAuth-Scopes`

Needs test org: classic tokens with fewer scopes than the personas' (as [token-scopes](token-scopes.md)).

Card 279 measured every REST write's scope check against its row's `X-Accepted-OAuth-Scopes` in the operations table. Where the two said the same, the check now reads the row (`requireAccepted`). Where they differ, the card kept each write's answer as it was and listed it in `TestScopeChecksAgreeWithTheTable` (`internal/github/rest/scope_table_test.go`). Nothing recorded settles any of them: the headers are captured, but every persona's token has `repo`, and every refusal recorded is explained by the viewer's role, not their token. All the twin's scope refusals are believed.

**The header names scopes the twin doesn't take** (a token with only that scope is refused by the twin, where the header says GitHub accepts it):

- `orgs/update`, `orgs/block-user`, `orgs/unblock-user`: header `admin:org, repo`, twin `admin:org` alone.
- `orgs/set-public-membership-for-authenticated-user` and its removal: header `admin:org, repo, user, write:org`, twin `write:org` alone.
- `orgs/remove-outside-collaborator`, `orgs/convert-member-to-outside-collaborator`: header `admin:org, repo`, twin `write:org` (so not `repo`, and see below).

**The twin takes scopes the header doesn't name:**

- `orgs/create-invitation`, `orgs/cancel-invitation`, `orgs/set-membership-for-user`, `orgs/remove-membership-for-user`, `orgs/remove-member`: header `admin:org`, twin `write:org`. The two outside collaborator writes above take `write:org` too.
- `teams/add-or-update-membership-for-user-in-org`, `teams/remove-membership-for-user-in-org`, `teams/remove-repo-in-org`: header `admin:org, repo` (captured, org-writes teams: "unlike the permission"), twin the repository permission's five (`admin:org, read:org, repo, user, write:org`). The handler's comment predates that capture.
- `repos/replace-all-topics`: header `repo`, twin `public_repo` too on a public repository.

**The header names scopes and the twin checks none:** `git/create-ref`, `git/update-ref`, `git/delete-ref` (`repo`), `issues/lock`, `issues/unlock`, `pulls/submit-review`, `pulls/delete-pending-review` (`public_repo, repo`), `issues/add-blocked-by-dependency` (`repo`), `orgs/update-membership-for-authenticated-user` (`admin:org, repo, user, write:org`).

**The header names nothing and the twin asks for `repo`** (or `public_repo` on a public repository): the branch protection and ruleset writes, `repos/update`, `repos/rename-branch`, `repos/create-fork`, the check suite rerequests and preferences. `activity/delete-repo-subscription` sends no header at all and the twin asks for `notifications` or `repo`. These may be right: an empty header may mean "any token that can see it", or only that GitHub doesn't say. Most writes with an empty header check nothing.

What would settle them: one token per case that has the scope one side accepts and the other refuses, sent by a viewer whose role allows the write (an owner's token with `repo` but not `admin:org` on `PATCH /orgs/{org}`; an owner's with `write:org` but not `admin:org` on an invitation; an admin's with `public_repo` alone on a public repository's topics, a ref and a lock). Then make each check its row's (`requireAccepted`), or record why the header isn't the rule. The packages writes check every scope the header names, not any one (`pkgproj.Allows`): the same tokens would show which reading of the header is GitHub's.
