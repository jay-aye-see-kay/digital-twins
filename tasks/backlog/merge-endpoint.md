# Merge endpoint: captures still missing

`PUT /repos/{o}/{r}/pulls/{n}/merge` is served since card [120](../done/120-rest-pull-merge.md) from merge-ok's and merge-gate's captures ([REST pull requests](../../docs/rest-pull-requests.md#writes)). These cases answer a named 501 until GitHub's answer is captured in the test org:

- A reader's and a non-member's merge, on a public and a private repository (403 or 404, and the message).
- A closed pull request and a draft (405? the messages).
- Merging a merged pull request again with a `sha` (the old head, another) or a different `merge_method`.
- A deleted head branch.
- A method the repository disallows (card [133](../done/133-merge-method-settings.md) believes 405 "Merge commits are not allowed on this repository.", "Squash merges …", "Rebase merges …"), and over GraphQL's `mergePullRequest` (believed `UNPROCESSABLE` with the same words); where it falls among the other refusals (believed after the async check, before conflicts and the review rule).
- `repos/update` and `repos/create-in-org` leaving no merge method on (believed 422 "Validation Failed" with a `custom` error on `allow_merge_commit`, "You must select at least one option for merging pull requests."; "Repository creation failed." on a create).
- A merge with no `commit_title` or `commit_message` under each commit setting: `merge_commit_title: PR_TITLE` (believed "Title (#N)"), `merge_commit_message` `PR_TITLE`, `PR_BODY` and `BLANK`; a squash under `squash_merge_commit_title: PR_TITLE` and `squash_merge_commit_message` `COMMIT_MESSAGES` with one commit and several, `PR_BODY` and `BLANK`; an empty description under `PR_BODY`.
- A merge with `delete_branch_on_merge` on (card [133b](../done/133b-delete-branch-on-merge.md) believes the merger deletes the head branch after the merge): in a throwaway lab repository with the setting on, merge a same-repository pull request and record `issues/list-events` and `timelineItems` (the `head_ref_deleted` actor, its second against `merged`'s and `closed`'s, `updated_at`), `pulls/get`'s `head` (`repo`, `ref`, `sha`), `branches/get` of the head and a clone's refs; then merge with the setting on: one whose head is in a fork (kept?), one from the default branch, one whose head has branch protection (kept?), one whose head another open pull request also heads (deleted, and is that one closed?), and one another open pull request is based on (`automatic_base_change_succeeded` on it, its new base: card 133c). The same once over GraphQL's `mergePullRequest` and REST's `merge-async`.
- The review rule needing two approvals (the plural wording `prdomain.MergeRefusal` believes).
- An archived repository (the 403 the other writes give is believed).
- `commit_message` and `commit_title` on a rebase (ignored?).
- An installation token's merge (its `merged_by`, the App's bot).
