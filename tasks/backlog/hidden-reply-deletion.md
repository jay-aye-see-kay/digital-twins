# Deleting a comment above a hidden reply

> Deleting a thread's first comment when the only reply is in someone else's pending review. The twin refuses, and so hints that the reply exists.

The domain counts a pending reply (`ErrThreadReplied`), which only its author can see. Both APIs answer the "not implemented" a visible reply gets. Two things are left:

- **The hint.** The refusal says the thread has replies to someone who sees none. GitHub wouldn't tell them.
- **`viewerCanDelete`** says true there, for a person or an App, because it looks only at what the viewer sees (`hasReplies`). Saying otherwise would be the same hint, in a read.

To settle: on the test org, bravo starts a review with a reply to alpha's comment, and alpha deletes the comment. Does it go, and what becomes of the pending reply? The visible case is in [review comment edits' refusals](review-comment-edit-captures.md). With an answer the twin can allow the deletion, and both go away.
