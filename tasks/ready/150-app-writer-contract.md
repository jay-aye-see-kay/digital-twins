# 150: Map installation writes and evidence

Depends on: 081, 140, 143

## Goal

Give each supported PR automation operation an explicit contract before enabling bot writes.

## Context

Start from `botWrites` in `internal/github/rest/apps_auth.go`, `mutationWrites` in `internal/github/graphql/mutation.go`, `auth.MayWrite`, [App auth](../done/081-apps.md) and [PR rules](../../docs/domain-pull-requests.md).

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Create `docs/app-writers.md`. Map marker comments, reviews, inline threads and resolution to both REST versions and GraphQL where equivalents exist. List existing check operations as controls. Use pinned specs, accepted permissions and [GitHub’s permission table](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps); distinguish documented requirements from inferred GraphQL rules.
- Separate installation reach and token permissions, actor ownership, and downstream review consequences. Record alternative grants for PR conversation comments versus plain issues, explicit refusal paths, and unresolved questions including P21.
- Record the blocked writer persona, evidence categories and a synthetic consumer scenario. Map every row to cards 151–158. Flag team-requested reviews and uncertain bot eligibility explicitly.

## Out of scope

Enabling writes, collecting recordings, user-to-server tokens or general App administration.

## Done when

- [ ] Every operation has a source or an explicit unknown, expected success/refusal, observable read-back and an owning card.
- [ ] An agent can pick up 151–157 without live accounts or private context. Existing human rules and measurement denominators stay intact.
