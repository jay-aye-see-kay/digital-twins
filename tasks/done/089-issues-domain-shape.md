# 089: Plain issues and pull requests as one model

Depends on: none

Needs test org: no. The shape comes from the recordings that exist (`issues-rest`, `issues-graphql`, `issues`, `new-repos`) and GitHub's descriptions.

Shared files: `internal/eventlog/prdomain` (state and the facet events), `internal/projection/prproj` (the schema and every facet table), `internal/story`, the base world's seeds, `internal/github/rest/service_issue.go` and `rep_pr.go`, `internal/fidelity/declarations_dec02.go`, `docs/event-log.md`. Card 090 runs beside this one and touches none of them.

## Goal

A repository's issues and pull requests are one model with one number counter: a plain issue can be opened, its facets (labels, milestone, assignees, lock, comments, reactions) are the same rows a pull request's issue facet uses, and the REST reads the twin already serves (`issues/get`, `issues/list-for-repo`, the comment and reaction reads, labels on an issue) answer for plain issues as they do for pull requests. Every later milestone 2 card builds on this shape instead of inventing a piece of it.

## Context

- Today a pull request is the only issue: `prdomain`'s `repoState` holds `nextNumber` and `prs`, and every facet table in `prproj/schema.go` (`pull_labels`, `pull_assignees`, `issue_comments`, `reactions`) is keyed by `pull_id`. A number that isn't a pull request is a 404 ([REST pull requests: issues](../../docs/rest-pull-requests.md#issues)), and `causeNoIssues` declares `new-repos`' plain issue #1 (`declarations_dec02.go`, steps 68 to 75). The `issues-domain` backlog card is folded in here (card 088 deleted it): an `IssueOpened` event sharing the repository's number counter with pull requests, the issue representations without `pull_request`, labels, events and timeline.
- A pull request has two database IDs on GitHub: REST `GET /issues/{n}` for a PR gives an issue `id` that isn't the pull `id`, and the PR's `node_id` ([identifiers](../../docs/domain-pull-requests.md#identifiers)). The twin computes the issue ID as `ids.Child(seq, 1)` ([pull request events: identifiers](../../docs/pull-request-writes.md#identifiers)). A plain issue's node ID is `I_` with the repository's ID (decode one from `issues-graphql` to confirm the shape), its REST `id` from its event's sequence.
- The facet's causes are `pr_labeled`, `pr_unlabeled`, `pr_milestoned`, `pr_demilestoned`, `pr_assigned`, `pr_unassigned`, `pr_locked`, `pr_unlocked`, `issue_comment_*` and `reaction_*` with subject `pull_request` ([event types](../../docs/pull-request-writes.md#event-types)). Events are test fixtures, so renaming them means regenerating seeds and recordings' lab acts, not migrating.
- Milestone 1's write pattern is in [event log: the pieces every write uses](../../docs/writes.md#the-pieces-every-write-uses), [server: Apps](../../docs/server.md#apps) (`botWrites`, `mutationWrites`, `accepted_permissions.txt`), [projection: viewer-dependent reads](../../docs/state.md) (`orgproj.AccessKey`) and [API agreement: writes](../../docs/api-agreement.md#writes). The event log's table lacks the Apps tables and the `AccessKey` rule for new reads.

## In scope

- **Decide the shape and write it down** in a new `docs/domain-issues.md` (linked from AGENTS.md and from [domain-pull-requests](../../docs/domain-pull-requests.md)): the issue entity and its causes, what a pull request adds on top, the number counter, identifiers, visibility, `updatedAt` bumps for plain issues as far as the captures show, REST against GraphQL, and open questions. The recommended shape, which this card may change with its reasons:
  - **Domain.** Issues stay in `prdomain`, which owns the per-repository counter (one domain, so no cross-domain counter). `issue_opened` (title, body, and the facets GitHub's create takes: labels, assignees, milestone; `type` from card 090 once it is in) takes the next number, as `pr_opened` does. `issue_edited`, `issue_closed` (with `state_reason`: `completed`, `not_planned`, `duplicate`, and `duplicate_of`), `issue_reopened` follow. The facet causes become issue-level, named `issue_labeled`, `issue_unlabeled`, `issue_milestoned`, `issue_demilestoned`, `issue_assigned`, `issue_unassigned`, `issue_locked`, `issue_unlocked`, and name a number that may be a plain issue or a pull request, so later cards write each facet once. A reaction's subject `pull_request` becomes `issue`. Put the new events in `events_issue.go`, so later cards add theirs in files of their own.
  - **Projection.** An `issues` table with one row per number (plain issue or a pull request's issue facet): its issue ID, number, author, title, body, state, `state_reason`, lock, milestone, timestamps and the closer. `pulls` keeps what only a pull request has, joined by number or issue ID. `pull_labels` and `pull_assignees` become `issue_labels` and `issue_assignees`, and `issue_comments` and `reactions` reference the issue. The bump system and `updated_at` work on the issue row, so the pull request rules keep their answers. New tables later cards add go in schema files of their own (`schema_<thing>.go`, as `orgproj/schema_invitation.go`).
  - **Reads.** `prproj.Reader.Issue(ctx, viewer, repo, number)` and an issue list, bound to `orgproj.AccessKey`, returning a plain issue or a pull request's facet, so cards 091 and 092 build REST and GraphQL on the same reads in parallel.
- **The story builder**: `w.Repo(...).Issue(n).By(...)` with the facet methods the `PR` builder has, and the base world gains a few plain issues interleaved with its pull requests (numbers shared), so every later card's agreement tests have plain issues to compare. Regenerate the seeds (`mise run gen`).
- **The existing REST reads serve plain issues**: `issues/get`, `issues/list-for-repo` (plain issues and pull requests together, with the filters it has now), `issues/list-comments`, `issues/get-comment`, `issues/list-comments-for-repo`, `reactions/list-for-issue`, `reactions/list-for-issue-comment`, `issues/list-labels-for-repo`, `issues/get-label`, with a plain issue's body as `issues-rest` records it (no `pull_request`; `state_reason`, `closed_by`, `sub_issues_summary`, `issue_dependencies_summary`, `type`, `pinned_comment`, `issue_field_values` from the model or as constants the later cards replace, each named in the doc).
- **The write pattern, written down where the cards will look**: add rows to [event log's table](../../docs/writes.md#the-pieces-every-write-uses) for `botWrites` (`rest/apps_auth.go`) and `mutationWrites` (`graphql/mutation.go`), `accepted_permissions.txt` and GraphQL's `fieldPermissions` and `typePermissions` (`graphql/apps.go`), and the rule that any new SQL read through `ViewerJoin` binds `orgproj.AccessKey(ctx, v)`, not the login (nothing enforces it, so review checks it).
- **The parallel-work note**, in `docs/domain-issues.md`: each later card puts its REST handlers in `service_issue_<thing>.go`, its mutations in `graphql/mutation_issue_<thing>.go`, its resolvers in `resolver_issue_<thing>.go`, its agreement tests in `writes_issue_<thing>_test.go`, its replay declarations in `declarations_NNN_<thing>.go` (its function listed in `Declarations()` before `milestone2Declarations()`, since the first match wins and `causeM2` stays the blanket until card 103 removes it), and its lines in the union-merged lists (`operations.txt`, both `fields.txt`, `accepted_scopes.txt`, `accepted_permissions.txt`) as a block of its own, so two cards in flight touch separate blocks.
- `new-repos`: tell plain issue #1 with `issue_opened` and its labels in the lab, so steps 68 to 75 narrow to what is still unimplemented (events and the timeline, card 099).

## Out of scope

- Any new REST operation or GraphQL field (cards 090 onward). Transfer and delete (card 092). Events and the timeline (cards 099, 100).

## Done when

- [ ] `docs/domain-issues.md` says where plain issues live, how they share the counter and the facet tables with pull requests, and the file layout for the later cards.
- [ ] A seeded plain issue is served by the nine REST reads above, a pull request's answers are unchanged (every pull request scenario replays with no new divergence), and the agreement suite passes with the base world's plain issues in.
- [ ] The event log's table lists the Apps tables and the `AccessKey` rule.
- [ ] No new unexplained divergence in any scenario, and `mise run verify` passes.

## Outcome

Done 2026-12-09. Plain issues and pull requests are one model: `prdomain` keeps one number counter per repository for both, a pull request embeds its issue, and the projection's `issues` table holds one row per number, with `pulls.id` behind a pull request's (`issues.pull_id`). [docs/domain-issues.md](../../docs/domain-issues.md) covers the shape, the causes, the identifiers, visibility, `updatedAt`, a plain issue's REST body field by field, the open questions and the file layout for parallel work.

- **Events.** `issue_opened`, `issue_edited`, `issue_closed` (reason, `duplicate_of`) and `issue_reopened` are in `prdomain/events_issue.go`. The facet events are renamed `issue_labeled` … `issue_unlocked`, and a reaction's subject `pull_request` is now `issue`. Every seed, story, lab act, agreement change step and test was regenerated or renamed. Payload decoding refuses the old names, so none were missed. `issue_edited`, `issue_closed` and `issue_reopened` act on plain issues only; pull requests keep `pr_edited`, `pr_closed` and `pr_reopened`.
- **Projection.** `issues` now has the issue-level columns that used to be on `pulls`: author, title, body, state, `state_reason`, lock, milestone, timestamps, closer and counts. `pull_labels` and `pull_assignees` became `issue_labels` and `issue_assignees`. `issue_comments` and `reactions` now hold `issue_id`. Bumps, counts and `total_comments` work on the issue row. Pull request answers are unchanged.
- **Reads.** `Reader.Issue`, `IssueByID` and `Issues` return a plain issue or a pull request's facet. Labels, assignees, comments and reactions take an issue ID (`PullRef.IssueID()` for a pull request). `PullIssueComments` is now `IssueCommentsOf`.
- **Story and base world.** `RepoRef.OpenIssue(...)` and `RepoRef.Issue(n).By(...)` have the facet methods plus `Edit`, `Close`, `CloseAsDuplicate` and `Reopen`. There are three plain issues: `acme/api#13` (erin's, closed as completed), `acme/api#14` (dana's, open) and `acme/ops#4` (tom's, private, not planned). They are told among the last pull requests and numbered after each repository's last pull request, so no pull request's number changed. This is a conservative reading of "interleaved": they are interleaved in time, not inside a repository's numbering.
- **REST.** The nine reads serve plain issues. A plain issue has no `pull_request` or `draft`, and has `sub_issues_summary` and `issue_dependencies_summary` (zeros), `status` (derived: closed follows the reason; open is Todo with an assignee and Backlog without, which is believed), `pinned_comment` null, `type` null and `issue_field_values` `[]`. These are added to fields.txt in their own block and set in constants.go. Its `state_reason` and `closed_by` are modelled. An issue an App's bot opened is not implemented. `open_issues` and milestone counts include plain issues.
- **GraphQL.** It serves no plain issue yet (card 093). `IssueComment.pullRequest` is null on a plain issue's comment.
- **Apps (believed).** An installation token without `issues=read` gets a 403 on a plain issue's comments and on `get-comment`. `list-comments-for-repo` leaves those comments out (`CommentQuery.PullsOnly`), and GraphQL's `node(id:)` doesn't find one.
- **Docs.** docs/event-log.md's table gains rows for `botWrites`, `mutationWrites`, `accepted_permissions.txt`, `fieldPermissions`/`typePermissions` and the `AccessKey` rule. The event renames are updated in docs/domain-pull-requests.md and docs/pull-request-events.md, the cast in docs/base-world.md, and AGENTS.md links the new doc.
- **Lab.** `new-repos` now tells plain issue #1 with its labels. `causeNoIssues` is narrowed to steps 74 and 75 (events and timeline, card 099). Step 073's label-deletion bump is declared under card 033's `causeLabelBumpLag`: GitHub's delayed bump landed before the lab's 10 s delay, the same cause as on `pr-bumps`.
- **Agreement.** No change to what the suite selects, samples or skips. The cast lists plain issues (`cast.issues`), but no entity uses them yet. The REST repository issue and issue-comment lists drop plain issues' rows through a declared difference (`plainIssuesRESTOnly`) until card 093 compares them with GraphQL. The bump test gains a REST-only "issue" subject and cases for the four new events.
- **Deferred.** Changing a closed issue's reason (card 091). `has_issues: false` (an open question). Delete renumbering: `nextNumber` is `MAX(number) + 1`, which card 092 must revisit.
- **Fidelity.** Every scenario but new-repos is unchanged. new-repos goes from 83.9% (1,090 diverged) to 87.6% (839 diverged). The total is 78.3% with 115,035 diverged (main: 115,286) and 0 unexplained. Milestone 2's block:

```
  2 Issues: not met
      REST operations   65 in scope: 9 implemented, recorded 65 in 2022-11-28, 64 in 2026-03-10
      GraphQL           563 fields in scope, 67 implemented; 38 mutations, 0 implemented
      values            86931 compared: 16805 matched, 0 not implemented, 70122 fixable, 4 nothing to fix, 0 unexplained
      of which writes   23167 compared: 9197 matched (39.7%)
```

- **Mutants:** run by the orchestrator at the end.
