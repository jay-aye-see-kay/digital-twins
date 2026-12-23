# 056: Card the organisations and users milestone

Depends on: 047, 052, 053 (and card 049's part 1 recordings, which are in)

## Goal

Milestone 1 (organisations and users at 100%) is split into numbered `ready/` cards, each a good size for one subagent, ordered so independent ones can run in parallel.

## Context

Jack approved on 2026-12-03 that this card's agent writes the milestone's cards into `ready/`, an exception to the [tasks README](../README.md)'s rule that only the human adds them. Card 047 says what's in scope and what 100% means; card 049's recordings say what GitHub did; cards 052 and 053 say how writes work and how the replay scores them.

## Without the rest of card 049 (2026-12-08)

Card 049 is part done and its remaining captures need the test org, which the machine doing this work may not reach. Card from what is recorded: `org-users`, and the earlier scenarios the milestone's operations appear in. An operation with no recording yet still gets a card, implemented from GitHub's spec and docs as "believed", with a `Needs test org:` line for the capture that will confirm it; the writes `org-writes.sh` would record are the main case. Order cards so the recorded reads come first.

## In scope

- Read the milestone's scope and its replay divergences (`go run ./cmd/fidelity diff SCENARIO`), and group them by root cause.
- Write one card per coherent piece (for example: membership and invitation writes, repository create, update and delete, user reads, App installation reads), each with `Depends on` lines that show what can run in parallel, and each ending with its share of the milestone's divergences fixed or declared.
- A last card that checks the milestone is at 100% as card 047 defines it, and updates [milestones.md](../milestones.md).
- Fold in the backlog cards that belong to this milestone ([record-rest-organisation](../backlog/record-rest-organisation.md), [rest-organisation-extras](../backlog/rest-organisation-extras.md), [user-repos-since-before](../backlog/user-repos-since-before.md), [github-app-auth](../backlog/github-app-auth.md) as far as the milestone needs), moving or deleting them.

## Out of scope

- Doing the work.
- Carding the later milestones: each gets its own carding card when its captures are in.

## Done when

- [x] Milestone 1's cards are in `ready/` and [milestones.md](../milestones.md) lists them.

## Outcome

Milestone 1 is carded as 063 to 084, to be done in series in that order. They are written from `org-users`, the earlier scenarios that touch milestone 1 operations, `docs/scope/`, and a `mise run fidelity` run. Nothing in this card called GitHub or the test org.

At planning (2026-12-08), milestone 1 stood like this:

- REST: 25 of 139 operations implemented; recorded calls for 93 in `2022-11-28` and 84 in `2026-03-10`.
- GraphQL: 127 of 501 fields and 0 of 19 mutations.
- `org-users`: 157,035 values compared, 40,598 matched, 110,277 not implemented, 5,694 fixable and 466 nothing to fix.

The 114 unimplemented REST operations are split exactly across 064 to 081, and the 19 mutations across 072 to 080. Recorded reads come first (063 to 071), then writes (072 to 080), the Apps (081), the remaining GraphQL fields (082, 083) and the check (084).

| Card | Scope | Depends on | Test org |
| --- | --- | --- | --- |
| [063](../done/063-milestone-one-replay-causes.md) | Cross-cutting replay causes: small numbers, edge headers, spec gaps, invitation times, error columns | none | to confirm the error columns |
| [064](../done/064-meta-and-rate-limit.md) | `meta` operations; `rate-limit/get` counted as implemented | none | no |
| [065](065-organisation-reads.md) | Organisation reads, the four `causeM1` rules, `since`/`before`, invitation GraphQL | 063 | to confirm |
| [066](066-settings-fields.md) | Organisation and repository settings fields (omitted fields, `causeNested`) | 063 | to confirm changed values |
| [067](067-users.md) | Users by ID, all users, hovercard, emails, `User` fields | 063 | to confirm profiles |
| [068](068-follows-keys-social.md) | Follows, keys, social accounts: 14 reads, new events | 067 | to confirm non-empty |
| [069](069-stars-and-watching.md) | Stars and watching: 10 reads, derived counts | 063 | to confirm |
| [070](../done/070-teams-model-reads.md) | Teams: events, permissions through teams, 11 reads | 063 | to confirm non-empty |
| [071](071-search-users-repos.md) | Search users and repositories | 068, 069 | no |
| [072](../done/072-repository-create-delete.md) | First writes: create and delete repositories; the write helpers | 063 | for `2026-03-10` and the unrecorded ones |
| [073](073-settings-writes.md) | Repository and organisation settings writes, 6 mutations | 066, 072 | yes, to record |
| [074](../done/074-topics.md) | Topics | 072 | yes, to record the write |
| [075](075-collaborator-writes.md) | Collaborator and repository invitation writes | 072 | for 2 operations and `2026-03-10` |
| [076](../done/076-membership-writes.md) | Membership and invitation writes, the invitation rate limit | 065, 075 | yes (the 50/24 h limit) |
| [077](077-teams-writes.md) | Team writes, 2 mutations | 070, 072 | yes, to record |
| [078](078-blocks.md) | Blocks, reads and writes | 072 | yes, for the writes |
| [079](079-social-writes.md) | Star, watch and follow writes, 7 mutations | 068, 069, 072 | yes, to record |
| [080](080-profile-writes.md) | Profile, key, social account, email-visibility and status writes | 067, 068, 072 | yes, to record |
| [081](../done/081-apps.md) | Apps: JWTs, installation tokens, permissions, 10 operations | 072 | yes, for recordings (needs 048) |
| [082](082-repository-graphql-fields.md) | Remaining `Repository` GraphQL fields | 066, 069, 074 | no |
| [083](083-account-graphql-fields.md) | Remaining `Organization`, `User`, `Query` GraphQL fields | 065, 067, 068, 070, 080, 081 | no |
| [084](../ready/084-milestone-one-check.md) | Check MET; update milestones.md | all, plus 048 and 049 | yes |

The backlog cards were folded in and deleted, with references updated outside `done/`:

- `record-rest-organisation`, split across 065, 075 and 081;
- `rest-organisation-extras`, mainly into 066;
- `user-repos-since-before`, into 065;
- `capture-small-numbers`, `edge-error-headers`, `spec-gaps` and `graphql-error-columns`, into 063;
- `rest-merge-settings`, into 066;
- `app-bot-permissions`, into 081.

`github-app-auth` is cut down to what milestone 1 doesn't need: recording with a narrower App, and user-to-server tokens.

`teams-domain` stays, for the review-request part in milestone 4.

Found along the way:

- **MET can't be reached offline.** It needs every in-scope operation recorded in both API versions. The writes recorded so far (in `new-repos`, `org-reads`, `graphql-shape` and the others) are in `2022-11-28` only. `org-writes.sh` is written but hasn't run (the invitation limit), and blocks were never recorded. Card 084 depends on 048 and 049.
- **`rate-limit/get` isn't counted as implemented.** It is served by hand in `conditional.go`, but it isn't in `operations.txt`, so the milestone counts it as unimplemented. Card 064 fixes this.
- **Some causes block MET as well as gaps.** `causeEdge`, `causeSpecGap`, `causeInviteTime`, `causeSmallNumber` and `causeColumn` are not in `nothingToFix`, so they block MET even though they aren't operation gaps. Card 063 takes them.
- **`since` and `before` on `/user/repos` have no known rule.** The recording shows no time comparison, so card 065 serves what was seen and marks it believed.
- **Some values are GitHub-wide or random.** The zen phrase, `/users`, `/organizations`, `/user/1` and repository `size` are either chosen by GitHub at random or drawn from all of GitHub. They need a lab chapter (GitHub's first users and organisations) or a declared nothing-to-fix cause (card 064 adds one for GitHub's random choices).
- **The lab's lists are almost all empty.** Followers, keys, social accounts, stars, subscribers, blocks, emails and teams are empty in `org-users`, except `sandbox-a`'s stargazer. So every non-empty shape in 068 to 070 is believed until the test org records one.

Checks: `MISE_DISABLE_TOOLS=gh mise run check` fails only in `cmd/github-twin`'s `TestGhCLI` and `TestGhDifferential` (gh 2.106.0 on PATH against the pinned 2.105.0, known on main); the steps it then skips, run by hand through `mise exec`, pass: golangci-lint (0 issues), `golangci-lint fmt --diff` and `oxfmt --check`.
