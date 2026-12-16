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

No new GitHub accounts can be created (decided 2026-11-29; a plan on 2026-12-03 to make `ghtwin-delta` and `ghtwin-outsider` was put on hold indefinitely on 2026-12-08, after another new account was flagged: [new-personas](../tasks/backlog/new-personas.md)), so the personas are `admin`, `alpha`, `bravo` and the flagged `charlie`. A second App (`ghtwin-app-writer`) is still possible, since an App isn't an account. What stands in for what:

- **Authenticated non-member:** `charlie`, which never joined and whose token works. A flagged account may not be representative, so mark recordings from it as such. While its org invite is pending it is the pending-invitee case; withdrawing the invite makes it a clean non-member. Record the pending case first, then withdraw.
- **Outside collaborator:** try adding `charlie` as a collaborator on `private-collab` (the flag may block accepting). Fallback: temporarily remove `bravo` from the org, add it as a collaborator, record, then re-invite it and restore write.
- **Read-only member:** temporarily downgrade `alpha` on one repo.
- **PR actors:** `alpha` authors, `bravo` and `admin` review, and `ghtwin-app-writer` is the bot.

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

## Known gaps against Enterprise Cloud

Many consumers target Enterprise Cloud orgs, but this Free org can't reproduce:

- SAML SSO, including the 403 with an `X-GitHub-SSO` header
- `internal` visibility
- Enterprise Cloud's higher App rate limits
- IP allow lists
- enterprise-level policies for PATs, OAuth apps and Apps

Add others as we find them.
