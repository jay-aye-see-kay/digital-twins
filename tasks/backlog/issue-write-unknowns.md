# Issue write unknowns

Card 091 declared what `issues-rest` showed of GitHub's issue writes that no capture explains (`internal/fidelity/declarations_091_issues.go`). A capture that asks would settle them:

- **Bravo refused.** Bravo, with write, got 404 closing admin's issue (steps 062, 402) and 422 assigning admin (040, 380), where admin's own assignment of both worked (016). Is admin blocking bravo, a per-issue rule, or something about the persona? Capture: bravo closing and assigning on an issue by another writer, and on admin's, after checking admin's blocks.
- **The create's later bump.** Bravo's issue opened with labels, an assignee and a milestone read updated a second after its creation (019, 359), though the 201 had `updated_at` equal to `created_at`. Which facet moves it, and when? Capture: creates with each facet alone, each read back twice.
- **A hidden repository's 404 scopes.** Charlie's create in a repository it can't see sent `X-Accepted-OAuth-Scopes: ""` (028, 368); a missing repository's sent `repo` (030, 370).
- **`has_issues: false`.** The 410 the twin answers is believed.

## Card 094's additions

- On a plain issue GitHub's `updated_at` moved for a comment's creation and for admin's edit of its own comment, but not for bravo's edit of its own comment (issues-rest 103, read at 104) nor bravo's delete of admin's (129, read at 131). Late bump, or no bump when the issue's author acts? A capture that edits and deletes as a non-author, reading a minute later, would tell.
- GitHub's comment lists and counts hid charlie's and admin's comments from every other viewer (issues-rest 111 to 124, 451 to 464): admin's account looks flagged too. Do the other captures' admin-authored lists show it?

Card [273](../done/273-pull-request-and-search-extras.md) changed none of these: each is something GitHub was recorded doing that its documents don't explain, or is served already and only wants evidence, so there is nothing to build before a capture.
