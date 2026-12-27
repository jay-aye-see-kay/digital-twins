# 353: An App reacts

Depends on: 352

## Goal

An App's installation token reacts to a pull request and to what is on it, and takes its reaction back, over REST and GraphQL, as it already comments there.

## Context

Bots that acknowledge a command with a reaction are a common consumer. The reaction writes are `unmodelled` for an App ([the operations table](../../internal/github/optable/issues.txt)), though the base world's seed already has a bot's reaction and every read serves one. [App writers](../../docs/app-writers.md) has the three checks a write by an App passes, and the cases that stay refused. No capture has an installation token writing anything: all of it is believed.

## In scope

- `reactions/create-for-issue`, `create-for-issue-comment`, `delete-for-issue`, `delete-for-issue-comment` with `issues:write` (the card first said "or `pull_requests:write`": GitHub's docs say otherwise, see the Outcome), and `create-for-pull-request-review-comment`, `delete-for-pull-request-comment` with `pull_requests:write`, on a pull request; `addReaction` and `removeReaction` on a pull request, its comments, reviews and review comments.
- The token's permission and its reach, as a comment's.
- Refused by name: a plain issue (as a comment there is), a locked conversation (card 352).
- `viewerCanReact` for an App follows the write.

## Out of scope

- An App writing to plain issues. Live evidence.

## Done when

- [x] A table of tokens against repositories and subjects, in both APIs: accepted writes are the bot's, refusals append nothing.
- [x] The docs' tables of App writes have the reactions.
- [x] `mise run verify` passes.

## Outcome

Done 2026-12-28, offline. All of it is believed but the grants, which are documented; [App writers](../../docs/app-writers.md#reactions) has the table.

- **Open to Apps**: the six REST reaction writes (their rows say `allowed`) and `addReaction` and `removeReaction` (`mutationWrites`), on a pull request, its conversation comments, reviews and review comments. An App reacts to anybody's comment, the same again answers the first, and it takes back its own alone.
- **The grants are GitHub's docs', and not what the table had.** "Permissions required for GitHub Apps" and each operation's page (read 2026-12-28) list the four issue and issue comment reaction writes under **Issues alone**, and the two review comment ones under Pull requests. The rows said `issues=write; pull_requests=write`, believed; they now say `issues=write`, so `X-Accepted-GitHub-Permissions` changed for those four. An App with `pull_requests:write` alone can't react to a pull request or to a comment in its conversation; one with `issues:write` alone can, to a pull request it can't read. GraphQL follows REST by the subject's kind (`appMayReact`), a review as a review comment (inferred).
- **Refused by name**: a plain issue's reaction by an App (as its comment there), and a locked conversation's, in an App's words (`reviewwrite.AppWrite`). Reach is checked as a conversation write's (`conversationWrite` has the six).
- **`viewerCanReact` for an App** says what `addReaction` would do (`appCanReact`), on all five reactables; it was `NOT_IMPLEMENTED` on a pull request's.
- **The domain doesn't ask the installation's grant for a reaction.** It did for an hour: then the log that v0.0.8 saved of the example world no longer loaded (`TestRepairOfWhatV008Saved`), as the base world's reader reacted to two pull requests with `pull_requests:write` and `issues:read`. A world somebody saved must load, so the check is the APIs' alone, against the token; a seed may tell of any bot's reaction. **For the owner**: the base world's story is one GitHub's docs say can't happen; changing it (the reader's `issues` to write while it reacted) would need a note for v0.0.9's users, so it is left.
- **Tests**: `TestAppReactions` (REST: fifteen cases of token, repository and subject, each accepted one written, repeated, read back and taken back), `TestAppReactionRefusals`, `TestAppReactionReach` (every reaction write, and the permission header); GraphQL's `TestAppReactions` asks `viewerCanReact`, then tries, for four Apps and five subjects, locked and archived. `TestConversationWriteListsEveryRoute` lists the reactions. The agreement suite selects, samples and skips what it did.
- **Not done**: a contract example of a bot that acknowledges a command with a reaction ([contracts](../../docs/contracts.md)); an App on a plain issue. The capture questions are in [capture-reaction-edges](../backlog/capture-reaction-edges.md).
