# 153: Render bot authors and App attribution

Depends on: 150, 151

## Goal

Make a bot-authored event readable as the same resource through both APIs, including the immediate write response.

## Context

Inspect `internal/github/rest/rep_pr.go` (bot issue comments currently refused), GraphQL actor conversion, [PR model](../../docs/domain-pull-requests.md) and [association investigation](../backlog/installation-review-association.md).

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Project the originating App from event identity, not the current viewer. Model Bot login, type, node identity, author association and `performed_via_github_app` where applicable. Distinguish nullable, omitted and unsupported fields.
- Use synthetic events and source-linked expectations. Where available, corroborate shapes with read-only public examples, noting date, viewer and limits; no private data or copied payloads. Separate Actions-specific behaviour from other Apps.
- Compare member, outsider and installation views. Keep private membership visibility unchanged without evidence; document the gap rather than rewriting associations.

## Out of scope

Live writes, guessing private membership, enabling commands or inferring unseen grants from public output.

## Done when

- [x] Both REST versions and GraphQL return consistent identities for comments, reviews and replies, including after replay and token rotation.
- [x] A human-authored control remains unchanged. No supported write can succeed then fail solely because its bot author cannot be rendered.

## Outcome

What a bot wrote now reads as the same resource, by the same author, over both REST versions and GraphQL. All comment, review and thread writes stay closed to Apps. [App writers](../../docs/app-writers.md#who-wrote-it) has the rules and their evidence.

- **A comment** (`issues/get-comment`, both lists, the timeline's `commented` item, a write's answer) names its author's App in `performed_via_github_app`, whoever reads, without `installations_count`. A person's has `null`. One bot's comment no longer makes the lists 501. GitHub Actions' bot reads the same with its own App.
- **Reviews and review comments** still omit the field. GraphQL needed no change to render a bot author.
- **Issue events** keep `null`, a bot's dismissal included. Card 150 called that a wrong value, but GitHub sends it, in both versions, for every bot's event looked at. The contract is corrected and tests pin it.
- **An App that can't be rendered** (no homepage or no permissions) is refused by name before its write appends, over both APIs. 154, 155 and 157 need no call of their own: REST's operations in `conversationWrite` and GraphQL's `appMayComment` and `reviewPull` have it.

`TestAppAttribution`, `TestAppWriteReadsBack` and `TestAppUnrenderable` (REST), their GraphQL counterparts in `app_access_test.go`, and `TestAppWriterAttribution` (the public server: REST against GraphQL, a revoked and a fresh token, replay) cover it. 152's tests now check an accepted write's answer against a later read.

Still unknown and served as inferred: whether other viewers see a private App's object. What an installation sees as a private member's association is unchanged and undecided. No capture has a bot's comment, so nothing here is recorded.

Left alone: `resolvedBy` with a bot (157) and `viewerCan*` on an issue comment (154). New backlog idea: [issues a bot opened](../backlog/bot-opened-issues.md), which GitHub also sends with `null`.

Agreement selection, sampling and skipping are unchanged; two reasons in its list of REST-only fields were reworded.

`mise run verify`, `mise run contracts` (51 of 51) and offline `mise run fidelity` (0 unexplained) passed.

### Review fixes

An independent review of 150 to 153, closed before any write opens to Apps. A person's answers don't change.

- **Reach.** An event doesn't record its token's narrowing, so only the API can refuse a repository the token was narrowed away from. GraphQL now refuses to append for an App unless the request checked reach on the event's repository (`requireReach`); the five settings mutations are exempt by name ([backlog](../backlog/app-administration-reach.md)). The GraphQL reach test uses a narrowed token against what its App owns, and REST's derives its operations from the operations table.
- **Another actor's comment or review comment, and any write to a locked conversation,** are refused by name for every App, by one rule both APIs share (`reviewwrite.AppWrite`). A token narrowed to `contents:read` could do them by its installation's `contents:write`.
- **Order.** Review mutations answer an unreachable repository before refusing their own input or the thread's state.
- **REST:** `commandAll` refuses an App that can't be rendered, as `commandEvent` does.
- **"Null on every event"** now says every bot's event observed: a few events by people named an App.

What 155 to 157 must still check against the token is listed in [App writers](../../docs/app-writers.md#what-the-code-does-now).
