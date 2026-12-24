# Archived pull requests

> Model archivePullRequest and unarchivePullRequest once what archiving changes is known.

Card 125 refuses both past the permission check (triage or higher, FORBIDDEN below it), because no field of the pinned schema reads an archived pull request: `PullRequest` has no `isArchived`, and the timeline's `ARCHIVED_EVENT` and `UNARCHIVED_EVENT` item types have no object type. The schema says archiving closes the pull request, and that unarchiving removes the flag and "does not automatically reopen or unlock" it, which suggests archiving locks it too. Card [273](../done/273-pull-request-and-search-extras.md) left both refused all the same: it isn't said whether it locks, what lock reason and which closed, locked and archived timeline events and webhooks come of it, whether a merged or already archived pull request can be archived, or whether lists and searches hide one, and nothing the twin could serve would read the flag back.

Needs: the capture in [capture-graphql-thread-mutations](capture-graphql-thread-mutations.md). Then add `pr_archived` and `pr_unarchived` events with their bump rules, and whatever reads they change.
