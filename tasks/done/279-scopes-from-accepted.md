# 279: Derive REST's default scope check from the operations table

Depends on: 275

Each REST write checks its classic token's scopes by hand (`x.requireScope(answer, "repo", "public_repo")` in `createRepo`, `"delete_repo"` in `ReposDelete`, `admin:org` in the block writes), and the operations table (`internal/github/optable`) separately lists what GitHub's `X-Accepted-OAuth-Scopes` says each operation accepts. The two can drift: a card adds a write's row and forgets the check, or checks a scope the header doesn't name.

Where the header is the whole rule (most writes: any one of the accepted scopes, implications included, `orgdomain.Grants`), the handler shouldn't need to say it. `writeGate` (or the router, before the handler) could check the operation's accepted scopes from the table, answering with a per-operation default (404 for most, 403 where GitHub gives one), and a handler would call `requireScope` only for what the header doesn't capture (`public_repo` only for a public repository; `delete_repo` beside admin). A test would then pin, per write, that the check and the header agree. Needs care for the operations whose header differs on a 404 (the third column), and for reads, which today check no scope beyond what GitHub's 404s show.

## Done when

- [ ] Measured first: how many writes' hand-written checks say only what the table's accepted scopes say, and any where the two disagree today (each a finding for the Outcome, not silently changed).
- [ ] Those writes are checked from the table; a handler names a scope only for what the header doesn't capture.
- [ ] A test pins, per write, that the check and the header agree.
- [ ] No answer changes: every existing scope test passes untouched.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

A write for which the header is the whole rule now checks its row's scopes: `x.requireAccepted(answer)` (`write.go`) is `requireScope` with what the operations table says the operation accepts (`optable.Scopes.Accepted`, the header's value, never a 404's). No answer changed: every existing scope test passes untouched.

**Measured first**, by reading the source for what each write's handler reaches, and by logging every `requireScope` call (operation and scopes) through the package's tests, which agreed with the reading for every operation it saw:

- 177 REST writes. 91 checked a scope by hand; 86 checked none.
- Of the 91, 39 said exactly what their row accepts (the same tokens pass, implications included).
- 33 check `repo` (or `public_repo` on a public repository, or a subscription's scopes) where the header names nothing (`""`, or no header for `activity/delete-repo-subscription`).
- 3 repository creates narrow the header by visibility (`public_repo` only for a public one), which the header can't say.
- 16 disagree with a header that names scopes (below).
- Of the 86 that check nothing, 9 have a header that names scopes (below), 12 are the packages writes, which check their own way (`pkgproj.Allows`: every scope the header names, not any one), and the rest have an empty header or none.

**Disagreements.** Each is kept as it answered, listed by name and reason in `TestScopeChecksAgreeWithTheTable`, and in [scope-check-disagreements](../backlog/scope-check-disagreements.md). The headers are captured (their rows' comments say where). No capture settles any of the twin's checks: I searched every recording for a write whose token one side accepts and the other refuses. The only such calls are alpha's (`repo`, `write:org`, no `admin:org`) on the organisation's writes, and each of those refusals is explained by her role (a member, not an owner), whichever is right about her token. Every persona's token has `repo`.

| Writes | Header | The twin's check |
| --- | --- | --- |
| `orgs/update`, `orgs/block-user`, `orgs/unblock-user` | `admin:org, repo` | `admin:org` |
| `orgs/set-public-membership-for-authenticated-user`, `orgs/remove-public-membership-for-authenticated-user` | `admin:org, repo, user, write:org` | `write:org` |
| `orgs/remove-outside-collaborator`, `orgs/convert-member-to-outside-collaborator` | `admin:org, repo` | `write:org` |
| `orgs/create-invitation`, `orgs/cancel-invitation`, `orgs/set-membership-for-user`, `orgs/remove-membership-for-user`, `orgs/remove-member` | `admin:org` | `write:org` |
| `teams/add-or-update-membership-for-user-in-org`, `teams/remove-membership-for-user-in-org`, `teams/remove-repo-in-org` | `admin:org, repo` | `admin:org, read:org, repo, user, write:org` |
| `repos/replace-all-topics` | `repo` | `repo`, and `public_repo` on a public repository |
| `git/create-ref`, `git/update-ref`, `git/delete-ref`, `issues/add-blocked-by-dependency` | `repo` | none |
| `issues/lock`, `issues/unlock`, `pulls/submit-review`, `pulls/delete-pending-review` | `public_repo, repo` | none |
| `orgs/update-membership-for-authenticated-user` | `admin:org, repo, user, write:org` | none |

The team memberships' comment says they are "believed" to be the repository permission's five; the table's later capture (org-writes teams) says `admin:org, repo`, "unlike the permission". That one looks like the handler being out of date, but the refusal itself was never recorded, so it is left.

**Derived: 38 writes.** The commit status, the invitee's accept and decline, the viewer's blocks, the team create, edit, delete and repository permission, the star, unstar and subscription set, the follows, the four profile writes, the four key writes, a repository's seven webhook writes, an organisation's six, and the three issue type writes. Their scope lists and constants are gone from the handlers.

**By hand still: 53 writes**, each listed with its reason: the 33 and the 3 above, the 16 disagreements that check something, and `repos/delete` (it agrees with its row, but is checked beside admin with admin's 403, and still asked on a private repository, whose header names nothing).

**Not in `writeGate`.** The check stays where each handler had it, with the handler's answer, because the order differs by write and shows: most come after the 404 for what the viewer can't see and after the role's answer (a 403 for the team and membership writes), some before the lookup (a star, a follow, a status). A check before the handler would have moved refusals. So the mechanism is one call that takes its scopes from the table; a helper shared by several operations takes the check as a `scopeCheck` (`x.requireAccepted` for a write, `x.scoped(...)` for a read or an exception).

**The pinning test** (`scope_table_test.go`) reads the package's source: a write that reaches `requireAccepted` checks its row and must have a row that names scopes; one that reaches a `requireScope` must be listed in `writesScopedByHand` with its reason; one that reaches neither must have a row that names nothing, or be listed in `writesWithoutScopeCheck`. A stale entry fails, and so does a read that takes its check from the table. It also refuses a row naming something that isn't one of GitHub's scopes. Before deriving anything I checked the same classification against the code as it was (the logged calls above); the committed test is the one that holds after. `TestRequireAccepted` covers the check itself, and a row that names no scope is a twin error (`errNoAcceptedScopes`), never a guess.

**Left alone.** Reads: none takes its check from the table. Where a helper serves both (`userBlocker`, `orgWebhooks`, `readsWebhooks`, `issueTypeOrg`), the reads pass the scopes they named before. `pulls/update` and `issues/update` check no scope today and have an empty header; card 283 is refactoring them, so they are untouched. `administers` lost its installation half to `covers`, which a repository's webhooks call directly, so the test doesn't see those writes reaching the protection operations' by-hand check (an App's token was never asked for a scope there).

GraphQL has its own list of scopes per mutation (`graphql/scopes.go`, `fieldScopes`), some copied from these rows; not this card's, and the same drift is possible there.

Doc: [event-log](../../docs/event-log.md#writes), the write helpers' table.

The agreement suite: nothing it selects, samples or skips changes. No text a mutant names was touched.
