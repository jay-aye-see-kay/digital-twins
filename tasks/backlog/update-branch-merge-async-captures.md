# Update branch and asynchronous merge: captures

`pulls/update-branch`, `pulls/merge-async` and `pulls/get-merge-async-result` are served since card [121](../done/121-rest-update-branch.md) from GitHub's pinned description alone: every answer is believed ([REST pull requests](../../docs/rest-pull-requests.md#writes)). Capture in the test org (as a writer persona, not the flagged admin), then replace the believed rules and named 501s with what GitHub sends:

- update-branch's 202 (body, headers, `X-Accepted-OAuth-Scopes`) and the merge commit it makes: message, author and committer, dates, and how long after the 202 the head moves (if it lags, a consistency setting, as `mergeable`'s).
- update-branch refused: a stale `expected_head_sha` (the 422's message), a head already up to date, a conflict, a reader's and a non-member's update, a closed and a draft pull request, a head in a fork, a head branch under a rule.
- merge-async's 202 with and without `merge_method`, `merge_action` and `sha`; how long the result reads `pending`; whether the 202's `merge_method` is `default` or the method used.
- merge-async refused or failed: a closed and a draft pull request, a stale `sha`, a conflict and an unmet review rule (the failed result's messages), an admin's merge without `bypass_rules`, a reader's request, a second request while one is pending (the 409), a merge queue.
- The result read by another caller (200, 403 or 404?), an unknown UUID, and after 24 hours.
