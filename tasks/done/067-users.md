# 067: Users

Depends on: 063

Needs test org: to confirm a user with profile fields set (every persona's are empty), and the hovercard for each `subject_type`. `org-writes.sh` sets a profile through `PATCH /user`.

## Goal

Milestone 1's user reads are served: a user by ID, the list of all users, the hovercard, the viewer's emails, and the GraphQL `User` fields, with the lab telling GitHub's first users so the GitHub-wide lists replay.

## Context

- Recorded in `org-users`, both versions: `users/get-by-id` (`/user/1` is `mojombo`), `users/list` (`/users?per_page=` from `mojombo`, and `since=` to the personas), `users/get-context-for-user` (the hovercard), `users/list-emails-for-authenticated-user` and `users/list-public-emails-for-authenticated-user` (each persona's own).
- `users/get-by-username` and `users/get-authenticated` are implemented. Their profile fields (`bio`, `company`, `location`, `blog`, `twitter_username`, `hireable`, `email`) come from `user_profile_changed` ([domain](../../docs/domain.md#actor)).
- `/users` and `/user/{id}` read all of GitHub. The lab world (`internal/fidelity/lab`, [fidelity](../../docs/fidelity.md#the-lab-world)) tells only `ghtwin-lab`'s actors. GitHub's first users are public, fixed records: tell the ones the recordings page through (`mojombo` and the rest of the first page, with their IDs), as a lab chapter, and say so in the chapter.
- Card 063 stops `per_page`, `page` and `since` from being normalised as IDs. `/user/1` stays an ID and binds once the lab tells user 1.

## In scope

- REST: `users/get-by-id`, `users/list` (ordered by ID, `since` exclusive, `Link` with `rel="next"` only, as recorded), `users/get-context-for-user` (the contexts GitHub gives without a `subject_type`, and with `subject_type`/`subject_id` for an organisation and a repository, believed from the docs), the two email lists (an `email_added` cause is not in scope: the emails are the persona's, told in the lab as `UserCreated` fields or a new `user_email_set` event, with `primary`, `verified` and `visibility` as recorded; noreply addresses derived from ID and login).
- GraphQL: `User.bio`, `bioHTML`, `company`, `companyHTML`, `location`, `websiteUrl`, `twitterUsername`, `pronouns`, `isHireable`, `isViewer`, `isEmployee`, `isBountyHunter`, `isCampusExpert`, `isDeveloperProgramMember`, `isGitHubStar` (constants false, documented), `userViewType`, `User.organization`, `User.repository`, `organizationVerifiedDomainEmails` (empty: no verified domains on Free, documented), `canReceiveOrganizationEmailsWhenNotificationsRestricted`, `UserEmailMetadata`. Add them to `fields.txt` and the agreement suite.
- [Base world](../../docs/base-world.md): give some `acme` users profile fields, so the agreement suite compares non-empty values.

## Out of scope

- Profile writes, keys, social accounts and status (card 080). Follows (cards 068, 079). Sponsors and pinned items (card 083).

## Done when

- [x] The five REST operations are implemented in both versions and match `org-users`.
- [x] The GraphQL `User` fields above are in `fields.txt` and compared by the agreement suite.
- [x] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done, with the email bodies and most of the hovercard believed: no capture had a `user:email` token, a subject other than an organisation, or a profile with fields set.

- **Model.** `user_profile_changed` gains `company`, `blog`, `twitter_username`, `pronouns` and `hireable` (beside name, email, bio and location; an empty change is invalid). The new `user_email_set` (`events_user.go`) adds or updates one address. Its rules: a primary address is verified, has `public` or `private` visibility and demotes the old primary; no other address has a visibility; noreply addresses can't be told. It bumps nothing (believed). The projection gains `profiles` and `emails` (`schema_user.go`). The Reader gains `Profile`, `AllAccounts`, `Emails` and `PublicEmails`, which derive `<id>+<login>@users.noreply.github.com`, and `UserOrg`. The story builder gains `User.Profile`, `PrimaryEmail` and `OtherEmail`.
- **REST.** The five operations are in `service_users.go`, with rules in [REST organisation](../../docs/rest-organisation.md):
  - `GET /user/{account_id}` is `GET /users/{user}` by ID, organisations included.
  - `GET /users` lists users and organisations by ID, without bots. The card said `Link` has `rel="next"` only, but the recordings also carry `rel="first"` as `<…/users{?since}>`, as `/organizations` does, so the twin sends both.
  - The hovercard gives "Member of @org", following `GET /user/orgs`' visibility, and "Joined GitHub this month". The capture showed the latter 5 days after sign-up across a month's end, so it is believed to mean 30 days, not the calendar month. An organisation subject is the same, filtered to that organisation. A repository subject adds "Owns this repository" (believed). The rest answers 501: issue and pull request subjects, two or more visible organisations, and an organisation's login. Backlog `hovercard-extras.md` covers them.
  - `GET /user/emails` gives a 404 without `user` or `user:email`, with `X-Accepted-OAuth-Scopes: user, user:email`. This was captured for every persona. `GET /user/public_emails` needs no scope (captured: `[]`, with an empty accepted-scopes header).
  - `publicUser` now takes the profile. `company`, `blog`, `twitter_username` and `hireable` left the constants.
- **GraphQL.** The card's User fields are in `fields.txt`, resolvers in `resolver_user.go`; see [GraphQL organisation](../../docs/graphql-organisation.md).
  - `bioHTML` and `companyHTML` render as `descriptionHTML` does, with the same `NOT_IMPLEMENTED` cases.
  - A `websiteUrl` without an http(s) scheme is `NOT_IMPLEMENTED`.
  - `userViewType` is `PUBLIC` and the programme flags are false.
  - `organizationVerifiedDomainEmails` is `[]` and `canReceive…` is false.
  - `UserEmailMetadata` is not added: the schema reaches it only through SAML/SCIM `ExternalIdentity` (Enterprise Cloud), as card 065 found for the invitation types.
- **Base world.** Profiles and emails are told after two-factor, last. Alice has every field and a public primary address plus a second verified one. Bob has some fields, `hireable` false and a private primary. Frank has a blog, a Twitter username, a private primary and an unverified old address. The seeds shifted.
- **Agreement.** `userCols` gains `bio`, `company`, `location`, `blog`↔`websiteUrl`, `twitter_username`, `hireable`↔`isHireable` and `user_view_type`↔`userViewType`. `restUnmatched` gains the five operations and `gqlUnmatched` the GraphQL-only User fields, each with a reason. The bump test gains a profile case and an email case. Selection, sampling and skips are unchanged, so no mutants were run.
- **Lab and replay.** The `org-users` chapter tells GitHub's first users at their recorded times: mojombo with his `GET /user/1` profile, then defunkt and pjhyett. It also tells the two strangers whose IDs fall right after alpha's (kijido, chassidysteerbat). `/users?since=362317377` is alpha's ID minus 1. To handle it, the normaliser gains `{{id:K:pred}}`, a numeric `since` one below a known ID, which bumps `RecordingVersion` to 7, and every recording was regenerated. Declarations, in `declarations_049_milestone1.go`:
  - `causeSmallNumber` is narrowed to `organization-roles/1`, read before user 1 is bound.
  - The new `causeFirstUsers` is nothing to fix: the lab doesn't tell mojombo's repositories, gists or follows.
  - `causeLegacyAccountNode` now covers user lists and `/user/1` (`MDQ6VXNlcjE=`).
  - `causeFlagged` covers charlie's hovercard 422s.
  - `causeWeakETag` gains three steps.
- **Docs.** [REST organisation](../../docs/rest-organisation.md), [GraphQL organisation](../../docs/graphql-organisation.md), [domain](../../docs/domain.md), [projection](../../docs/state.md), [base world](../../docs/base-world.md), [fidelity](../../docs/fidelity.md), [milestones scope](../../docs/milestones-scope.md) and [raw captures](../../docs/raw-captures.md).
- **Believed, not captured.** Each would be confirmed on a machine with the test org by:
  - `GET /user/emails` with a `user:email` token: the order, the noreply address, and the visibility of non-primary addresses;
  - `GET /user/public_emails` with a public primary address;
  - the hovercard with `subject_type=repository`, `issue` and `pull_request`, for a user in two organisations, and for an account older than a month (the 30 days);
  - a profile with every field set, through `PATCH /user` in `org-writes.sh`, read by REST and GraphQL, including `bioHTML`, `companyHTML` and `websiteUrl` for a blog without a scheme;
  - `User.organization` and `organizationVerifiedDomainEmails` as each viewer;
  - the anonymous 404 body of `GET /user/{account_id}`.
- **Fidelity, milestone 1:**
  - before: REST 35 of 139 implemented, GraphQL 145 of 501 fields; values 156,838 compared, 141,943 matched, 13,026 not implemented, 1,383 fixable, 486 nothing to fix, 0 unexplained;
  - after: REST 40 of 139 (recorded 93 in `2022-11-28`, 84 in `2026-03-10`), GraphQL 165 of 501 fields and 0 of 19 mutations; values 156,704 compared, 144,543 matched, 11,172 not implemented, 396 fixable, 593 nothing to fix, 0 unexplained;
  - `org-users` stands at 92.2%;
  - not MET.
- **Checks.** `mise run check` and `mise run verify` pass, `TestGhCLI` and `TestGhDifferential` included. `mise run fidelity` exits 0.
- **Review fixes.** An organisation subject's "Member of" is looked up directly (`Reader.UserOrg`), so it appears however many organisations the user is in; before, a subject org beyond the first two was dropped.

For later cards:

- Card 080 (profile writes) can tell `PATCH /user` as `user_profile_changed`, and the email writes and visibility as `user_email_set`.
- Card 068 (follows) models followers and following. Mojombo's counts stay under `causeFirstUsers` unless the lab tells his follows.
- Card 071 (user search) can use `Reader.AllAccounts`.
- Card 083 should know that `UserEmailMetadata` is unreachable.
- Any card that bumps `RecordingVersion` will conflict with version 7 here: regenerate the recordings after merging.
- The base world now ends with the profile events, so seeds that count events shifted again.
