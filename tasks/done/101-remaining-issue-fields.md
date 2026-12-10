# 101: The remaining Issue fields: what the viewer can do, subscriptions, participants

Depends on: 093, 094, 095, 096, 097

Needs test org: for a field-by-field read of `Issue` as each viewer (card 050's queries read the core fields only), and the subscription fields after a viewer subscribes and unsubscribes.

Shared files: a new `graphql/resolver_issue_viewer.go`, `internal/eventlog/prdomain` (an issue subscription cause, in a file of its own; the repository's, `RepoSubscriptionSet`, is in `orgdomain/events_star.go`), `graphql/mutation_social.go` (`updateSubscription` on an issue), `graphql/fields.txt`, a new `declarations_101_fields.go`. Card 099 runs beside this one and touches REST and the projection's events.

## Goal

Every `Issue` field left in milestone 2's list resolves, so no milestone 2 type has a field that answers "not implemented".

## Context

- What is left after cards 092 to 097 (check against `docs/scope/graphql.txt` and `fields.txt` when starting): `bodyHTML`, `bodyText`, `participants`, `isReadByViewer`, `relatesTo`, `trackedIssues`, `trackedInIssues`, `trackedIssuesCount`, `viewerCanAssign`, `viewerCanClose`, `viewerCanDelete`, `viewerCanLabel`, `viewerCanReact`, `viewerCanReopen`, `viewerCanSetFields`, `viewerCanSetMilestone`, `viewerCanSetStatus`, `viewerCanSubscribe`, `viewerCanType`, `viewerCanUpdate`, `viewerCanUpdateMetadata`, `viewerCannotUpdateReasons`, `viewerSubscription`, `viewerThreadSubscriptionFormAction`, `viewerThreadSubscriptionStatus`.
- Card 082 did the same for `Repository` (`viewerCanCreateIssues` among them; [GraphQL organisation](../../docs/graphql-organisation.md#the-remaining-repository-fields)): each field derived from the projection or a documented constant, labelled `believed:` where no capture shows it.
- Card 079 implemented `updateSubscription` for repositories; an issue is `Subscribable` too.

## In scope

- `viewerCan*` and `viewerCannotUpdateReasons` from the same permission rules the write handlers use (cards 091 to 097), never a second copy: `viewerCanType` from card 090's types, `viewerCanSetFields` and `viewerCanSetStatus` false with the reason (issue fields and statuses are later).
- Subscriptions: an issue's subscribers (its author, commenters, assignees and mentioned users, believed from GitHub's docs, plus explicit subscribe and unsubscribe through `updateSubscription` on an issue), `viewerSubscription`, `viewerCanSubscribe`, `viewerThreadSubscriptionStatus` and `FormAction`; the `subscribed` and `unsubscribed` events card 099 lists, if this card adds the cause (coordinate in the Outcome); card 093's `filter=subscribed` and `viewerSubscribed`.
- `participants` (author, commenters, assignees, believed), `bodyHTML` and `bodyText` (card 094's rule), `isReadByViewer` (null or false: the twin has no notifications; a documented constant), `relatesTo` (empty with the reason: relates-to is a preview the REST side lists as later), `trackedIssues`, `trackedInIssues`, `trackedIssuesCount` (task lists, which GitHub retired; empty and 0, with the reason).

## Out of scope

- Fields milestone 2 lists as later or out.

## Done when

- [ ] No `Issue` field in milestone 2's list is missing from `fields.txt`, and no milestone 2 GraphQL field is left unimplemented but card 100's timeline items (with 100 in, `mise run fidelity`'s milestone 2 block says 563 of 563 fields and 38 of 38 mutations).
- [ ] This card's share of milestone 2's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-10, offline from the recordings and specs. Mutants were not run (`mise run mutants` is the user's periodic run; its table is deferred). `mise run verify` passes bar `TestGhCLI` and `TestGhDifferential` (the gh 2.105.0 pin can't install here); `golangci-lint`, `golangci-lint fmt --diff` and `oxfmt --check` are clean by hand.

- **What was built.** 25 `Issue` fields in `graphql/resolver_issue_viewer.go` (the `viewerCan*` fields and `viewerCannotUpdateReasons`, `viewerSubscription`, `viewerThreadSubscriptionStatus` and `FormAction`, `participants`, `bodyHTML`, `bodyText`, `isReadByViewer`, `relatesTo`, the three tracked-issue fields), and the `actor` of `lockLockable`, `unlockLockable` and `updateIssue`. The `viewerCan*` fields read `prdomain.Standing`, which the causes' checks (`authorOrWrite`, `authorOrTriage`, `canComment`) now call too, so there is one set of rules. New cause `issue_subscription_set` (`updateSubscription` on an issue; its own file, `events_issue_subscription.go`), the `issue_subscriptions` table, and `UnsubscribedEvent` on the timeline for an unsubscribe. Subscriptions the causes make: author, commenter, assignee, mentioned user, and whoever closes, reopens or merges. Detail and evidence: [domain-issues](../../docs/domain-issues.md#what-the-viewer-can-do).
- **Reviewed work.** An earlier, cut-off run left untested work. Kept: the viewer fields, `Standing`, the table, the mutation path, the timeline event. Fixed: the domain's subscription state disagreed with the projection (an ignore was overridden in one and kept in the other, mentions were unknown to the domain), so it is gone; `bodyText` made createIssue answer `issue: null` for a captured body (replay cascaded to 162 unexplained); `filter=subscribed` was guessed from the repository watch (and its test assumed nobody watches, when alice does), so reverted to not implemented; closes did not subscribe, against the capture.
- **Decisions.** The domain keeps no subscription state (only the projection reads mentions), so `updateSubscription` asks the projection first and appends nothing for a change that changes nothing. `bodyText` of an issue is `render.Text` (new): paragraphs joined by a newline, with `@login` allowed, from the capture issues-graphql 11. `participants` counts whoever closed or reopened it (captured: 031, 035).
- **Not done, against the card's "563 of 563".** Milestone 2 reads 551 of 563 fields: `TransferredEvent.*` (5) and `IssueTimelineItemsConnection.updatedAt` (card 100's choice), `PinnedIssueComment.id`, `databaseId`, `fullDatabaseId`, `UserContentEdit.id`, `diff` and `User.issueTypes` (cards 090 and 094 left them gated; no capture shows their ID formats or what a user's types answer, so any value would be a guess). `filter=subscribed` and `filterBy: {viewerSubscribed: true}` stay not implemented: the one capture (issues-graphql 134) lists none for admin, who reads #1 as SUBSCRIBED, and no cause explains it.
- **Fidelity.** Milestone 2 before and after: REST 65 to 65 of 65; GraphQL fields 523 to 551 of 563 (mutations 38 of 38); values 72,477 to 72,602 of 86,207 matched; unexplained 0 to 0. New declarations (`declarations_101_fields.go`): under the flagged cause, charlie's own issue reading UNSUBSCRIBED (step 12) and the participant count its issue gets from admin's reopen that GitHub refused (43); under the hidden-accounts cause, bravo's and charlie's participant counts of issue #1, where GitHub hides admin (143, 144). A stale card 095 declaration (reformatted write queries, steps 30 and 33) is removed: the writes are no longer pruned.
- **Left for the test org.** Every `viewerCan*` beyond the captured `viewerCanUpdate` and `viewerCanDelete`, and `viewerCannotUpdateReasons`; what `filter=subscribed` filters by and why admin's list is empty; whether an edit or a reaction subscribes like a close; whether a comment on an ignored thread ends the ignore; what an explicit watch or ignore writes to the timeline; the participants' order and whether a closer is one; `bodyHTML` of an empty body; `relatesTo`; `isReadByViewer`; the actor of the lock, unlock and update payloads; `PinnedIssueComment` and `UserContentEdit` IDs.
- **For later cards.** Card 103's check should treat the 12 fields above as the known gap. Card 099's timeline now has a cause for `unsubscribed`; its declared "admin's unsubscribed with no request" difference stays.
