# updateIssue against issues/update

Card [283](../done/283-shared-update-commands.md) set the two ways to update a plain issue side by side (`TestIssueUpdateAnswers` and `TestIssueUpdateChoices`, `internal/server/issue_update_answers_test.go`). They differ where GitHub probably doesn't. Nothing here is captured but what is marked.

Both append all their events or none, as one request on the clock (card [284](../done/284-refused-updates-whole.md)).

**The order of the events**: `updateIssue` makes the edit, labels, assignees, milestone, state, type; `issues/update` the edit, type, milestone, labels, assignees, state. A timeline shows it. Neither order is captured for a request that asks for all of them.

**What only one refuses**:

- With issues turned off `issues/update` is a 410 (believed) and `updateIssue` works.
- A title of spaces is UNPROCESSABLE over GraphQL, and accepted over REST.
- Facets without triage are dropped over REST and FORBIDDEN over GraphQL, though `createIssue` drops them.

Settle the order, and the first two of what only one refuses, and updating an issue can be one command. The facets are each adapter's.
