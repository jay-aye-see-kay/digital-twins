# Capture review rerequests and a commit's pull requests

> Record real GitHub's answers for the two REST operations card 127 implemented from the description alone, and turn the believed rules into recordings.

Card 127 implemented `pulls/rerequest-reviewers` and `repos/list-pull-requests-associated-with-commit` with no capture ([REST pull requests](../../docs/rest-pull-requests.md#writes), [a commit's pull requests](../../docs/rest-pull-requests.md#a-commits-pull-requests)). Every rule is believed.

To capture for `pulls/rerequest-reviewers` (alpha's pull request, bravo reviewing):

- bravo reviewed and not asked: the 201's body, `Location`, `X-Accepted-OAuth-Scopes`, and the issue event it makes (`review_requested`?).
- bravo asked already, bravo who never reviewed, the author, an unknown login: 201 no-op or 422, and the message.
- a team (`team_reviewers`), with and without a member's review; no body; `{}`; a reader calling it.
- an installation token's call and its `X-Accepted-GitHub-Permissions`.

To capture for `repos/list-pull-requests-associated-with-commit`:

- a commit on the default branch after a merge commit, a squash and a rebase (each of a rebase's commits), and the head commit of each.
- a commit only on an open pull request's branch, on a closed one's, on two open pull requests' branches (the order), and on a branch with no pull request.
- a branch name and an abbreviated SHA as `commit_sha`; an unknown SHA (404 or 422?); an empty repository (the 409's body).
- a fork's commit whose branch has a pull request on the parent; `per_page` and the `Link` path; `X-Accepted-OAuth-Scopes` and the 404 a private repository gives.

Then replace `believed` in the docs with the recording, and lift the 501s the captures settle.
