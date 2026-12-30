# 071: Search users and repositories

Depends on: 068, 069

## Goal

`GET /search/users` and `GET /search/repositories` answer milestone 1's queries from the projection, with GitHub's qualifiers, sorts, caps and `incomplete_results`. GraphQL's `Query.search` isn't in milestone 1's list.

## Context

- Recorded in `org-users`, both versions: `search/users` and `search/repos` as each persona, with the queries in `scripts/capture/org-users.sh`.
- [Milestone scopes](../../docs/milestones-scope.md#milestone-1-organisations-and-users): the search service lags writes, and that lag is a declared nothing-to-fix cause. The twin is consistent by default; lag is a toggle ([consistency](../../docs/consistency.md)).
- [Rate limits](../../docs/rate-limits.md): search has its own budget.
- Search caps (1,000 results) and qualifier syntax are from GitHub's docs: believed until recorded.

## In scope

- A query parser for the qualifiers the recordings and the docs' common cases use: `user:`, `org:`, `repo:`, `in:name,description,login,email`, `is:public|private`, `fork:true|only`, `archived:`, `stars:`, `followers:`, `repos:`, `type:user|org`, `created:`, `pushed:`, `language:` (with the repository's language as the twin has it), ranges and dates. An unknown or unsupported qualifier is a "not implemented" error in GitHub's 422 shape, never silently ignored.
- Visibility: private repositories only to viewers who can read them; sorts (`best match` as a believed rule, `stars`, `forks`, `updated`, `followers`, `repositories`, `joined`) with ID as the tie-break; `total_count`, `incomplete_results`, the 1,000-result cap, `per_page` cap, `Link` headers; `text-match` media type as not implemented unless recorded.
- A search-lag toggle in `/_twin/consistency`, and its declared cause, if the recordings show lag.

## Out of scope

- Code, topic, issue and commit search (other milestones, or out). GraphQL's `search` (not in milestone 1's scope list).

## Done when

- [ ] Both operations are implemented in both versions and match `org-users`, with best-match ordering declared where it can't be matched.
- [ ] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-08, offline from `captures/` (`org-users`, both versions) and the specs. Nothing new was recorded. The captured answers are `q=ghtwin in:login`, `q=ghtwin-alpha`, `q=org:ghtwin-lab`, `q=org:ghtwin-lab sandbox` and no `q`, each as every persona and anonymously. Everything else is believed from GitHub's docs and description, and is labelled `believed` in the code.

