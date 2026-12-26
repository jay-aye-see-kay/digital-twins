# 328: GraphQL asks for contents, and a merge commit can be pushed

Depends on: none

## Goal

An App's token that may not read a repository's contents can't read them over GraphQL either, and a push that git takes isn't refused by the twin.

## Context

Both were found reviewing card 325 and are older than it. A token with `permissions: {}`, and the base world's CI App, read a private repository's file text and history through `object(expression:)`, where REST answers 403 and git refuses. And merging another branch into an open pull request's head and pushing the merge was refused with `invalid git object: tree …`, for a person too; the cause isn't traced.

## In scope

- Every GraphQL field that shows what REST guards by `contents`, by the table the twin has of permissions: text, trees, commits and history, blame, comparisons, refs, releases' tags, `mergeCommit` and the rest. What a refusal looks like (`null` with an error, which type) from GitHub's documentation, else believed. Public repositories as REST has them.
- The same comparison for the other permissions, as a test over the two tables: a field whose REST counterpart needs a permission and that asks for none is named, and either fixed or listed with its reason.
- The push: the cause, the fix, and a test with real git of merges into a head: two parents, an octopus, a merge that changes nothing, submodules, a file mode changed, and a criss-cross.

## Out of scope

- Users' tokens and their scopes. New GraphQL fields.

## Done when

- [x] An App or a job without `contents` gets the same answer to "may I read this" from REST, GraphQL and git, in a table test over public and private repositories.
- [x] No recording changes; where one speaks to it, it wins.
- [x] Each of those merges pushes, and reads the same as in git.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**An App's token, or a workflow job's, that may not read a private repository's contents gets no more of them from GraphQL than from REST or git**, and a public repository's all three show. The rules and how sure each is: [who may read it](../../docs/domain-git.md#who-may-read-it). **What git merges into a pull request's head can be pushed**: [pushes](../../docs/git.md#pushes).

**The push, traced.** The twin writes each open pull request's test merge into the bare repository, which no event brought. A merge of the base into the head has the test merge's own tree. The push was read as "what git kept of it, less what the repository has", so that tree was left out twice: git doesn't keep an object it has on disk, and the twin counted the test merge's as the log's. So the event came without it, and the domain refused it. Old test merges stay on the disk, so one that no ref has any more did it too. Now `GitSnapshot` tells test merges apart (`TestMerges`), and what a push carries is whatever its new tips reach that the log hasn't got. No event that was taken before changes.

**The conditions, by test**

- `TestContentsAccess`: 26 things to read, by eight tokens (five of Apps, three of jobs), of a public and a private repository, over REST, GraphQL and git.
- `TestCommitSearchNeedsContents`: the one read of commits that asks for no permission.
- `TestPushMerges`: the six merges of the card, and the test merge itself, a commit on it and an old one's tree. Each reads the same over REST, GraphQL and in a clone, and a push after it is taken. Seven of the nine failed before; an octopus and `-s ours` didn't.
- `TestFieldsAskWhatRESTAsks`: the two tables of permissions, by [a list](../../internal/github/graphql/testdata/rest-permissions.txt) of which REST operation shows what each field and type does.

**What the comparison found besides contents**, now fixed: the counts of `Repository.issues`, `User.issues`, `Milestone.issues` and `IssueType.issues`; `Repository.milestones`, and a milestone by its ID; `pinnedIssues`; and a review request by its ID. Left with a reason each, in the list and in [the backlog](../backlog/graphql-permission-leftovers.md): merge queues above all.

**Decisions**

- **Public repositories: REST changed too.** It refused git data without `contents`, whatever the visibility, where git served it. Each operation's page says that no permission is needed for public resources, and a recording has a token read a public repository it wasn't given, by the operation whose page says the same (`org-apps` 010). So REST and GraphQL serve them. Issues, pull requests, checks and Actions say so as well, and are [refused still](../backlog/apps-public-reads.md): that is a card of its own.
- **By object, not by field**: a `Commit` that REST names by its SHA alone (`mergeCommit`, a review's, an event's) is refused whole, `oid` too. Believed.
- **Not refused**: a pull request's own commits, the head of a check suite, and a default branch's name, which REST shows without `contents`.
- **A refusal comes before the look-up**, so it doesn't tell what is there.
- **`repos/list-pull-requests-associated-with-commit`** asks for `pull_requests=read` in the operations table, as its page says and GraphQL does. It had `contents=read`.

**Assertions changed in tests there were**: `TestAppVerdictRefusals` doesn't ask GraphQL for a review's `commit` with a token narrowed away from `contents`, which is refused now. Nothing else.

**For later cards**

- A new GraphQL field that no line of `rest-permissions.txt` matches fails `TestFieldsAskWhatRESTAsks`, by name: add the REST operation that shows it. Git data under a new type goes in `contentsType`.
- A token with `pull_requests` alone that asks for `mergeCommit { oid }` or a review's `commit { oid }` in a private repository gets a `FORBIDDEN` beside its answer.
- `GitSnapshot.Commits` no longer has the test merges.

`mise run verify` and `mise run contracts` (237 of 237, with main merged) exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained); no recording changed. The agreement suite selects, samples and skips what it did, and no mutants were run. Network: pages of docs.github.com only.

**Least sure**: that GitHub refuses a whole `Commit` where REST has its SHA; that a refusal is the same for what isn't there; and that a search of commits leaves private repositories out, where its page only says that no permission is needed.
