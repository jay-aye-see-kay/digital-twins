# 273: Pull request and search extras the pinned specs settle

## Goal

Serve what the pinned specs and docs settle without a capture from the backlog notes `search-extras.md`, `hovercard-extras.md`, `pr-draft-transitions.md`, `archived-pull-requests.md` and `issue-write-unknowns.md`.

## Context

Each note lists writes, inputs or effects refused by name today. Some need evidence the twin doesn't have: those stay refused. Cards 270 and 272 did the same for reads and organisation writes.

## In scope

- For each item in those five notes: serve it over both APIs where both have it, with its webhook and events-feed effects where the catalogue has them, if the pinned description or schema and GitHub's docs settle its behaviour (believed, with its source); otherwise leave it refused and say why in the note.
- The agreement suite's coverage for what is newly served, as earlier cards did.
- Cut each note to what is left, or delete it when nothing is.

## Done when

- [x] Each item is served or still refused by name with its reason in the note; a workflow test as a consumer and a [contract](../../docs/contracts.md) row for what is served.
- [x] The home docs say what is built, how sure we are, and the open questions.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

Search is where the pinned specs and docs settle something: five things are served there, all believed. Nothing in the other four notes could be, and each now says why.

**Served**

- **GraphQL's `search(type: REPOSITORY)` and `search(type: USER)`**, over the rows and by the syntax of REST's `search/repositories` and `search/users`: [search over GraphQL](../../docs/rest-organisation.md#search-over-graphql). `gh repo list` with a filter uses the first.
- **`NOT` before a word**, in every search but the label search, which refuses any negated word.
- **`template:` and `mirror:`** on repositories.
- **`sort:` in a repository or user query**, with the sort parameter's names, as the issue search had. It is GraphQL's only way to sort.
- Tests: `TestConsumerListsAnOrganisationsTemplates` (the contract), `TestSearchRepositories` and `TestSearchUsers` in `internal/github/graphql`, `TestNotNegatesAWord`, `TestTemplatesAndMirrors`, and more cases in the parser's and REST's.

These are reads, so there are no webhook or events-feed effects.

**Now refused by name, where it was a 422**: `user:@me` in a repository search, which was looked up as a login. Over GraphQL it would have been a silent empty list.

**Refused, and why**

- Search: `AND`, `OR`, `good-first-issues:`, `help-wanted-issues:`, `license:`, `language:`, `in:readme`, `is:sponsorable`, `text-match`, the `DISCUSSION` and `ISSUE_*` types, and a flagged viewer's GraphQL repository search: [the note](../backlog/search-extras.md) has each reason.
- Hovercards for issue and pull request subjects, several organisations or an organisation's login: the description gives no context or sentence for them.
- Draft transitions: the schema says nothing of a redundant toggle, a closed pull request, an archived repository or a blocked viewer.
- `archivePullRequest` and `unarchivePullRequest`: the schema says archiving closes, and only hints that it locks; the events, webhooks and visibility aren't said, and no field reads the flag back.
- The issue write unknowns are things GitHub was recorded doing that no document explains, so there was nothing to serve.

**Agreement suite: its selection changed.** Two new entities in the shard `social` (`search_entities.go`), compared as every viewer, in the base world and after each change: `search repositories` (3 queries; best match, `stars` both ways, `forks` and `updated` descending) and `search users` (2 queries; best match, `followers` both ways, `repositories` and `joined` descending). One new declared difference, an organisation's missing `isSiteAdmin`. `search/repos` and `search/users` left the list of operations nothing compares. Nothing else it selects, samples or skips changed, and the mutation gate has no mutant for these yet.

**Baseline**: unchanged. No recording asks for what is newly served, so none of this is recorded evidence. No recording or declaration changed.
