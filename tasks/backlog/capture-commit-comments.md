# Capture commit comments

Everything the twin does with commit comments is believed ([the rules](../../docs/domain-git.md#commit-comments), card [354](../done/354-commit-comments.md)), and what nothing says is refused by name. Needs the test org: an owner, a member with write, a reader who isn't a member, and the App with Contents at read and at write. A public repository and a private one, with a commit of two files and a pull request that has it.

Over REST, both versions, with status, headers (`Location`, `Link`, `X-Accepted-OAuth-Scopes`, `X-Accepted-GitHub-Permissions`) and body:

- `POST /repos/{o}/{r}/commits/{sha}/comments` with a body alone, by each person; then `GET` of it, of the repository's list and of the commit's, with `per_page=1`. The whole body: the node ID's form, `html_url`, `author_association`, the `reactions` rollup and its key order, `path`, `position` and `line`.
- With `path` and `position`; `path` and `line`; `path` alone; `position` alone; a `path` the commit doesn't change; a `position` past the diff. What `line` and `position` read back as.
- The commit named by a branch, by a tag, by seven characters of its SHA, and a SHA that isn't there: in the create and in the list.
- A blank body, a body of spaces, no body: in the create and in the edit.
- `PATCH` and `DELETE` by the author, by the owner, by the member with write and by the reader, on somebody else's comment. `updated_at` after an edit; the repository's `updated_at` and `pushed_at` before and after each write.
- A comment of another repository's under this one's path.
- `Accept: application/vnd.github-commitcomment.html+json`, `.text+json`, `.full+json` and `.raw+json`, and the same with `application/vnd.github.html+json`.
- In an archived repository; by a user the owner has blocked; with the organisation's "allow commit comments" setting off.
- The App's installation token: each read with no permission but Metadata on the private repository; the create with Contents at read; the edit and the deletion of its own and of a person's with Contents at write. `performed_via_github_app`, if any.

Over GraphQL: `Repository.commitComments`, `Commit.comments` and `User.commitComments` with their cursors; every field of `CommitComment`, `isMinimized` and `viewerCan*` for each person; `node(id:)`; `minimizeComment` on one; a pull request's timeline with a `PullRequestCommitCommentThread` once a commit of it is commented on.

With a repository webhook and the App's subscribed to `commit_comment`, and `GET /repos/{o}/{r}/events` read after each write: the delivery for a create, that an edit and a deletion send none, and the feed's `CommitCommentEvent` (has its payload an `action`?).

Reactions to one (card [355](../done/355-commit-comment-reactions.md)): `POST .../comments/{id}/reactions` twice, with a bad content, by a reader; the list with `content`; `DELETE` of one's own and of another's, by the owner too; the rollup on the comment and its `updated_at` after; `addReaction` and `removeReaction` with the comment's node ID, and the reaction's node ID (what number says "on a commit comment"); `viewerCanReact`; the App with Contents at write.
