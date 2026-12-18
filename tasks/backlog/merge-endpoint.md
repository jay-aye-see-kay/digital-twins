# Merge endpoint: captures still missing

`PUT /repos/{o}/{r}/pulls/{n}/merge` is served since card [120](../done/120-rest-pull-merge.md) from merge-ok's and merge-gate's captures ([REST pull requests](../../docs/rest-pull-requests.md#writes)). These cases answer a named 501 until GitHub's answer is captured in the test org:

- A reader's and a non-member's merge, on a public and a private repository (403 or 404, and the message).
- A closed pull request and a draft (405? the messages).
- Merging a merged pull request again with a `sha` (the old head, another) or a different `merge_method`.
- A deleted head branch; a method the repository disallows (with [merge-method-settings](merge-method-settings.md)).
- The review rule needing two approvals (the plural wording `prdomain.MergeRefusal` believes).
- An archived repository (the 403 the other writes give is believed).
- `commit_message` and `commit_title` on a rebase (ignored?).
- An installation token's merge (its `merged_by`, the App's bot).
