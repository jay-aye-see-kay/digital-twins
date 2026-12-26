# Capture a blocked user's writes

What GitHub answers someone blocked who writes to an issue or a pull request. The twin refuses each by name, from GitHub's docs or because they are silent ([the table](../../docs/domain.md#a-blocked-users-writes-to-issues-and-pull-requests)). Found by card [293](../done/293-blocked-user-writes.md).

Needs two people who aren't flagged, one of whom can be blocked: a throwaway public repository of the blocker's own, one of an organisation's the blocker owns, and one of a third account's where both write. Block last, and unblock at once: a persona left blocked breaks later captures. Prepare what each write needs first (the blocked user's own issue, pull request from a fork, comments, pending review, reactions).

Blocked by the repository's owner, an organisation and then a user, over REST and GraphQL, each with its status, message and `errors`:

- `POST .../issues` and `createIssue`; `POST .../pulls` from a fork and `createPullRequest`; `POST .../issues/{n}/comments` and `addComment`.
- `POST .../pulls/{n}/reviews` and `addPullRequestReview`, with an event and without; submitting a review pending since before the block; a comment on a line; a reply in a thread. Are these comments, as the twin reads the docs?
- What the docs are silent on: editing one's own issue, pull request, comment and review; closing and reopening one's own issue; reopening one's own pull request; draft and ready; resolving a thread on one's own pull request; hiding one's own comment; reacting to an issue and to a comment; marking a file viewed; subscribing and unsubscribing. Is any of them taken?
- Taking back one's own reaction: is it "existing content", which they "can still delete"?
- Deleting one's own comment, line's comment and pending review: the docs say it works.
- A write that changes nothing, such as closing a closed issue: a 200, or the block's refusal?
- `viewerCanUpdate`, `viewerCanClose`, `viewerCanReact`, `viewerCanDelete`, `viewerCanReply` and `viewerCanCreateIssues` on the same things.
- Which refusal comes first: the block, a locked conversation, or an input that is invalid.

Blocked by the author alone, in a repository of somebody else's:

- Commenting on their issue and pull request, reviewing it, and reacting to their comment and their review: the docs say none of it works, a review being our reading.
- The same with write on that repository, and there editing their title and body: the docs don't mention anyone with write.
- Assigning the blocker, alone and with somebody else, by each API's own operation, by an update with a title too, and on a new issue: is the whole write refused, or the one assignee dropped? The blocker is then assigned by somebody else, and a set that keeps them is sent. The docs say only that they can't "assign you".
- Asking the blocker to review: the docs don't list it, and the twin takes it.
- What the docs don't list, and the twin takes: reacting to their issue or pull request itself, closing, labelling, merging or making a draft of it, resolving a thread on it, editing one's own comment on it, and replying to the blocker's thread on somebody else's pull request.

What the block itself does ([the rules](../../docs/domain.md#blocks), all believed). Before it, assign the blocked user to an open issue, a closed one and a pull request in the blocker's repository, one of them with somebody else, and to one in the third account's; give the blocker write on the blocked user's repository, and there a star and an assignment. Read each before and after, an organisation's block and a user's own:

- Do the assignments go, the pull request's and the closed issue's too? Does `updated_at` move, and is there an `unassigned` event in the timeline, and by whom?
- Is the blocker off the blocked user's repository, and do their star and their assignment there go with it?
- `POST .../forks` by the blocked user: its status and message, and which comes first, the block or a name already taken. Is a fork from before still there, a private repository's too?
- A fork of a fork, by someone the root's owner blocked and the fork's owner didn't: the twin asks the owner of the repository being forked alone, and the pages don't say whether the root's counts.
- Unblock: does anything come back?
