# What the comparison of permissions left

`TestFieldsAskWhatRESTAsks` (card 328) names the REST operation behind each GraphQL field and type. Left with a reason, and worth another look:

- **Merge queues.** `Repository.mergeQueue`, a `MergeQueue` and its entries take any of `merge_queues`, `pull_requests` and `contents` since card 349. No page says what asks for the first. An entry's pull request and commits ask for their own.
- **`Repository.hasVulnerabilityAlertsEnabled`** asks for nothing. REST's `repos/check-vulnerability-alerts` asks for `administration`, and isn't served.
- **`isSecurityPolicyEnabled` and its neighbours** say whether a private repository has a file, though never what is in it. REST's community profile, which isn't served, asks for `contents`.
- **REST's `repos/list-teams`** asks for `administration=read` on its page (read 2026-12-27), and for metadata in the operations table.
- **The summaries** of a public issue (`sub_issues_summary`, `issue_dependencies_summary`) count its links to private issues, and say whether those are closed, to whoever reads it. Whether GitHub's do isn't known.
- **A repository's own webhook** has the other issue of a link whole, a private one too, as it is read for as the owner ([W182](../../docs/webhooks.md#open-questions)).
- **Actions over GraphQL** ask for `checks`, and over REST for `actions` (card 146).

And to capture, with an App that has `pull_requests: read` alone on a private repository ([github-app-auth](github-app-auth.md)): `mergeCommit { oid }`, a review's `commit { oid }`, `commits { nodes { commit { message tree { oid } } } }`, `defaultBranchRef { name target { oid } }`, `object(expression:)` of what is there and what isn't, and the type and path of each error. The same on a public repository, with its REST reads.

With an App without `issues`, on a public issue that has a private sub-issue, parent and blocker: the four lists over REST, its timeline and events, its summaries, `subIssues { totalCount nodes { title } }`, `parent`, and `search/issues` for a word of the private one's title, over both APIs. The same as nobody, and with `issues: read`.
