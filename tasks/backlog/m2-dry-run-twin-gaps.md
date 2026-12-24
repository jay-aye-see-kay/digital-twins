# Milestone 2 dry-run gaps

> What card 102's dry runs against the twin showed it doesn't do yet. Nothing was changed in the twin; each is a step or field a capture will record, so the replay shows the divergence once recorded.

Not bugs to fix before the sitting: the scripts warn and go on. Listed so card 103's check knows them.

- **Field-by-field reads** (`scripts/capture/issues-fields.sh`, 78 types, 257 reads): errors only for the fields card 101 left gated (`PinnedIssueComment.id`, `databaseId`, `fullDatabaseId`; `UserContentEdit.id` and `diff`; `IssueTimelineItemsConnection.updatedAt`; `TransferredEvent.*`; `User.issueTypes`), and for three more the reads reach: `Issue.bodyText` and `Issue.bodyHTML` of the fixture's body (it refers to `#N` and mentions a user, which `internal/github/render` doesn't render: GitHub's `bodyHTML` links them, so the capture is the evidence), `Issue.timeline` (the deprecated connection that `IssueTimelineItemEdge` hangs off; nothing serves it), and `Organization.issueTypes` for a viewer who isn't a member (charlie).
- **A pull request that closes an issue** (the `connected` and `disconnected` timeline events) and the events a commit that refers to an issue causes (`referenced`) have [no cause](../../docs/domain-issues.md#events-and-the-timeline) in the twin, so a dry run makes none. The requests that would make them (`PUT /contents`, `GET /git/ref` and `POST /git/refs`, `POST /pulls` and `PATCH /pulls/{n}`) are served since milestones 3 and 4.
- **Answers GitHub hasn't been asked for** (501 on purpose): an anonymous caller's lists of events, and the reader App's `GET /orgs/{org}/issue-types` and `GET /orgs/{org}/issues`.
- **Seen again** (not new): the twin refuses to make charlie an assignee (422 on `POST /issues` with him in `assignees`, a `NOT_FOUND` node on `addAssigneesToAssignable`); card 096 discusses it.