- **Syntax** (`internal/github/search`, new package: `query.go`, `repos.go`, `users.go`). The tokenizer is quote-aware, a leading `-` negates, and `key:value` is a qualifier. Terms match whole words, contiguous and in order, case-folded (believed: `sand` does not find `sandbox`). Ranges cover `n`, `>`, `>=`, `<`, `<=`, `a..b` and `*`. Dates are a UTC day, or a second with an offset. `q` longer than 256 characters is a 422 (believed).
  - Repositories: `user:`, `org:`, `repo:` (OR'd together, not negatable); `in:name,description,topics`; `fork:true|only` (forks are left out by default); `is:public|private`; `archived:`; `topic:`; `stars:`, `forks:`, `size:`, `topics:`; `created:`, `pushed:`.
  - Users: `in:login,name,email`; `type:user|org`; `repos:` (public); `followers:`; `created:`; `location:`; `fullname:`.
  - Sorts: `stars`, `forks`, `updated`, `followers`, `repositories` and `joined`. The ID is the tie-break, in the sort's direction.
- **Not implemented** (the twin's 501, never a silent empty result). This covers `language:`, because the twin has no repository language: the card said to use the twin's language, but that is always null and would silently return nothing. It also covers `in:readme`, `is:internal`, `fork:false`, `license:`, `mirror:`, `sort=help-wanted-issues`, AND/OR/NOT, an unclosed quote, a malformed range or date, `org:` naming a user, and any other qualifier. The `text-match` media type is not implemented either (no recording).
- **REST** (`service_search.go`).
  - Visibility: repositories come from `orgproj.SearchableRepos(ctx, v)`, which is `VisibleRepos`. Each item is built by `repoObj`, the organisation list's representation, so a viewer never sees a repository or field they couldn't read on the lists. A `user:`, `org:` or `repo:` scope that doesn't exist, or that the viewer can't see, is GitHub's 422 "cannot be searched" (believed). Users come from `SearchableAccounts` (no bots).
  - Bodies: `total_count` counts every match, `incomplete_results` is always false and `score` is always `1.0`. Each body is written past the encoder so `1.0` stays a float, after `decodeInto` checks it against the generated type.
  - The cap: items stop at 1,000. A page starting at 1,000 or later is a 422 (believed), and `Link` stops at the cap.
  - Headers (captured): `no-cache`, no ETag, and Vary from the viewer (anonymous: `accept-ranges: bytes`). `X-Accepted-OAuth-Scopes` is empty, but `repo` on the missing-`q` 422 (the new `exchange.acceptedScopes`).
  - Budget: search spends `ratelimit.Search` (30 a minute, 10 anonymously). `Raised()` raises search too.
- **Codegen.** Two overlay additions:
  - a new form, `set property dropped-in=version`, deletes a property from one version's description;
  - `repo-search-result-item has_downloads dropped-in=2026-03-10`: the 2026 description requires `has_downloads`, but GitHub's 2026 items lack it.

  See [REST codegen](../../docs/rest-codegen.md).

- **Search lag.** No toggle: no recording shows lag. `scripts/capture/search.sh` stars a repository, then searches at once and after 5 s and 35 s. It is deferred to [search-extras](../backlog/search-extras.md).
- **Replay.**
  - `shareMoment` treats an equal `score` as a tie, so best-match order is a tie-order divergence.
  - New declarations (`declarations_071_search.go`):
    - `causeBestMatch` (nothing to fix: GitHub's order among equal scores follows no rule the captures show; the twin's order is the ID, ascending);
    - `causeStorageSize` on the items' `size`;
    - `causeFlagged`: GitHub hides the flagged charlie from user search and refuses charlie's repository searches with a 422 "User flagged as spammy." The twin doesn't model flagging;
    - `causeDocsVersionID` (fixable, new backlog card [normalise-docs-urls](../backlog/normalise-docs-urls.md)): the normaliser read the `3` in `docs.github.com/v3/search` as GitHub's account 3.
- **Agreement.** Both operations are in `restUnmatched`: GraphQL's `Query.search` is outside milestone 1, and REST's tests cover them. The card doesn't change what the suite selects, samples or skips. Mutants: run by the orchestrator after merge.
- **Docs.** [REST organisation: search](../../docs/rest-organisation.md#search), [projection](../../docs/state.md#search), [rate limits](../../docs/rate-limits.md), [fidelity](../../docs/fidelity.md) and [raw captures](../../docs/raw-captures.md).
- **For the test org.** Run `scripts/capture/search.sh` (new; it reads, except for one star by alpha that it takes back). It confirms or corrects:
  - the qualifiers and their ranges and dates;
  - the sorts, their `order` and tie-break;
  - `per_page`, `Link`, the 1,000-result cap and its 422;
  - every 422's wording, and the scope that doesn't exist or can't be seen;
  - whether the unsupported qualifiers are 422s or are ignored;
  - prefix matching;
  - `text-match`;
  - the lag.
- **Checks.** The branch was rebased onto 081 (Apps). The conflicts were in `overlay.txt` and `problem.go`, and both sides were kept; `omitted_gen.go` was regenerated. Search's lines were added to 081's `accepted_permissions.txt` (no permission, believed). The cut is now `searchPage`, which reuses 081's `window`.

  `mise run verify` passes. `mise run fidelity`: 0 unexplained, total 78.1%, `org-users` 98.9%. Milestone 1:
  - REST 108 of 139 implemented, recorded 93 (`2022-11-28`) and 84 (`2026-03-10`);
  - GraphQL 332 of 501 fields, 8 of 19 mutations;
  - values 153,815 of 155,468 matched, 8 not implemented, 404 fixable, 1,241 nothing to fix, 0 unexplained;
  - not MET.

  Before (main at 081): REST 106, values 148,284 of 155,594 matched, 396 fixable, 735 nothing to fix.

**Security fix** (2026-12-08, H3 of the security review of card 081): repository search with an installation token narrowed to some repositories found private ones outside them (`search/repositories` wasn't in REST's list of narrowed operations). `SearchableRepos` now reads as the token (`orgproj.AccessKey`), so search finds only what the token reaches: its installation's organisation, narrowed as it was (believed). GraphQL's `Query.search` will get the same from the same read.

For later cards:

- **GraphQL `Query.search`** (not milestone 1; [search-extras](../backlog/search-extras.md)): `internal/github/search` parses and matches independently of REST, and `orgproj.SearchableRepos` and `SearchableAccounts` give the rows.
- **Cards 082 and 083:** nothing changes. Search is REST only.
