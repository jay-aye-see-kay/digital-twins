# Archived pull requests

> Model archivePullRequest and unarchivePullRequest once what archiving changes is known.

Card 125 refuses both past the permission check (triage or higher, FORBIDDEN below it), because no field of the pinned schema reads an archived pull request: `PullRequest` has no `isArchived`, and the timeline's `ARCHIVED_EVENT` and `UNARCHIVED_EVENT` item types have no object type. Whether archiving locks, hides, closes or reorders a pull request, over either API, isn't recorded.

Needs: the capture in [capture-graphql-thread-mutations](capture-graphql-thread-mutations.md). Then add `pr_archived` and `pr_unarchived` events with their bump rules, and whatever reads they change.
