# GitHub test org

> What exists in the `ghtwin-lab` test org, how to authenticate as each actor, and what we learned setting it up. **In progress**: see [Status](#status).

The org exists to record fidelity tests against real GitHub. It was set up by hand, following [the setup handover](test-org-setup.md). This doc records what was actually done, including where it differs from the plan.

## Status

| Step | State |
| --- | --- |
| 0. 1Password vault, Firefox containers | Done 2026-11-28 |
| 1. Persona accounts | `ghtwin-admin`, `ghtwin-alpha` and `ghtwin-bravo` done 2026-11-28. `ghtwin-charlie` signed up 2026-11-28 but is flagged (see below). `ghtwin-outsider` will not be created: no new accounts can be made (see [Persona substitutions](#persona-substitutions)) |
| 2. Org, settings, repos | Done 2026-11-28; `alpha` and `bravo` are members with write (not on `private-collab`); `charlie` invited, but can't accept while flagged; it stays a pending invitee unless the invite is withdrawn |
| 3. GitHub App (reader) | Done 2026-11-28 |
| 4. Persona gh logins | `ghtwin-admin`, `ghtwin-alpha`, `ghtwin-bravo` done 2026-11-28; the rest after their signups |
| License | MIT, added 2026-11-28 |

## Persona substitutions

No new GitHub accounts can be created (decided 2026-11-29; a plan on 2026-12-03 to make `ghtwin-delta` and `ghtwin-outsider` was put on hold indefinitely on 2026-12-08, after another new account was flagged: [new-personas](../tasks/backlog/new-personas.md)), so the personas are `admin`, `alpha`, `bravo` and the flagged `charlie`. As of 2026-12-22 the flagged admin account also blocks creating and installing `ghtwin-app-writer`. Use synthetic installations for [App writer work](../tasks/milestones.md); defer live captures until access is restored. What stands in for what:

- **Authenticated non-member:** `charlie`, which never joined and whose token works. A flagged account may not be representative, so mark recordings from it as such. While its org invite is pending it is the pending-invitee case; withdrawing the invite makes it a clean non-member. Record the pending case first, then withdraw.
- **Outside collaborator:** try adding `charlie` as a collaborator on `private-collab` (the flag may block accepting). Fallback: temporarily remove `bravo` from the org, add it as a collaborator, record, then re-invite it and restore write.
- **Read-only member:** temporarily downgrade `alpha` on one repo.
- **PR actors:** `alpha` authors, `bravo` and `admin` review, and `ghtwin-app-writer` is the planned bot (unavailable).

## Org

`ghtwin-lab` (id 362307611), Free plan, created by `ghtwin-admin`.

| Setting | Value |
| --- | --- |
| Owners | `ghtwin-admin` only. No second owner, so its recovery codes are the only way back in |
| 2FA | Required for members |
| Base permission | Read; write is given per repo, as a direct collaborator with `push` (`PUT repos/<repo>/collaborators/<login>` from the admin token) |
| Repo creation by members | Off |
| Advanced Security | No configuration applied, none set as default |
| Secret scanning, push protection | Off on every repo |
| Dependabot alerts | Off on every repo. GitHub turned them on by default for the public repos; they were turned off through the API |
| Dependabot security updates | Off |
| Actions | **On** for all repos, with no workflows, so Actions support can be added to the twin later. Workflow token read-only; Actions can't approve PRs; allowed actions: all |
| GitHub CLI (OAuth app) | Not blocked: a plain member (`ghtwin-alpha`) can read `private-sandbox` through gh |

Membership is private by default, so `orgs/ghtwin-lab/public_members` is empty.

## Repos

All created by `ghtwin-admin` with a README (an initial commit on `main`), no license and no `.gitignore`.

| Repo              | Visibility | Use                                                          |
| ----------------- | ---------- | ------------------------------------------------------------ |
| `sandbox-a`       | public     | PR scenarios                                                 |
| `sandbox-b`       | public     | PR scenarios; a second repo for cross-repo cases             |
| `private-sandbox` | private    | 404 vs 403 checks                                            |
| `private-collab`  | private    | Outside collaborator cases; members have only base read here |

The [capture scripts](raw-captures.md) open PRs in `sandbox-a` and `sandbox-b` and close or merge them, delete their branches, and remove the temporary labels, milestones and branch protection they add. On 2026-11-29 they left `sandbox-a` #1 (squash-merged, so `main` has a `capture/` file) and #2 to #5, and `sandbox-b` #1, all closed.

Free-plan limits on private repos (branch protection, rulesets, required reviewers, draft PRs) mean those scenarios run in the public repos.

## Actors

| Login | Role | In the org | gh config |
| --- | --- | --- | --- |
| `ghtwin-admin` | Owns the org and App, approves OAuth apps. Not a scenario actor | Owner | `~/.config/gh-ghtwin/admin` |
| `ghtwin-alpha` | Usually the PR author | Member (write) | `~/.config/gh-ghtwin/alpha` |
| `ghtwin-bravo` | Usually a reviewer | Member (write) | `~/.config/gh-ghtwin/bravo` |
| `ghtwin-charlie` | Flagged: stands in as the authenticated non-member (token and `/user` work) | Pending invite; can't accept. Appeal optional | `~/.config/gh-ghtwin/charlie` |
| `ghtwin-outsider` | Never created: no new accounts can be made | n/a | none |
| `ghtwin-app-reader[bot]` | The read-only App | Installed | none: tokens are minted from the key |

Each persona account has:

- a plus-address on Jack's personal email
- private email on (commits use `<id>+<login>@users.noreply.github.com`)
- TOTP 2FA
- the bio "Test account for ghtwin-lab. Automation only, not a person."

User ids: `ghtwin-admin` 362305765, `ghtwin-alpha` 362317378, `ghtwin-bravo` 362329097, `ghtwin-charlie` 362330955.

## GitHub App: `ghtwin-app-reader`

Owned by `ghtwin-lab` and installable only on it, with the webhook off, no callback URL and no client secret.

|  |  |
| --- | --- |
| App ID | 5965400 |
| Client ID | `Iv23liUPkZscxJs1XdUs` |
| Slug | `ghtwin-app-reader` |
| Installation ID | 186796857 (all repos) |
| Permissions | Read on every repository and organisation permission that offers it (84 on the installation, 2026-11-28; 126 at the App level, including the account and enterprise ones). Nothing is write |
| Private key fingerprint | `SHA256:sLfZQ7ZVE0ofVhnmcRBRw1jozWURGWjY5IrEmxKFPYU=` |

The App started with four repository permissions (contents, issues, metadata, pull requests). On 2026-11-28 it was widened to read on everything, to keep things simple: one App can read every domain the twin models. The account and enterprise permissions are also set to read at the App level. Installation tokens don't get them, so they don't affect recordings.

**The trade-off:** recordings made with this App show what a fully permitted reader gets. They don't show the 403 "Resource not accessible by integration", or the GraphQL errors and partial data, that a consumer's narrower App gets. They may also include fields that only appear with extra permissions, such as `security_and_analysis` with Administration: read. A minimal App for the "no permission" cases is in the [App auth backlog card](../tasks/backlog/github-app-auth.md). Each recording records the App and permission set it was made with.

[`scripts/github-app-check.sh`](../scripts/github-app-check.sh) checks the App end to end. It reads the key from 1Password, shows the App and its installations, mints an installation token, lists the repos it sees, and revokes the token. It prints no secrets. The installation's current permission list comes from `GET /app/installations` with an App JWT. When you change the App's permissions, an org owner has to accept the request on the installation; until then, tokens keep the old set.

A second App with write access, `ghtwin-app-writer`, is planned for bot actors. It's kept separate so that the reader can't change anything. Its planned repository permissions are:

- Contents, Issues, Pull requests and Checks: read and write
- Metadata: read

Those cover bot commits and branches, comments, labels, reactions, reviews and check runs (which only Apps can create). It gets nothing else until a scenario needs it. It's set up like the reader: webhook off, installable only on this account, no client secret, installed on all repos. See [card 046](../tasks/ready/046-test-org-personas.md).

## Credentials

Everything lives in the 1Password vault `ghtwin` (in Jack's personal account), tagged `ghtwin`.

| Item | Kind | Fields | Attachment |
| --- | --- | --- | --- |
| `ghtwin-<persona>` (one per persona) | Login | `username`, `password`, `email`, `one-time password` | `github-recovery-codes.txt` |
| `ghtwin-app-reader` | API Credential | `app-id`, `client-id`, `slug`, `installation-id` | `private-key.pem` |

The App key's reference is `op://ghtwin/ghtwin-app-reader/private-key.pem`. `op` works from inside the agent sandbox through the 1Password desktop app integration.

Persona OAuth tokens come from `gh auth login` and are stored in the macOS keychain, not in 1Password. To log in on another machine, use the password and TOTP from 1Password. Scopes:

- `ghtwin-admin`: `admin:org`, `delete_repo`, `gist`, `repo`
- the other personas: gh's defaults, `gist`, `read:org` and `repo`

Each persona has a Firefox Multi-Account Container named after its login, so all of them stay logged in alongside Jack's own account. The containers were added by editing `containers.json` in the Firefox profile while Firefox was closed (Firefox rewrites the file when it quits).

The login command, run in a separate terminal and approved in the persona's Firefox container:

```sh
GH_CONFIG_DIR=~/.config/gh-ghtwin/<persona> GH_BROWSER=true \
  gh auth login --hostname github.com --web --git-protocol ssh --skip-ssh-key
```

The App's installation tokens are minted from the key when needed and last an hour. The capture library mints them itself and revokes them at exit ([raw captures](raw-captures.md#running)); modelling App auth in the twin is card [081](../tasks/done/081-apps.md).

## Things we learned

These were observed during setup. They aren't recordings yet, so they count as "believed", not "known".

- **gh's keychain entries are shared across config dirs.** gh stores each token under `gh:github.com` with the username as the account, and also writes the active token to a shared fallback entry with an empty account. Every `gh auth login` overwrites that fallback, whichever `GH_CONFIG_DIR` it runs in. gh reads the per-user entry first, so Jack's own `gh` keeps working, but anything that reads the fallback entry directly gets the last persona's token. Logging out of the last account in any config dir deletes the fallback.
- **An App installable only on its owner** returns 404 from `GET /apps/<slug>` to other users. Use a JWT and `GET /app` instead.
- **App JWTs need `Authorization: Bearer`.** Passing one as `GH_TOKEN` to `gh api` fails with 401 "A JSON web token could not be decoded".
- **`op` reads a dot in an assignment field name as a section separator**, so `private-key.pem[file]=…` creates a file called `pem`. Escape it: `private-key\.pem[file]=…`.
- **Installation tokens:** core rate limit 5000 an hour, and responses carry `X-Accepted-GitHub-Permissions`.
- **The private repo returns 404 to non-members**, as documented.
- **Pending org invitations** (bravo, 2026-11-28, seen as admin):
  - `memberships/{user}` shows `state: pending`, `role: member`.
  - `orgs/{org}/invitations` calls the same role `direct_member`.
  - Pending users aren't in `orgs/{org}/members`, and `orgs/{org}/members/{user}` returns 404 for them, to an owner and to a member.
  - GraphQL lists them in `pendingMembers`, not in `membersWithRole`.
- **`ghtwin-charlie` is flagged**, so its profile is hidden (2026-11-28). Charlie was created at 12:52Z, seven minutes after bravo and the fourth signup that day.
  - `users/ghtwin-charlie` returns 404 to everyone, including charlie's own token, and so does the logged-out web profile. User search doesn't find it.
  - `/user`, the gh login and sending the org invite all work, and no banner appears on charlie's own profile page.
  - The flag is only stated on the invitation page (`github.com/orgs/ghtwin-lab/invitation`, as charlie, 2026-11-29): "You cannot accept this invitation because your account has been flagged. If you believe this is a mistake, please contact support." The invite stays pending.
  - Still hidden on 2026-11-29, about 24 hours later: same 404s, and the invite still pending.
  - The next step is to appeal to GitHub Support from charlie's account.
  - Lesson: leave hours between signups, not minutes.
- **`ghtwin-admin`, the org's owner, was flagged on 2026-12-13**, found by `search.sh` at 18:07Z (`captures/20261213T180723Z-search`).
  - Every repository search as admin is a 422 "User flagged as spammy.", the answer charlie's searches get.
  - User search as alpha no longer finds admin: `ghtwin type:user` finds alpha and bravo only.
  - An anonymous `GET /users/ghtwin-admin` is a 404.
  - Admin's older content is hidden too: on 2026-12-16 alpha's GraphQL read of `sandbox-a` #10 (`pr-metadata`) showed 2 reviews, both bravo's, where alpha saw 4 on 2026-12-02. Admin's two single-comment reviews and their comments, from `review-extras`, are gone from both the list and `totalCount`.
  - The likely trigger is that day's traffic as admin: several repository creations and deletions (the content-creation limit refused some), on top of invitation changes, in the `org-writes` pieces.
  - Until the flag is lifted, nothing more runs as admin. That blocks `restore-org.sh`, the `org-lifecycle.sh` recapture and card 051's pushes, and captures from before the flag stay as they are.
  - Lesson: as for signups, spread content creation by an account over days, not hours.
- **A pending invitee is a non-member** (bravo, 2026-11-28, as bravo):
  - `user/memberships/orgs/{org}` returns 200 with `state: pending` and `direct_membership: false`, which becomes `true` on accepting. It also has an `enterprise_teams_providing_indirect_membership` field.
  - `user/orgs` is empty, and GraphQL `viewerIsAMember` is false.
  - `orgs/{org}/members/{self}` returns 404.
  - Only public repos are visible, and the private repo returns 404.
- **`orgs/{org}/invitations` timestamps aren't GitHub's usual format.** `created_at` came back as `2026-11-28T23:49:03.000+11:00`: milliseconds and a local offset, not whole seconds with `Z`. The offset is probably the inviter's or Jack's time zone. Timestamp comparisons can't assume `Z` everywhere.
- **No check suites** on initial commits made in the web UI, with Actions on and no workflows. Whether a git push creates an Actions check suite is still untested.

## Leftovers

**Restored 2026-12-09** (`restore-org.sh`, 02:03Z): alpha is a plain member again and charlie has a new pending invitation (13:05:21+11:00; it expires 2026-12-16). Checked again at 03:16Z, after two stopped runs of `org-writes.sh`: only the four lab repositories, no teams, the description as above. What follows is the history.

**2026-12-03/04, card 049 part 1: the org was not as above until two things were restored.** Capture runs of `scripts/capture/org-writes.sh` spent GitHub's limit of 50 invitation-type changes per organisation per 24 hours (role changes count too), and one died after a role change, so the undo could not run:

- `ghtwin-alpha` is an **owner** (`role: admin`), not a plain member. Restore with `PUT /orgs/ghtwin-lab/memberships/ghtwin-alpha` `{"role":"member"}` as `ghtwin-admin`.
- `ghtwin-charlie` has **no pending invitation** (its invitation was cancelled and the re-invite was refused as "Over invitation rate limit"). Restore with `POST /orgs/ghtwin-lab/invitations` `{"invitee_id": 362330955, "role": "direct_member"}` as `ghtwin-admin`. It is a clean non-member until then, so reads of it recorded in the meantime (none: `org-users` ran before) would differ from the lab.

Both calls answer 403 or 422 until the limit clears (the window is rolling: about 24 hours after the first of the day's changes, 2026-12-03 14:15Z). Nothing else was left: the throwaway repositories and teams the runs made were deleted, `alpha` has no public membership, and no member follows or stars anything. The `org-users` capture (13:16Z to 13:27Z) ran before any of this and saw the org as the tables above describe it. `scripts/capture/restore-org.sh` makes both calls, only where needed (step 3 of the runbook below).

## Runbook: milestone 1's captures

The sitting that records what milestone 1 still lacks (card 049; prepared by card 087). Every script below has been dry-run against the twin. One sitting, inside **one 24-hour invitation window**, on Jack's machine, with bash 4 or later, `jq`, `curl`, `openssl` and the personas' gh logins.

**Before the day.** Make no invitation, role change or membership change in the org for the 24 hours before (the window is rolling), and no content creation as admin (repositories, issues, comments) for many hours before: GitHub's secondary content-creation limit stopped `org-writes.sh` on 2026-12-09 after two repositories and still refused an hour later ([raw captures](raw-captures.md#card-049-progress)). Unlock 1Password (`org-apps.sh` reads the reader App's key).

1. **Tokens.** Each persona's gh token needs these scopes; `restore-org.sh` checks them and prints the command for any that's missing (`GH_CONFIG_DIR=~/.config/gh-ghtwin/<persona> gh auth refresh -h github.com -s <scopes>`, approved in the persona's Firefox container):

   | Persona | Scopes | Why, beyond gh's defaults (`gist`, `read:org`, `repo`) |
   | --- | --- | --- |
   | `admin` | `admin:org`, `delete_repo`, `gist`, `repo` | as set up: org settings, blocks, invitations, deleting throwaway repositories |
   | `alpha` | defaults, `admin:public_key`, `admin:ssh_signing_key`, `user`, `write:org` | card 080: keys, signing keys, profile, email visibility and social accounts; `write:org` for her public membership |
   | `bravo` | defaults, `user` | blocks (card 078) and accepting his invitation back (`org-lifecycle.sh`) |
   | `charlie` | defaults |  |

   Recordings show the tokens' `X-OAuth-Scopes`; the lab's `Scopes()` (`internal/fidelity/lab/lab.go`) must say the same for the scenarios that use them.

2. **Dry run** (no GitHub): `scripts/capture/dry-run.sh scripts/capture/{restore-org,org-lifecycle,org-writes,org-apps,search}.sh` (set `CAPTURE_BASH` if `bash` is older than 4). Every script should say `ok`, and the coverage at the end should list no operation as `MISSING` ([raw captures](raw-captures.md#running)).
3. **Restore**: `scripts/capture/restore-org.sh`. It checks the tokens, makes alpha a plain member and re-invites charlie if they aren't (at most 2 invitation-type changes), and refuses to go on while anything a capture makes is left over (`cap-*` repositories or teams, public members, outside collaborators, follows). Run it until it says the org is as this doc describes it. charlie's new invitation expires in 7 days, so the rest must follow within a week, and best the same day.
4. **`scripts/capture/org-lifecycle.sh`** first, while the window is fullest: 8 invitations (10 if GitHub lets the flagged charlie accept). If the limit stops it with bravo out of the org, its undo can't bring him back: invite him again when the window clears and accept as bravo (`PATCH /user/memberships/orgs/ghtwin-lab` `{"state":"active"}`), then give him back `push` on `sandbox-a`, `sandbox-b` and `private-sandbox`.
5. **`scripts/capture/org-writes.sh`**, in pieces (`PIECES=...`, with `CAPTURE_WRITE_GAP=8`; the order is in the script): 2 role changes per `members` piece (alpha made an owner and back). Removing charlie as an outside collaborator keeps his org invitation (2026-12-13). Its two repository creations (`create`'s and `graphql`'s) go in sittings at least half an hour apart: GitHub refused admin's third repository in a short time on 2026-12-09 and 2026-12-10, whatever the pace.
6. **`scripts/capture/org-apps.sh`**: no invitation-type changes; installation tokens only, each revoked.
7. **`scripts/capture/search.sh`** last, an hour or more after the writes (the secondary limits: about 80 content-creating requests a minute and 500 an hour, [card 051's progress](raw-captures.md#card-051-progress)); it waits a minute between batches.
8. **Restore again**: `scripts/capture/restore-org.sh` should change nothing and say the org is as described; anything else goes under [Leftovers](#leftovers).

**The budget.** GitHub allows 50 invitation-type changes per organisation per 24 hours, role changes included, and on 2026-12-03 `POST /orgs/{org}/invitations` was refused as "Over invitation rate limit" before 50, so refusals may count too. Counted as the twin counts them (invitations made and role changes), the sitting makes 2 + 10 + 4 = 16 at most; counting every refused invitation or role change as well (about 9 per pass of `org-writes.sh`, 2 of `org-lifecycle.sh`), about 38. Both fit one window, so **one sitting is enough**; if either script stops on a rate-limit answer, stop the sitting there and finish the rest after 24 hours. The dry run checks the plan against the twin's limit (`DRY_INVITE_LIMIT`, 50 by default).

**After.** Add each new capture to `Scenarios()` (`internal/fidelity/scenarios.go`, `Milestone` 1) with a lab chapter telling what it changed (card 049's next batch, [raw captures](raw-captures.md#card-049-progress)), then `mise run gen` (the recordings), `mise run fidelity` (the replay, and the milestone's counts: every in-scope operation recorded in both versions), and `go run ./cmd/fidelity coverage` (should list nothing). Then card [084](../tasks/ready/084-milestone-one-check.md) checks milestone 1 at 100%.

## Runbook: milestone 2's captures

The sittings that record what milestone 2 (issues) still lacks (card 050; prepared by card 102). Every script below has been dry-run against the twin ([raw captures](raw-captures.md#running)). On Jack's machine, with bash 4 or later, `jq`, `curl`, `openssl`, `go` (the field-by-field script builds its queries with `go run ./cmd/scope queries 2`) and the personas' gh logins. 1Password unlocked, for the reader App's steps (`READER_APP=0` leaves them out). The scripts need no invitation-type change, so this runbook is not tied to milestone 1's 24-hour window, but **run milestone 1's runbook first** (alpha is then a plain member, which the scripts check: they leave her steps out, saying so, if she is not).

**What each script records**

| Script | Records | Writes | Anonymous requests |
| --- | --- | --- | --- |
| `issues-rest.sh` `PASS=a` | every milestone 2 REST operation in `2022-11-28`, as admin, bravo, charlie, alpha, the reader App and anonymous, with the events other actors cause (rename, mentions, cross-references, a commit that refers to an issue), `since` on the events lists, anonymous lists of events, and `issues/list-dependencies-blocking` as admin, bravo and charlie | 173 | about 36 |
| `issues-rest.sh` `PASS=b` | the same in `2026-03-10` (`issues/list-dependencies-blocking` as admin is the one operation milestone 2 lacked in both versions) | 173 | about 36 |
| `issues-graphql.sh` | the mutations and reads of card 050's part 1, with its fixes (the duplicate, reopen and minimize steps on bravo's issue and comment, so their permitted cases are recorded; `createIssueType` after a check that admin's token has `admin:org`), and alpha and the reader App as viewers | 140 (135 mutations) | 2 |
| `issues-fields.sh` | the field-by-field read: a fixture issue with every kind of timeline event, then one query for each of 78 types, each as admin, bravo and charlie (and alpha and the reader App for the types that depend on the viewer): 257 reads | 78 | 0 |

The write counts are the dry run's (every non-GET request, refused ones too, and every mutation); GitHub's run can differ by a few where an answer differs.

### Budgeting the writes

GitHub's secondary limit on content creation stopped card 051 after about 330 writes in 13 minutes (25 a minute) and refused `org-writes.sh` on 2026-12-09 from 02:10:41Z after a burst; the documented limits are about 80 content-creating requests a minute and 500 an hour, and GitHub also refuses what looks like a burst below them ([card 051's progress](raw-captures.md#card-051-progress)). So:

- **Pace.** Every write waits `WRITE_GAP` seconds, 6 by default: at most 10 a minute, an eighth of the documented rate and well under card 051's. Reads between writes are not paced beyond what each script does (a second for GraphQL).
- **Count.** Each script counts its writes and prints the total when it ends; it stops on any rate-limit answer (`RATE LIMITED at ...: stopping`) and its EXIT trap deletes the repositories.
- **Split.** No sitting makes more than about 180 writes (under 20 minutes at the pace), and the next starts an hour or more later, so the hourly count starts again. The REST script's two API versions are two sittings (`PASS=a`, `PASS=b`; each makes its own repository); the others one each, four hours in all with the waits.
- **Anonymous requests** are 60 an hour for the whole machine (the GraphQL script's anonymous steps, too): `PASS=a` and `PASS=b` have 36 each (`ANON_BUDGET`), so run them an hour apart and with nothing else asking anonymously; `PASS=both` shares one hour and the second pass skips what it can't ask.
- If a script is refused anyway, stop the sitting, wait a few hours (the refusal on 2026-12-09 still held after an hour), and run the rest. A repository a stopped run left behind is caught by `restore-org.sh` (it refuses to go on while a `cap-*` repository exists).

**The sittings**

1. **Before.** Milestone 1's runbook done (alpha a plain member; `scripts/capture/restore-org.sh` says the org is as described). No content creation as admin for several hours (the secondary limit looks back). Tokens as in milestone 1's table: `admin` needs `admin:org` (it has it; `issues-graphql.sh` checks, for `createIssueType`), `bravo` and `alpha` as there (no more scopes are needed), `charlie` the defaults.
2. **Dry run** (no GitHub): `MILESTONE=2 scripts/capture/dry-run.sh scripts/capture/{restore-org,issues-rest,issues-graphql,issues-fields}.sh`. Every script should say `ok`; the coverage at the end (milestone 2) should list nothing `MISSING`. The twin warns about steps it can't take yet (see below), which are not failures.
3. **Sitting 1:** `PASS=a scripts/capture/issues-rest.sh` (about 20 minutes).
4. An hour or more later, **sitting 2:** `PASS=b scripts/capture/issues-rest.sh`.
5. An hour or more later, **sitting 3:** `scripts/capture/issues-graphql.sh` (about 20 minutes).
6. An hour or more later, **sitting 4:** `scripts/capture/issues-fields.sh` (about 10 minutes of writes, then 257 reads at a second each).
7. **Restore:** `scripts/capture/restore-org.sh` should change nothing and say the org is as described.

**What a dry run shows the twin can't do yet** (the script's warnings, not failures): `PUT /contents`, the git refs and the pull request writes (`connected` and `disconnected` events: milestones 3 and 4), anonymous lists of events and the reader App's lists across an organisation (their answers are what the capture is for), and, in the field-by-field read, `Issue.bodyText` and `bodyHTML` of a body the renderer doesn't know, `PinnedIssueComment`'s IDs, `UserContentEdit.id` and `diff`, `IssueTimelineItemsConnection.updatedAt`, `Issue.timeline`, `TransferredEvent`, `User.issueTypes` and `Organization.issueTypes` for a non-member.

**Left out, and why**

- The read-only member, the outside collaborator and the writer App as viewers: those accounts and the App can't be made ([card 046](../tasks/ready/046-test-org-personas.md), [new personas](../tasks/backlog/new-personas.md); the writer App can't be installed). alpha, a plain member with read, stands in for the read-only member in these scripts; no one stands in for the outside collaborator, or for a clean non-member (charlie is flagged, so GitHub hides his issues and comments from everyone else, and admin's too).
- `UserBlockedEvent`: the organisation would have to block someone, a change to milestone 1's org.
- Issue transfer over REST (no operation exists), and an App as an author, assignee or reactor (the writer App).
- `updateSubscription` is not a milestone 2 mutation; `issues-fields.sh` makes it only to give the timeline subscription events.

**After.** Add each new capture to `Scenarios()` (`internal/fidelity/scenarios.go`, `Milestone` 2) with a lab chapter telling what it did, as card 050's part 1 did (the old `issues-rest` and `issues-graphql` captures stay: they hold what an owner-alpha and a flagged charlie saw), then `mise run gen` (the recordings), `mise run fidelity` (the replay and milestone 2's counts) and `MILESTONE=2 go run ./cmd/fidelity coverage` (should list nothing). Then card [103](../tasks/ready/103-milestone-two-check.md) checks milestone 2 at 100%.

## Runbook: milestone 4's captures

What milestone 4 (pull requests) still lacks, gathered by card [131](../tasks/ready/131-milestone-four-check.md) from the capture cards 120 to 137 left in the backlog. Unlike milestones 1 and 2's runbooks, **no script below exists yet**: the capture card that runs this writes them in `scripts/capture/`, dry-runs each (`MILESTONE=4 scripts/capture/dry-run.sh ...`, every script `ok`, nothing `MISSING`), and only then opens a sitting. Each backlog card lists its cases step by step; this runbook only orders them.

**What is missing** (`mise run fidelity`'s milestone 4 block, 2026-12-20):

- REST: all 34 operations in `2026-03-10`; in either version, `pulls/merge-async`, `pulls/get-merge-async-result`, `pulls/rerequest-reviewers`, `pulls/update-branch` and `repos/list-pull-requests-associated-with-commit` (`MILESTONE=4 go run ./cmd/fidelity coverage`).
- GraphQL: 344 fields and 26 of the 30 mutations never selected in a valid recording (`MILESTONE=4 go run ./cmd/fidelity graphql-coverage`).
- Scoring: only `pr-metadata` carries `Milestone: 4`; the pull request scenarios recorded before milestone 4 had a number (`pr-bumps`, `review-decision`, `merge-gate`, `merge-ok`, `push-lag`, `review-extras`, `diffs`, `diff-lines`, `forks`, `pr-orders`, `ties`, `edges`, `media-types` and others) count towards coverage, but their values are scored under no milestone.

**Constraints.** No call as `admin` until GitHub clears it (flagged on 2026-12-13, [things we learned](#things-we-learned)): so no repository settings, branch protection, archiving, default-branch renames or new `cap-*` repositories (members can't create repositories). No new accounts, and the writer App can't be installed, so no installation-token writes and no bot author. `charlie` is flagged: he stands in for the non-member and outsider, and GitHub hides what he writes from everyone else, so he only reads or is refused. Everything runs in `sandbox-a` (and `sandbox-b` or bravo's fork for cross-repository cases) as `alpha` (author, write) and `bravo` (reviewer, write), with the reader App's installation token as the read-only viewer, and anonymous.

**The sittings**, in order, paced and counted as in [Budgeting the writes](#budgeting-the-writes) (6 s between writes, under 180 a sitting, an hour apart). The write counts are estimates until the dry runs count them.

| Sitting | Who | Records | Writes | Backlog cards |
| --- | --- | --- | --- | --- |
| A. Read-only probes | alpha, bravo, charlie, reader App, anonymous | every milestone 4 REST read in `2026-03-10` (and `repos/list-pull-requests-associated-with-commit` in both) against the standing pull requests (`sandbox-a` #10 of `review-extras`, the merged and closed ones); the field-by-field read `go run ./cmd/scope queries 4` (51 types; alpha where it says admin) on those pull requests, which records most of the 344 fields and the read side of the viewer fields; `git ls-remote` of `refs/pull/*/merge` and the refs APIs; `sort=long-running` and the deep-page cap on cli/cli | 0 | [capture-pull-remaining-fields](../tasks/backlog/capture-pull-remaining-fields.md), [capture-pull-viewer-fields](../tasks/backlog/capture-pull-viewer-fields.md) (reads), [capture-pull-extras](../tasks/backlog/capture-pull-extras.md) (read-only items), [rest-rerequest-and-associated-captures](../tasks/backlog/rest-rerequest-and-associated-captures.md) (associated) |
| B. REST writes | alpha, bravo; charlie and the reader App refused | one throwaway pull request through the milestone's REST writes in `2026-03-10`, then the five operations in both versions: rerequest, update-branch, merge-async and its result; review comment positions (two hunks, a removed line, no newline at end of file) and edits and deletes by bravo and charlie; the merge endpoint's cases that need no setting (refused callers, closed, draft, merging again, a deleted head, a conflict, a stacked base deleted, two approvals, squash `Co-authored-by` trailers); a 301-file branch for the diff's file limit; renaming a non-default head and base branch | about 150 | [merge-endpoint](../tasks/backlog/merge-endpoint.md), [update-branch-merge-async-captures](../tasks/backlog/update-branch-merge-async-captures.md), [rest-rerequest-and-associated-captures](../tasks/backlog/rest-rerequest-and-associated-captures.md), [review-comment-position-captures](../tasks/backlog/review-comment-position-captures.md), [review-comment-edit-captures](../tasks/backlog/review-comment-edit-captures.md), [capture-pull-extras](../tasks/backlog/capture-pull-extras.md), [capture-branch-rename](../tasks/backlog/capture-branch-rename.md) (writer cases) |
| C. GraphQL mutations | alpha, bravo (and bravo's fork); charlie and the reader App refused | the 26 unrecorded mutations, each permitted and refused: create, update, close, reopen, base change, draft and ready, review requests and re-requests; reviews, pending reviews and their threads; resolve and unresolve, comment updates and deletes, files viewed; lock, minimize; merge, update-branch and revert. Then one read of the pull request's whole timeline (every item type, node ID prefixes, `itemTypes: []`) and its viewer fields as each persona | about 170 | [capture-graphql-pull-lifecycle](../tasks/backlog/capture-graphql-pull-lifecycle.md), [capture-graphql-review-mutations](../tasks/backlog/capture-graphql-review-mutations.md), [capture-graphql-thread-mutations](../tasks/backlog/capture-graphql-thread-mutations.md), [capture-graphql-merge-mutations](../tasks/backlog/capture-graphql-merge-mutations.md), [capture-pull-timeline](../tasks/backlog/capture-pull-timeline.md), [capture-pull-viewer-fields](../tasks/backlog/capture-pull-viewer-fields.md) (writes) |
| D. Needs admin | admin, once cleared | repository settings: merge methods off one by one and none left, commit title and message settings, `delete_branch_on_merge`, auto-merge (allowed, enabled, disabled), stale-review dismissal under protection, an archived repository, a default-branch rename, a throwaway `cap-*` repository | about 60 | [merge-endpoint](../tasks/backlog/merge-endpoint.md), [capture-branch-rename](../tasks/backlog/capture-branch-rename.md), [capture-graphql-merge-mutations](../tasks/backlog/capture-graphql-merge-mutations.md) (auto-merge), [auto-merge](../tasks/backlog/auto-merge.md), [archived-pull-requests](../tasks/backlog/archived-pull-requests.md) |

Sitting A needs no write and can run any time; its anonymous requests share the machine's 60 an hour. B and C are an hour or more apart and leave every pull request they open closed and every branch deleted, checked as alpha (`restore-org.sh` runs as admin, so it waits for D). D waits for admin, and the installation-token writes and the outside collaborator wait for the writer App and a new persona ([new personas](../tasks/backlog/capture-new-personas.md)); their cases stay in their cards.

**After.** Add each capture to `Scenarios()` with `Milestone: 4` and a lab chapter, give the earlier pull request scenarios `Milestone: 4` too (their recordings don't change), then `mise run gen`, `mise run fidelity` and `MILESTONE=4 go run ./cmd/fidelity coverage` and `graphql-coverage` (should list nothing); each contradiction goes to its backlog card, not into a looser assertion. Then card [131](../tasks/ready/131-milestone-four-check.md) checks milestone 4 at 100%.

## Runbook: milestone 5's captures

Cards [147](../tasks/ready/147-capture-checks.md) and [148](../tasks/ready/148-milestone-five-check.md). These are plans and offline preparations, **not evidence**. The baseline had no checks recordings; the REST scope is 15 operations in both versions, and the GraphQL scope is 171 fields and five mutations (the Actions-only `Workflow.runs` and its connection and edge are later). Unimplemented operations, null parents, empty connections, and refused writes do not establish the successful cases behind them. See [checks](checks.md) for what the twin currently believes, and [C1–C11](domain-checks.md#open-questions) for the questions to resolve.

**Before any live sitting.** Use the isolated lab logins and [capture conventions](raw-captures.md#running), bash 4+, `jq`, `curl`, `go` and `gh`; unlock 1Password for the reader App (`READER_APP=0` deliberately leaves it out; record that omission). No admin calls, permission changes, new users or writer App in A–C. In particular, do **not** run `restore-org.sh` while admin is flagged. Alpha and bravo need write on public `sandbox-a`; charlie is a flagged non-member, not a clean read-only member. Anonymous is REST-only for coverage (A also captures the unauthenticated GraphQL response). Run one sitting at a time; pace writes at 6 s, leave an hour between write sittings, and budget anonymous reads against the machine's shared 60/hour. Stop on rate limits; do not loop retries. Store outputs in fresh directories. Never merge the fixture PRs. If interrupted, use the script's reported PR/branch to close the PR and delete **only** that capture branch as alpha. Statuses, run history and the closed PR can remain on the disposable commit; check no workflow or other change landed on `main`.

**Offline preflight, without credentials** (from the worktree root):

```sh
GOMAXPROCS=3 nix develop --offline -c bash -c '
  go test ./internal/scope -run "Test(FieldQueriesAreValid|CheckFieldQueryFixtures)$" &&
  MILESTONE=5 DRY_SKIP_COVERAGE=1 TIES=1 bash scripts/capture/dry-run.sh scripts/capture/checks-{reads,statuses,actions}.sh
'
```

This checks schema validity, capture wiring and cleanup against loopback; the Actions dry pass runs no jobs, polling or rerun. `DRY_SKIP_COVERAGE=1` is intentional: this is not a full coverage pass, and the downloaded REST descriptions may be absent offline. Inspect dry logs for fixture/cleanup failures, not evidence. Don't commit dry outputs.

| Sitting | Command and fixture | What to inspect |
| --- | --- | --- |
| A. Read only | `scripts/capture/checks-reads.sh`. Defaults to the current `sandbox-a` `main` tip; if it is no longer empty, pass `READ_SHA` for an existing commit with neither statuses nor checks. `READ_PR=10` is a separate standing PR for the PR-rooted field query; change it if #10 isn't visible. | Empty combined status, history, runs and suites; private visibility as charlie and anonymous, both API versions; null versus empty `Commit.status` and `statusCheckRollup` (C3). `scope queries 5` sends per-type selections as alpha, bravo, charlie and the reader App. Repeat on populated fixtures in B–D; A won't reach objects behind an empty connection. |
| B. Statuses and refusals | `API_VERSION=2022-11-28 TIES=1 scripts/capture/checks-statuses.sh`, then `API_VERSION=2026-03-10 scripts/capture/checks-statuses.sh` in a fresh hour, each on one new head and PR. `TIES=1` makes exactly one paired attempt; if the responses aren't same-second, record the gap rather than calling it a tie. | Baseline then pending/success/failure/error across two contexts, bravo superseding one, default context, list and combined body shapes, page order, `Link`, accepted OAuth/App permissions, URL/avatar and default vs explicit avatar size, IDs with and without the next-global-ID header, counts and PR `updatedAt`/`mergeStateStatus` (C5, C8–C11). Inspect short SHA and branch-form writes independently of the unknown SHA refusal. Save charlie/reader App status refusals and alpha/reader App REST run/suite and GraphQL `createCheckRun` refusals. An unexpected successful forbidden write stops the script for review. |
| C. Actions | Jack refreshes alpha's classic gh OAuth login by hand with `workflow` scope (approve as alpha as in the token table above). `GH_DIFF_OUT=/absolute/new/output scripts/capture/checks-actions.sh` writes the small [workflow](../scripts/capture/checks-actions.yml) to the throwaway head using Contents, opens the PR, waits for its exact head and PR event, reads attempt 1 and reruns once for attempt 2. Verify Actions is still allowed before running; do not change org settings. | Passing, failing with an annotation, skipped, and queued/in-progress snapshots if the poll catches them. Verify suite conclusions, attempt and suite IDs, workflow identity and steps, filters, pages, all vs latest, and the complete latest set plus one representative run and its annotations as each non-author reader, including anonymous over REST (C1, C4, C5, C9–C11). A status between attempts gives a mixed rollup. Compare the PR's timestamp before/after the attempts, not with a later PR update. If no run appears, preserve the timeout and investigate Actions policy/event matching rather than rerunning or merging to `main`. |

**Actions driver versus replay.** Workflow discovery, polling and rerun use `gh api` outside the raw capture; they only drive the fixture and would return `501` on the twin. There is no Actions jobs endpoint in the recording: read jobs as check runs and steps through GraphQL. Replay the checks observations by seeding the Actions causes for each attempt, not by replaying the driver calls. Actions rerun is not proof of Check Suite rerequest semantics.

**CLI and CI consumer.** `GH_DIFF_OUT` in C saves `gh pr view` (with and without comments), `pr checks` and `pr status` on the populated PR before closure, without admin. Preserve stdout, stderr and exit status; make sure an authored PR is in alpha's `pr status` output. For the twin comparison, export a temporary JSONL seed with the same lab chapter applied **through attempt 2's final read but before PR closure and branch deletion**. For example, stop the lab fixture runner at that point and export the loopback twin's `/_twin/events`; leave the normal lab seed and recordings intact. Repeat with `GH_DIFF_SEED_FILE=/absolute/pre-closure.jsonl GH_DIFF_CHECKS_ONLY=1 GH_DIFF_PERSONAS='alpha bravo charlie' PRS=<number> scripts/gh-differential.sh twin <output-dir>`. Check the PR is open on that seed before comparing: the default lab seed includes teardown and is not equivalent. Compare ordinary commands, not reduced selections. Run the CI-gating workflow against the base world and the lab world: use the **current head SHA**, verify no-check/pending/fail/pass transitions in both APIs, then repeat against the protected base in D to distinguish the consumer gate from the merge API gate. In D, run `gh pr checks --required` too and compare the required-only list and exit code with the unfiltered command. Track `gh pr status` search gaps separately ([search extras](../tasks/backlog/search-extras.md)) from checks discrepancies; capture `review-requested:`, `user-review-requested:` and `status:pending`/`failure`/`success` as the PR transitions, allowing for search lag.

**Remaining observations and owners** (do not promote believed rules on the strength of A–C):

| Owner / prerequisite | What to record next |
| --- | --- |
| Jack, a separate quota sitting (139/147) | The 1001st status for one context on one disposable SHA. Plan several paced windows on that **same** SHA/context (at most about 150 writes per sitting, an hour or more apart); count successful creations from the captured history, preserve the 1000th and 1001st responses, and stop on secondary limits. Not automated by B. Keep the fixture open only as long as needed; don't reuse an established commit. |
| Jack, restored admin / approved persona change (139/147) | A genuinely read-only member's refusal on a public repo and response headers; temporarily remove a write grant on the capture repo only after admin is restored, record the permission, then restore it. Charlie/reader App cover distinct cases. See [new personas](../tasks/backlog/new-personas.md) and [capture substitutions](../tasks/backlog/capture-new-personas.md). |
| D, Jack installs the writer App (140/141/143/147) | On a fresh disposable head, create a queued suite twice, create and update runs as their owner (including omitted `details_url`, append annotations, omitted output fields, active/completed transitions, check run and suite rerequest with REST plus all five GraphQL mutations). Read immediately before/after, including no runs/new attempts, old vs latest runs, user vs owning App vs unrelated App/reader permissions and exact messages. Compare a subsequent push after auto-trigger preferences disabled/enabled, and restore the preferences. Probe annotation validation and non-latest/active/repeated rerequests, plus the GraphQL mutation responses for a missing repository or SHA and access to another App's run. Separate long-running captures are needed for 14-day staleness and the 1001st same-named run. App-authored status body/avatar needs a separately approved `statuses:write` grant (not implied by `checks:write`). |
| D, Jack restores admin (144/145/147, with milestone 4's D) | Create a disposable base and head in `sandbox-a`, protecting the disposable base only. Capture `Ref.branchProtectionRule`, required entries with/without an App, `isRequired` without an argument and by PR ID/number, REST combined `required`, and rollup contexts/counts with a required context absent (C2/C6). As a **non-admin** writer attempt merge over REST and GraphQL in missing, pending, failing, stale/behind-strict and wrong-App states; capture errors and read `mergeStateStatus` after any async settling (C7). Then pass the required check, fail an optional one, record the allowed merge last, compare with reviews required, and remove protection before deleting branches. Record admin bypass separately if approved. Follow the [auto-merge backlog](../tasks/backlog/auto-merge.md) for deferred settings and auto-merge, not as evidence for this gate. |
| D or follow-up, App permissions (142/147) | With the [narrower App](../tasks/backlog/github-app-auth.md), isolate only `checks:read`, only `statuses:read`, neither, and both; record REST headers and GraphQL partial data for rollup and combined contexts. Probe bot trigger/creator identity and the Actions actor ([web-flow identity backlog](../tasks/backlog/web-flow-account.md) for related built-in identities). |
| Later domains | An Actions scheduler, run/jobs APIs and logs are outside this scope; C uses the run API only to drive the fixture. Capture webhook deliveries separately ([webhooks](../tasks/backlog/webhooks.md)); rerequesting a suite/run is not evidence that the twin delivers a webhook or runs CI. |

**After each live sitting.** Inspect the raw responses for errors, null parents, missing annotation/steps, missing attempts, or ties that didn't occur. Update C1–C11 with the specific capture or the outstanding sitting: B addresses the status side of C5/C8–C11, C the Actions side of C1/C4/C5/C9–C11, and D the remaining App/required cases. Register real captures in `internal/fidelity/scenarios.go` with `Milestone: 5` and a lab chapter representing their causes. Generate recordings, run `mise run verify` and `mise run fidelity`, and inspect `MILESTONE=5 go run ./cmd/fidelity coverage` and `graphql-coverage` for missing valid exchanges. Assign each contradiction or capture gap to its owning case rather than loosening assertions; leave MET to card 148's gate.

## Known gaps against Enterprise Cloud

Many consumers target Enterprise Cloud orgs, but this Free org can't reproduce:

- SAML SSO, including the 403 with an `X-GitHub-SSO` header
- `internal` visibility
- Enterprise Cloud's higher App rate limits
- IP allow lists
- enterprise-level policies for PATs, OAuth apps and Apps

Add others as we find them.
