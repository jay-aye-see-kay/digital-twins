# 349: Nothing private through what is public

Depends on: 346

## Goal

An App's token reads of a private repository what its permissions give it, by every way there is, and a public repository's page never shows it more.

## Context

A review of cards 345 and 346 found that 346's public reads are decided by the repository in the address alone. An App without `issues`, installed where a private repository is, gets a private issue's title and body from a public issue's `sub_issues` and `dependencies/blocked_by`, and its title from `timeline` and `events`; GraphQL refuses the nodes but counts them (`subIssues.totalCount`, `blockedBy.totalCount`). Somebody who can't see the repository gets empty lists. Older than both: `GET /search/issues` gives such an App a private repository's issues and pull requests whole, and GraphQL's `search` counts them, so that the words of a body can be tried one by one.

Where: `publicly` in `internal/github/rest/apps_auth.go`, `service_sub_issue.go`, `service_issue_events.go`, `internal/projection/prproj/read_issue_links.go` (which filters by reach and not by permission), and `permissionless` for search in `internal/github/optable/issues.txt`.

## Done when

- [x] Another repository's issue, pull request, commit or check is shown in a public one's answer only if that repository is public or the token holds the permission; hidden as from somebody who can't see it, in lists, counts, parents, timelines and titles, in REST, GraphQL and the webhooks an App gets.
- [x] Search in both APIs leaves out, and doesn't count, what the token's permissions wouldn't read.
- [x] A test asks every served read as an App without a permission, in a world where public and private things are linked in every way the twin has, and looks for marked words of the private ones in the whole answer. It fails before the fix.
- [x] A closed pull request whose head is in its base already isn't reopened: refused by name, as opening it is.
- [x] The docs and `docs/releases/v0.0.9.md` say what changed. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**What an App's token is shown of a private repository is now its permissions' to say by every way that the test could find**, over REST, GraphQL and the App's webhooks. The rule and how sure it is: [what an App is shown](../../docs/server.md#apps), with [issues](../../docs/domain-issues.md#visibility) and their search.

**How it is decided.** What asks for one repository was refused already. What reaches others (a link, a list across repositories, a search) has nobody to refuse, so the projection's reads leave it out by the token's grant (`prproj/read_shown.go`), and lists, counts, parents, titles and events follow from one condition.

**The test**, `internal/github/hidden`. A world with public and private repositories linked every way the twin has, each private thing marked by a word. Nine Apps of one permission each, and one installed on the public repository alone, ask:

- every read in the operations table, with each value its path can have, private IDs and SHAs under public addresses included;
- every field that GraphQL serves, by crawling from the repositories, the organisation, a user, searches and each node ID;
- the webhooks they are sent as the world is made.

The whole answer is searched, headers and errors too. A token without a permission has also to be answered of what is public, byte for byte, as one that doesn't reach the private repositories: that finds the counts. What needs an argument that the test doesn't know fails by name, so a new operation or field can't be left out silently. The owner has to be shown every word, so that each is tried.

**The leaks it found**

- Named by the card: `sub_issues`, `dependencies/blocked_by`, `timeline`, `events`, `search/issues`, and the counts of `subIssues`, `blockedBy` and `search`.
- The same by neighbours: `parent`, `dependencies/blocking`, one event by its ID and a repository's events; `Issue.parent`, `blocking` and the links' events.
- **Closing references**: `closingIssuesReferences` and `closedByPullRequestsReferences` counted, and their nodes were refused.
- **`ClosedEvent.duplicateOf`**, once the original moved to a private repository.
- **`User.issues`, `pullRequests` and `issueComments`**, come to from a public issue's author, counted private ones; and **`User.issueComments` gave the text** of comments on private plain issues to an App with `pull_requests` alone.
- **`IssueType.issues(repositoryId:)`** counted a private repository's issues when the type came from a public one.
- **A private repository's merge queue**, with its branch's name and entries, took no permission.
- **The twin's own notice of a missing run** named a private workflow file, its jobs and the head's SHA beside a refusal (`node(id:)` of a pull request), and to an App with `statuses` or `issues` alone.
- Nothing in the webhooks, commit search, a commit that both repositories have, or a fork's.

**Reopening.** `pr_reopened` is refused where the base has the head already, by the check that opening makes, by name over `pulls/update`, `issues/update` and GraphQL ([the rule](../../docs/domain-pull-requests.md#merged-another-way)).

**Decisions**

- A hidden link is as for somebody who can't see the repository, so REST's events and timeline of a public issue with one are a 501 for such an App, as they were for that somebody.
- The summaries (`sub_issues_summary` and the other) still count every link, whoever asks, as was believed before; [what to capture](../backlog/graphql-permission-leftovers.md).
- REST's search shows a pull request to `issues` alone, as `issues/get` does; GraphQL's needs `pull_requests`.
- A merge queue takes any of `merge_queues`, `pull_requests` and `contents`, as no page says.
- `search/labels` takes metadata (documented), so it shows a private repository's labels to every App. Its row says so now, and the header with it.
- A repository's own webhook still has a linked private issue whole (W182): it isn't an App's.

**Assertions changed in tests there were**: none. Two lines of `rest-permissions.txt` went, as a merge queue asks before them.

**The agreement suite** selects, samples and skips what it did: no viewer, shard or mutant changed. No mutants were run.

`mise run verify`, `gen:check` and `contracts` exit 0, with main merged (348). Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed. The new test takes 75 seconds on two cores, and runs again whenever the projection or an API changes. Network: `gen:specs` and pages of docs.github.com.

**New in the backlog**: [the payload of a labelled pull request's milestone](../backlog/milestoned-label-schema.md) breaks GitHub's schema.

**Not covered**: what a write answers, a job's token (the same reads, by the same grant) and packages, whose REST operations take no App.

**Least sure of**: that GitHub leaves a private link out rather than refusing or redacting it; the summaries; and which permission a merge queue asks for.
