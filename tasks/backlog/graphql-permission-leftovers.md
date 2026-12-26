# What the comparison of permissions left

`TestFieldsAskWhatRESTAsks` (card 328) names the REST operation behind each GraphQL field and type. Left with a reason, and worth another look:

- **Merge queues.** `Repository.mergeQueue`, a `MergeQueue` and its entries ask for nothing but to see the repository. An App has a permission for them, `merge_queues`, and no page says what asks for it. An entry's pull request and commits do ask.
- **`Repository.hasVulnerabilityAlertsEnabled`** asks for nothing. REST's `repos/check-vulnerability-alerts` asks for `administration`, and isn't served.
- **`isSecurityPolicyEnabled` and its neighbours** say whether a private repository has a file, though never what is in it. REST's community profile, which isn't served, asks for `contents`.
- **REST's `repos/list-teams`** asks for `administration=read` on its page (read 2026-12-27), and for metadata in the operations table.
- **Searches.** `search/issues-and-pull-requests` takes no permission, and the twin counts and lists issues to a token without `issues` or `pull_requests` over REST. Over GraphQL it counts them, and refuses the nodes. Commits are left out by `contents` since card 328.
- **Actions over GraphQL** ask for `checks`, and over REST for `actions` (card 146).

And to capture, with an App that has `pull_requests: read` alone on a private repository ([github-app-auth](github-app-auth.md)): `mergeCommit { oid }`, a review's `commit { oid }`, `commits { nodes { commit { message tree { oid } } } }`, `defaultBranchRef { name target { oid } }`, `object(expression:)` of what is there and what isn't, and the type and path of each error. The same on a public repository, with its REST reads.
