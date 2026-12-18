# Capture review comment and review edits' refusals

> Record GitHub's answers to the review comment edit and delete and review edit cases card 126 refuses with a named 501 or believes.

Card 126 implemented `pulls/update-review-comment`, `pulls/delete-review-comment` and `pulls/update-review` over REST from `pr-bumps` 271, 279 and 303 and `bump-timing` 117, all an author's own write. Capture, with the personas (no new accounts), on a throwaway pull request in `ghtwin-lab`:

- A non-author editing a review comment: a reader (charlie), a writer (bravo on alpha's), an admin. The twin believes 403 `Must have admin rights to Repository.` for reader and writer, as issue comments, and refuses the admin's with a 501.
- A non-author deleting a review comment: a reader (believed 403 as issue comments) and a writer (believed allowed).
- A non-author editing a review, reader and admin (501 now).
- A blank or whitespace body for both edits (501 now; the issue comment edit's is a 422 `custom` on `body`).
- Deleting a thread's first comment while it has replies, and reading the replies after (501 now).
- Editing and deleting a comment of the caller's own pending review; editing a pending review's body (501 now).
- Each 404: a comment ID that isn't there, another repository's, someone else's pending comment; the `X-Accepted-OAuth-Scopes` a 404 sends.

Then turn the believed rules into captured ones or correct them, and replace each 501 GitHub's answer settles (`internal/github/reviewwrite`, so GraphQL follows).
