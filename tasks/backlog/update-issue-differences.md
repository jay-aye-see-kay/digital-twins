# updateIssue against issues/update

Card [283](../done/283-shared-update-commands.md) set the two ways to update a plain issue side by side (`TestIssueUpdateAnswers` and `TestIssueUpdateChoices`, `internal/server/issue_update_answers_test.go`). They differ where GitHub probably doesn't. Nothing here is captured but what is marked.

**Looks like a bug: a refused `updateIssue` changes the issue.** Its events are appended one at a time (`issueWrites`), so those before the refused one stay:

- bob sends `title: "Mine", labelIds: [feature], assigneeIds: [erin], state: CLOSED`, and erin can't be assigned. He gets FORBIDDEN, and the issue is retitled and relabelled.
- dana, the author without triage, sends a title, a label and a state: FORBIDDEN, and the issue is retitled.
- a type that is turned off, with a state: `NOT_IMPLEMENTED`, and the issue is closed.

REST's `issues/update` and GraphQL's own `updatePullRequest` append all or none. For the same reason one `updateIssue` moves a step clock once for each event, not once for the request, and `updatedAt` ends seconds later. `issueWrites` also appends for the label and assignee mutations.

**The order of the events**: `updateIssue` makes the edit, labels, assignees, milestone, state, type; `issues/update` the edit, type, milestone, labels, assignees, state. A timeline shows it. Neither order is captured for a request that asks for all of them.

**What only one refuses**:

- With issues turned off `issues/update` is a 410 (believed) and `updateIssue` works.
- A title of spaces is UNPROCESSABLE over GraphQL, and accepted over REST.
- Facets without triage are dropped over REST and FORBIDDEN over GraphQL, though `createIssue` drops them.

Settle the first two and updating an issue can be one command, `updateIssue` appending through `r.appender`. The third is each adapter's.
