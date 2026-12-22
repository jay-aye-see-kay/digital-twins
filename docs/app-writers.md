# App writers

> The contract for pull request automation by a GitHub App's installation token: which writes, with which grants, what they answer, what is refused by name, how sure we are, and which card builds each (cards 150 to 158).

Part contract, part plan. **Open to an App today:** its own conversation comments on a pull request ([marker comments](#marker-comments), card 154), its [reviews](#reviews) (card 155: comments and pending ones everywhere; verdicts, card 156, and dismissals only where [supported](#who-a-verdict-counts-for)), and its [inline comments and threads](#inline-comments-and-threads) (card 157: replies in anyone's thread, edits and deletions of its own comments, and over GraphQL resolving the threads it started), besides the check writes, commit statuses and some repository administration it already had. Pins, reactions, minimizing and viewed files stay refused: `unmodelled` in `botWrites` ([apps_auth.go](../internal/github/rest/apps_auth.go)) and `mutationWrites` ([mutation.go](../internal/github/graphql/mutation.go)). Card 152 built the checks of [grant and reach](#what-the-code-does-now) that the writes pass through, and 153 [renders what a bot wrote](#who-wrote-it).

Out of scope: user-to-server tokens, an App's own administration, plain issue writes, pull request creation and editing, merging by an App, reactions, pins, minimizing, auto-merge.

## How sure we are

| Label | Meaning |
| --- | --- |
| **D** documented | GitHub's pinned specs (`specs/github/`) or its public docs, read 2026-12-22, say it of installation tokens |
| **R** recorded | A capture shows it. **No capture has an installation token writing any of this**; an R below is a human's |
| **O** observed | Seen by hand on public repositories on 2026-12-22 ([what was seen](#public-observations)). We don't control those settings, so an O supports a rule and never proves it |
| **I** inferred | Believed: carried over from a rule for people, from REST to GraphQL, or from an O |
| **U** unknown | No basis to choose. The twin refuses by name |

A test that passes offline changes no label. Milestone scopes, MET and the replay's denominators don't change because of this work.

The live evidence is blocked: `ghtwin-app-writer` is registered but can't be installed ([test org](test-org.md), [card 046](../tasks/ready/046-test-org-personas.md)). [App writer live evidence](../tasks/backlog/app-writer-live-evidence.md) holds the captures to run when it can. No card from 151 to 158 waits for them.

## Three separate questions

A write by an App passes three checks. Keep them apart: a role invented to satisfy one gives a wrong answer to another.

1. **May this token call this, here?** Its installation, its repositories and its permissions, all as narrowed when it was made. Asked at request time.
2. **May this actor do this to this object?** Ownership: the author of the comment, pending review or thread. The actor is the bot (`slug[bot]`), the same for every token and installation of the App. A fresh token still owns what an earlier one wrote; another App never does.
3. **What does the result count for?** Whether a review satisfies a rule or blocks a merge. Being allowed to submit it says nothing about this.

### What the code does now

| Piece | Asks | Of |
| --- | --- | --- |
| `auth.MayWrite` ([write.go](../internal/github/auth/write.go)), from each API's write gate | Does the token hold the operation's permission? Without it, no-grant, even for an unmodelled write | The token, as narrowed |
| `orgproj.Reader.GrantCovers` ([read_token.go](../internal/projection/orgproj/read_token.go)) | Is the repository one the token was narrowed to, and one its installation covers now, a **selected** one included? | The token and its installation |
| … in REST: `installationGate` ([apps_auth.go](../internal/github/rest/apps_auth.go)) | For every operation in `conversationWrite`, before the handler runs |  |
| … in GraphQL: `checkRepoReach` ([mutation_check.go](../internal/github/graphql/mutation_check.go)) | From `appMayComment` for comments, `reviewPull` for reviews, review comments and threads, once the subject is found. `nodeGate` asks it earlier, for a mutation that refuses some input or state of its own first |  |
| … and if a mutation forgets: `requireReach` ([mutation.go](../internal/github/graphql/mutation.go)), as REST's `writeGated` | Was reach checked, in this request, on the repository each event names? If not, a twin error, and nothing is appended. The settings mutations are exempt by name (`reachUnchecked`) | The request |
| `renderable` (REST: noted by `installationGate`, refused by `commandEvent` and `commandAll`), `checkCallerWritable` (GraphQL: from `appMayComment` and `reviewPull`) | Can REST serve the App, with a homepage and permissions? If not, unsupported, before anything is appended | The token's App |
| `plainIssueComment` (REST), `appMayComment` (GraphQL) | Is it a plain issue? Without `issues:write`, no-grant; with it, unsupported | The token |
| `reviewwrite.AppWrite` ([reviewwrite.go](../internal/github/reviewwrite/reviewwrite.go)), from both APIs once the subject is found | Is it another actor's comment or review comment, or a locked conversation? Then unsupported, for every App and token | The object |
| `reviewwrite.AppVerdict`, `AppDismissal`, from both APIs before a review write appends | Is it a verdict whose effect isn't known, with threads or without, or a dismissal without `contents:write` or on a base with a review rule? Then unsupported | The token, as narrowed, its installation (`Grant.Installed`), and the base branch |
| `reviewwrite.AppResolution` (GraphQL alone: REST resolves nothing) | Did another actor start the thread, by its first comment's author? Then unsupported | The object |
| `commentAccess`, `reviewAccess`, `threadAccess` ([app_access.go](../internal/eventlog/prdomain/app_access.go)) | Does the **event's** installation grant the write on this repository (`BotGrant`)? If not, `ErrAppPermission`, which both APIs answer as no-grant | The installation, at the event |
| `orgdomain.CheckActing` ([state.go](../internal/eventlog/orgdomain/state.go)) | Does the event's installation exist, and is it the actor's App's? | The event |
| `PermissionOf` and `BotLevel` | The bot's role: admin with `administration:write`, write with `contents:write`, else read. Still asked, besides the grant: a dismissal needs write, which for a bot means `contents:write` | The installation |

An event keeps its installation, not its token or the token's narrowing (`Writer.Append`, [write.go](../internal/twin/write.go)). So the API checks the token, the domain checks the installation, and replay needs no live token. Don't put a token in an event, and don't raise `BotLevel` for `pull_requests:write`: that would also let the bot push.

> **Warning: the domain can't see a token's narrowing.** It judges a bot by its installation. A token narrowed to `contents:read` still has its installation's `contents:write` in every domain check, and one narrowed to some repositories still has them all. So a rule that depends on contents (or administration), or on reach, must be checked against the token by the API, before it appends. `Repository.Permission`, as the API reads it, is the token's own.

Rules that still turn on the bot's role, and who must check the token for each:

| Rule | The domain's check | Card |
| --- | --- | --- |
| Whether a verdict counts | `Voter.Counts`: the installation's `contents` now. `AppVerdict` asks the same of the installation, and refuses a token narrowed below it, before a verdict is appended | 156, built |
| Dismissing a review | `ReviewDismissed` needs write. `AppDismissal` asks the token's `contents` first, not its role, which `administration` raises too | 155, built |
| Resolving another actor's thread | `authorOrWrite` allows write. The token's `contents:write` is checked (`mutationWrites`), then whose thread it is (`AppResolution`) | 157, built |
| `viewerCan*` on an issue comment, a review, a review comment and a thread | For an App each asks its mutation's own gate and guards | 154, 155, 157, built |

The domain's rule holds for seeded events too: a story's App needs the grant when it writes. The domain doesn't refuse a plain issue's comment by an App with `issues:write`: that is the APIs' unsupported case, not a rule of GitHub's. GitHub Actions' bot has no installation, so its grant isn't checked.

Not closed: a repository's settings answer as to a reader, not no-grant, on a public repository outside a selected installation ([backlog](../tasks/backlog/app-administration-reach.md)).

**Testing a write before it is enabled.** `f.openToApps(...)`, in the REST and GraphQL packages' tests (`app_access_test.go`), serves the fixture's twin with the named operations or mutations open to Apps. It passes a copy of the table to the unexported `newAPI`; `New`, which the binary uses, always passes the real one. To enable a write, change its line in `botWrites` and its row in `mutationWrites`, and take it out of the `openToApps` calls, which fail for a write that is already open. REST's tests open `closedConversationOps()`, derived from the operations table and `botWrites`: empty now, and there for the next one. The tables there (`TestAppConversationAccess` and `TestAppConversationReach`, and their GraphQL twins) then test it as served.

## Grants

| Write | Grant | Sure |
| --- | --- | --- |
| Pull request conversation comment, REST | `pull_requests:write` **or** `issues:write` | D: "at least one of" ([issue comments](https://docs.github.com/en/rest/issues/comments)) |
| The same on a **plain issue** | `issues:write`; `pull_requests:write` alone doesn't do | I: the docs give both permissions for one endpoint and don't split them by subject |
| Reviews and review comments, REST | `pull_requests:write` | D ([permission table](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps), [reviews](https://docs.github.com/en/rest/pulls/reviews), [review comments](https://docs.github.com/en/rest/pulls/comments)) |
| Dismissing a review | `pull_requests:write`; on a protected branch also an administrator or someone listed as able to dismiss | D for both. How an App meets the second is U |
| The same writes, GraphQL | As REST's | I: GitHub publishes no permissions per mutation, and [says to test](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app#choosing-permissions-for-graphql-api-access) |
| Resolving and unresolving a thread | `pull_requests:write` **and** `contents:write` | I, from public reports ([threads](#inline-comments-and-threads)) |
| Check runs and suites | `checks:write` | D for REST, I for GraphQL |

**The reply conflict.** Both pinned REST descriptions mark `pulls/create-reply-for-review-comment` `enabledForGitHubApps: false`, alone among these operations. The endpoint's page and the permission table list installation tokens with `pull_requests:write`. The twin follows the two pages (I). `pulls/create-review-comment` with `in_reply_to` has no such conflict.

## Refusals

Nothing is appended before any of these. The cards use these names.

| Name | When | REST | GraphQL | Sure |
| --- | --- | --- | --- | --- |
| **no-grant** | The token lacks the permission, narrowed away or never held | 403 `Resource not accessible by integration` | `FORBIDDEN`, same words | D for the 403 status; I for the REST words. GraphQL: the docs say a 401 response, public reports show an error with these words; the type is I |
| **no-reach, public** | A public repository the token or installation doesn't cover | as no-grant | as no-grant | I |
| **no-reach, private** | A private one | 404 | `NOT_FOUND` | I |
| **dead token** | Expired, revoked or uninstalled | 401 `Bad credentials` | 401 | The twin's rule today ([server](server.md#apps)) |
| **hidden** | Another actor's pending review | 404 | `NOT_FOUND` | R for people, I for an App |
| **unsupported** | Any U below | 501 naming the case | `NOT_IMPLEMENTED` naming the case | The twin's own, never GitHub's answer |

An App's unsupported cases, all to be named (put those shared by both APIs in [`reviewwrite`](../internal/github/reviewwrite/reviewwrite.go)):

| Case | Card |
| --- | --- |
| Editing or deleting **another actor's** conversation comment | Built (`AppWrite`) |
| Any plain issue comment, even with `issues:write` (without it: no-grant) | Built (`plainIssueComment`, `appMayComment`) |
| Writing to a **locked** conversation. The domain asks for write, which for a bot means `contents:write`; whether GitHub does is U. Discarding or editing its own review there is refused too | Built (`AppWrite`) |
| A verdict or dismissal outside [the supported cases](#who-a-verdict-counts-for) | Built (`AppVerdict`, `AppDismissal`) |
| `reviewDecision`, and a **person's** merge, while they turn on an App's verdict whose effect [became unknown](#who-a-verdict-counts-for) | Built (`UnknownDecision`) |
| Submitting a review or a standalone comment or reply while a **team** is asked to review (`reviewwrite.TeamAsked`; also a person's refusal). Whether a bot's review ends a team's request is U | Built |
| Resolving or unresolving a thread **another actor** started, one the App replied in included | Built (`AppResolution`) |
| Any field of a thread's `resolvedBy` that a `Bot` hasn't, when a bot resolved it | Built (`botAsUser`) |
| Editing or deleting **another actor's** review comment | Built (`AppWrite`) |
| Any write whose App is registered without a homepage or permissions, which REST can't render (as `checkAppWritable` does for checks) | 153, used by all |

What `reviewwrite` already refuses for people (a pending review's body edit, a reply to a reply, deleting a thread's first comment while it has replies, and the rest) stays refused for an App.

## Operations

Both REST versions have every REST operation here, with the same grants. "Success" is I for an App in every row but the controls, whatever its grant's label. "Reads back" means through **both** APIs, with a fresh token, and after replay.

### Marker comments

| REST | GraphQL | Expected | Refused | Reads back | Card |
| --- | --- | --- | --- | --- | --- |
| `issues/create-comment` | `addComment` | 201 with `Location`; the payload's edge | no-grant, no-reach, plain issue, locked; blank body 422 (R, people) | One more comment, by the bot, last by ID; the pull request's `updatedAt` moves | 154 |
| `issues/update-comment` | `updateIssueComment` | 200, same ID, for the bot's own | another actor's; blank body | Same count and ID, new body, later `updatedAt` | 154 |
| `issues/delete-comment` | `deleteIssueComment` | 204; the payload, for the bot's own | another actor's; gone already 404 | Absent from both lists; a human's comment still there | 154 |
| `issues/list-comments`, `issues/get-comment` | `PullRequest.comments`, `node(id:)` | The marker is found by author and body | needs `issues:read` or `pull_requests:read` (D) | — | 153 |

**Built by card 154**, in both REST versions and GraphQL; believed, as no recording has an App writing one. `TestAppMarkerLifecycle` and its neighbours ([app_marker_workflow_test.go](../internal/server/app_marker_workflow_test.go)) run it over the public server, and replay the log with every writing token revoked. Two things to know:

- A person moderates the bot's comment by the rules for anyone's: an admin edits it, write deletes it. It stays the bot's.
- With `issues:write` alone an App may post, but not read the pull request. `addComment` then makes the comment and answers `subject` as `FORBIDDEN` beside it, by the twin's rule for reading a pull request (I).

GitHub has no "upsert": finding the marker and choosing create or update is the consumer's job.

### Reviews

| REST | GraphQL | Expected | Refused | Reads back | Card |
| --- | --- | --- | --- | --- | --- |
| `pulls/create-review` with `event: COMMENT` | `addPullRequestReview` | 200, `COMMENTED` | no-grant, no-reach, locked, team asked, a pending review already | State, author, commit, `submittedAt`; no change to `reviewDecision` | 155 |
| … `APPROVE`, `REQUEST_CHANGES` | same | 200, the state | also: its own pull request (422, R for people); [unsupported verdicts](#who-a-verdict-counts-for) | Also `latestReviews` and `reviewDecision` | 155, 156 |
| … no `event` | same, no `event` | 200, `PENDING`, no `submitted_at` | a second pending review | Seen by any token of the same App; hidden from everyone else, other Apps included | 155 |
| `pulls/submit-review` | `submitPullRequestReview` | 200, same ID | another actor's: hidden; team asked; head moved since; verdict cases | As a direct submission | 155, 156 |
| `pulls/delete-pending-review` | `deletePullRequestReview` | 200, the review as it was | submitted already; another actor's: hidden | Gone, with its comments | 155 |
| `pulls/update-review` | `updatePullRequestReview` | 200, own submitted review | another actor's; pending; blank | New body, same state | 155 |
| `pulls/dismiss-review` | `dismissPullRequestReview` | 200, `DISMISSED` | see below; no message; a comment-only review | State on both; a `review_dismissed` event with the bot as actor; `reviewDecision` | 155, 156 |

**Built by card 155**, in both REST versions and GraphQL; believed, as no recording has an App writing one. `TestAppReviewSubmission` and its neighbours ([app_review_workflow_test.go](../internal/server/app_review_workflow_test.go)) run it over the public server and replay the log with the writing tokens revoked. To know:

- **Inline comments** (REST's `comments`, GraphQL's `threads` and deprecated `comments`) go with it (card 157), and change nothing about its verdict: `AppVerdict` is asked of a review with threads, sent at once or submitted from a draft, as of one without.
- Pending reviews are keyed by the bot's login, so any token of the App owns one. A push after it started leaves it on the old commit, when it can be discarded but not submitted, as a person's.
- A bot's review ends nobody's review request. A person dismisses a bot's verdict by the rules for anyone's.
- **Its own pull request.** An approval is the 422 (REST) or `UNPROCESSABLE`, whatever the token's contents. As for people, REST answers a request for changes, and any verdict that submits a pending review, 501: GitHub's words there aren't recorded.

### Who a verdict counts for

**Built by card 156.** One rule says whose verdict counts, `prdomain.Voter.Counts` ([merge.go](../internal/eventlog/prdomain/merge.go)), and one adds them up, `prdomain.Decide`. The merge gate (`Domain.decision`), the projection (`writeDecisions` in [decision.go](../internal/projection/prproj/decision.go)) and what the APIs accept (`reviewwrite.AppVerdict`) all ask it. A bot is judged by its installation's `contents`, never its role, which `administration` raises too.

The docs require approval from "reviewers with write permissions" and **don't mention Apps**. So nothing here is documented for Apps or recorded: it is the rule for people carried over, and public reads fit it, with exceptions ([below](#public-observations)).

| App's verdict | Base requires approvals | Base requires none, or has no rule | Sure |
| --- | --- | --- | --- |
| Approval, `contents:write` | Accepted, counts | Accepted, decides: `APPROVED` | I, O |
| Request for changes, `contents:write` | Accepted, blocks | Accepted, decides: `CHANGES_REQUESTED`; the merge stays `CLEAN` | I, O |
| Approval, `contents:read` or none | Accepted and visible, **not counted** | Refused: the twin would say null, and the one public case read `APPROVED` | I with approvals required (the docs' wording and two pull requests of one repository); U without |
| Request for changes, `contents:read` or none | Refused | Refused | U |
| Any, without `contents:write` but with `administration:write` | Refused | Refused | U |
| Any, the token's `contents` narrowed below its installation's | Refused: the event can't record the narrowing, and which one GitHub judges by is U | Refused | U |

A counted verdict behaves as a person's with write, a visible one as a person's with read: `TestAppVerdictCounts` ([app_review_standing_test.go](../internal/server/app_review_standing_test.go)) plays each case with Apps, and six of them with those people too, and compares the reviews, the decision, both merge states and a person's merge.

**What changes after a verdict.** It is judged as things are **now**: the base's rule and the installation's grant today, not when it was sent (the rule for people, I). It belongs to the bot, whichever token or installation sent it, and only the installation on this repository's organisation matters. That goes for merged pull requests too, so uninstalling an App can make `reviewDecision` `NOT_IMPLEMENTED` on an old merged one. `TestAppVerdictLaterChanges` has each row.

| Then | Approval, `contents:write` | Request for changes, `contents:write` | Approval that wasn't counted |
| --- | --- | --- | --- |
| A rule is added, or the base changes to one with a rule | Counts | Blocks | — |
| The rule goes, or the base changes to one without | Still `APPROVED` | Still `CHANGES_REQUESTED` | **Unknown** |
| `contents` is reduced, the App uninstalled, or the repository deselected | Stops counting; **unknown** if no approvals are required | **Unknown** | No change |
| `contents` is raised, or the App installed again with it | Counts | Blocks | Counts |

(A change of base is refused while an approval stands and either rule dismisses stale ones, card 132.)

**Unknown is refused, not guessed**, and only where the answer turns on it. If every way the unknown verdicts could count gives the same decision, that is served: a person's change request, say, or a person's approval where no rule asks for more. Otherwise:

|  | Answer |
| --- | --- |
| `reviewDecision` | `NOT_IMPLEMENTED` on that field alone; the rest of the pull request reads as usual |
| A merge, and `mergeStateStatus` and `mergeable_state` | As usual if the rule asks for no approval, or is unmet either way. Else the merge is unsupported by name (501, `NOT_IMPLEMENTED`), and the state is `UNKNOWN`, or `BLOCKED` where a required check blocks |
| An admin's merge | Goes ahead, past the rule as ever; `merge-async` without `bypass_rules` is unsupported |

`UNKNOWN` is a real value ("cannot currently be determined"), used so that REST's whole pull request needn't fail; GitHub wouldn't stay there. A person clears it by dismissing the review; so does the App by reviewing again, where it may.

A bot with `administration:write` and no `contents:write` is a writer to `latestOpinionatedReviews(writersOnly: true)` and `authorCanPushToRepository`, which read its role; only the decision treats it as unknown.

GitHub Actions' bot, which only a seed can make review, is unknown throughout: whether it may approve is a setting of its own.

**Dismissal.** By hand: supported with `contents:write` on both token and installation, on a base with no review rule, for its own review or another's (I: "anyone with write permissions" can dismiss). Refused with `contents:read` (U: the endpoint's grant is only `pull_requests:write`, but the domain asks for write) and on a base with a review rule, even one that requires no approval (U: the docs name administrators and people listed as able to dismiss, and don't say who the policy admits of Apps). A person dismisses a bot's verdict there by the rules for anyone's. Stale dismissal is not an App's write: a push does it to a bot's approval, counted or not, as to a person's (R for people, I). GitHub documents it as happening when the **diff** changes; the twin dismisses on any move of the head.

**Not modelled at all**, so no case to refuse: code owner reviews, "approval of the most recent reviewable push", dismissal restrictions and required conversation resolution. `ReviewRule` has only a count and stale dismissal. 156 and 158 must not claim any of them.

### Inline comments and threads

| REST | GraphQL | Expected | Refused | Reads back | Card |
| --- | --- | --- | --- | --- | --- |
| `pulls/create-review-comment` | none that publishes at once: `addPullRequestReview` with `threads` and `event: COMMENT` | 201 with `Location`; a one-comment `COMMENTED` review | no-grant, no-reach, locked, team asked, place not in the diff | Comment, its review, and a GraphQL thread with the same path, line and side | 157 |
| `pulls/create-review` with `comments` | `addPullRequestReview` with `threads` | As the review | as the review | As above, under one review | 157 |
| none | `addPullRequestReviewThread` | A thread in the bot's pending review, starting one if needed | another actor's pending review: hidden | Pending until submitted | 157 |
| `pulls/create-reply-for-review-comment`, or `in_reply_to` | `addPullRequestReviewThreadReply` | 201; the comment. Any published thread, human or bot | a reply to a reply; team asked | Same thread, `in_reply_to_id`, its own review | 157 |
| `pulls/update-review-comment` | `updatePullRequestReviewComment` | 200, own | another actor's; pending | New body, `isResolved` unchanged | 157 |
| `pulls/delete-review-comment` | `deletePullRequestReviewComment` | 204, own | another actor's; a first comment with replies | Gone; its review too if left empty | 157 |
| **none** | `resolveReviewThread`, `unresolveReviewThread` | The bot's own thread, with `contents:write` | `contents:read`: no-grant; another actor's thread: unsupported | `isResolved`, `isCollapsed`, `resolvedBy`; REST shows nothing | 157 |

**Resolution needs more than replying.** Two projects report `Resource not accessible by integration` with `pull_requests:write` and `contents:read` ([leveret#140](https://github.com/leveret-dev/leveret/issues/140), an App; [pr-guardian#17](https://github.com/ksprashu/pr-guardian/issues/17), a workflow token). Both only suspect `contents:write`; neither tested it. Public Apps do resolve their own threads, and the one checked asks for `contents:write`. For people, the author of the pull request or anyone with write may resolve (D). So the grant is I, and another actor's thread is U. The token and the domain both ask for the two grants (152), and `AppResolution` refuses another actor's thread. Who started a thread is its first comment's author: a reply doesn't make it the App's.

**`resolvedBy` is a `User` in the schema, and a bot can be one.** GitHub shows a `User` with the bot's `BOT_` ID, its `[bot]` login, and a URL under `github.com/slug%5Bbot%5D` (O), and so does the twin (`resolverModel`, [convert_pr.go](../internal/github/graphql/convert_pr.go)), to every viewer. The other fields a `Bot` has too (`databaseId`, `avatarUrl`, the times) read as the bot's (I). The rest of `User`'s (`name`, `email`, `followers`, `viewerCanFollow` and so on) are `NOT_IMPLEMENTED` for a bot (`botAsUser`, [gate.go](../internal/github/graphql/gate.go)): what GitHub says there is U. A nullable one is null beside its error; a non-null one nulls `resolvedBy`, and never the thread.

**Built by card 157**, in both REST versions and GraphQL; believed, as no recording has an App writing one. `TestAppThreadLifecycle` and its neighbours ([app_thread_workflow_test.go](../internal/server/app_thread_workflow_test.go)) run it over the public server, compare what both REST versions and GraphQL read, and replay the log with the writing tokens revoked. To know:

- **Everything but resolving takes `pull_requests:write` alone**, on a token narrowed to just that too.
- **`addPullRequestReviewComment`**, deprecated, isn't in the table, and is open for what the twin does for people: a reply (`inReplyTo`), and a new comment by `position` in the App's own pending review. A new one without a pending review is refused, as a person's is: whether GitHub starts one or publishes the comment isn't known.
- **A reply joins the App's pending review** over GraphQL if it has one, as a person's does; without one it is published at once. REST refuses a comment or reply from anyone with a pending review.
- **A push** that changes the line leaves the thread outdated, where it was made. It can still be answered, and resolved.
- **Resolving moves nothing else**: not the pull request's `updatedAt`, and nothing REST reads. An edit of a comment leaves its thread resolved, and so does a reply (R for people that REST has no field; I for the rest).
- A bot's inline comment ends nobody's review request. A person deletes it with write, resolves its thread by the rules for anyone's, and an admin's edit of it is refused by name, as of anyone's.
- **"Blocking"** can only mean unresolved: required conversation resolution isn't modelled.

### Controls: checks, which already work

| REST | GraphQL | Grant | Use |
| --- | --- | --- | --- |
| `checks/create`, `checks/update` | `createCheckRun`, `updateCheckRun` | `checks:write` | 201, 200; another App's run is not found; a user is refused. 151 proves its fixture with one; 158 uses both |
| `checks/create-suite`, `checks/rerequest-suite`, `checks/rerequest-run` | `createCheckSuite`, `rerequestCheckSuite`; none for a run | `checks:write` | Regression control |
| `checks/set-suites-preferences` | `updateCheckSuitePreferences` | `administration:write` | Regression control |
| `repos/create-commit-status` | none | `statuses:write` | The pattern of `statusAccess`: the resource's own grant, not `BotLevel` |

[Checks](checks.md) describes them. They are tested offline and not recorded.

## Who wrote it

Built by card 153. The App comes from the event's actor, never from whoever is reading.

| Field | Comment | Review | Review comment | Sure |
| --- | --- | --- | --- | --- |
| REST `user` | `slug[bot]`, `type: Bot`, `BOT_` node ID | same | same | O; built |
| GraphQL `author` | `Bot`, login `slug`, page `/apps/slug` | same | same | O; built |
| `performed_via_github_app` | The App: `id`, `slug`, `client_id`, `node_id`, `owner`, `name`, `description`, `external_url`, `html_url`, times, `permissions`, `events`; no `installations_count` | **Omitted** | **Omitted** | D for the schemas in both versions; O for the contents and the omissions |
| … on REST's issue events and timeline | A `commented` item: the App, as the comment | A `reviewed` item: **omitted**. A `review_dismissed` event: **`null`**, as every bot's event observed | A `line-commented` item's comments: **omitted** | O; the schemas allow either on an event |
| `author_association` | `NONE`, or `CONTRIBUTOR` with commits | same | same | O; built (`read_assoc.go`) |

- A comment by a person has `performed_via_github_app: null`. A user-to-server token would make it an App's; those are out of scope.
- **An event's `null` is right.** Card 150 took a bot's `review_dismissed` with a null App for a wrong value. GitHub sends exactly that, on pull requests where the same bot's comments name their App ([what was seen](#public-observations)). The actor says which bot it was.
- An App registered without its homepage or permissions has no object to send. Its writes are refused; a comment a seed gives it makes the lists that hold it 501, naming the reason.
- An issue a bot opened is still 501 ([backlog](../tasks/backlog/bot-opened-issues.md)).
- Whether another viewer sees a **private** App's object there is U: the Apps observed are public. The twin shows it to every reader of the comment (I), as check runs do theirs.
- `github-actions[bot]` reads the same way with its own App (O). Don't derive other Apps' rules from it: whether Actions may approve is a setting of its own.
- An installation isn't a member. What it sees as the association of a **private member** is U ([association](../tasks/backlog/installation-review-association.md)); leave the rule alone.

**Viewer fields.** `viewerCan*` on pull requests, and `viewerCanReact` and `viewerCanMinimize` everywhere here, are `NOT_IMPLEMENTED` for a bot ([resolver_pr_viewer.go](../internal/github/graphql/resolver_pr_viewer.go)). On a review comment `viewerCanUpdate`, `viewerCannotUpdateReasons` and `viewerCanDelete`, and on a thread `viewerCanReply`, `viewerCanResolve` and `viewerCanUnresolve`, say what their mutations would do (card 157), from their own gate and guards: true, false where that is no-grant, or the mutation's `NOT_IMPLEMENTED`. Resolving a thread already resolved is false, as for a person. `TestAppThreadViewerCan` asks, then tries the write. A review's `viewerCanUpdate`, `viewerCannotUpdateReasons` and `viewerCanDelete` ask their mutations' own gate and guards (`appMayReview`, card 155), except that deleting a submitted review is false, as for a person, where the mutation is `NOT_IMPLEMENTED`; `TestAppReviewViewerCan` asks, then tries the write. No field speaks for submitting or dismissing. On an issue comment (`mayWrite`, [resolver_issue_comment.go](../internal/github/graphql/resolver_issue_comment.go)) each says to an App what its mutation would do, from the mutation's own gate and guards: true where it is accepted, false where it is no-grant, and the mutation's `NOT_IMPLEMENTED` where that is (another actor's comment, a locked conversation, a plain issue, and a pin, reaction or minimize with the grant). `viewerCannotUpdateReasons` follows `viewerCanUpdate`. `TestAppCommentViewerCan` asks, then tries the write.

**Asking `viewerCan*` of a list loses nodes.** These fields are non-null, so a `NOT_IMPLEMENTED` on one nulls its whole node: `comments { nodes { body viewerCanUpdate } }`, asked by an App, answers `null` and an error for every comment by somebody else, and `reviews` the same. So does `reviewThreads { nodes { viewerCanResolve } }` for every thread another actor started, comments and all, to an App with `contents:write`, and `viewerCanUpdate` for a review comment. What GitHub answers there is unknown, so the twin keeps the refusal. Instead select `viewerDidAuthor`, `author` and `body`, which every node answers, find the App's own, then ask `viewerCan*` of that node alone by its ID. `TestAppFindsItsOwn` ([app_viewer_test.go](../internal/github/graphql/app_viewer_test.go)) does so for both lists. A thread has no `viewerDidAuthor`: ask its first comment's, `comments(first: 1) { nodes { viewerDidAuthor } }`. A list of threads that selects no `viewerCan*` returns every one (`TestAppReadsThreads`, [app_thread_test.go](../internal/github/graphql/app_thread_test.go)).

## A consumer to build for

Synthetic throughout: a review gate, `gate[bot]`, on a private repository of `acme`.

1. Exchange the App's JWT for a token. Read the pull request, its files and its diff.
2. Create a check run `gate` on the head, `in_progress`.
3. List the conversation, find no marker, create one. On later runs, update it.
4. Submit a review: `COMMENT` with an inline comment when something is wrong, a verdict where supported.
5. Complete the check.
6. A person pushes. With a fresh token: new head, new check run, same marker ID, and read what became of the old review and thread.
7. A person changes the base without a push. The head SHA and its checks stay; the diff may not.

The consumer decides what blocks. The twin only says what GitHub would.

**Grants for it** ([`gate`](base-world.md#app-writers), card 151): contents read, pull requests write, checks write. That token can do 1 to 3, 5, and `COMMENT` reviews. It **can't**:

- have a verdict count. Its approval is accepted where the base requires approvals, and shows without counting; its request for changes is refused, so it blocks with a check;
- resolve its own thread or dismiss a review: both need `contents:write`;
- read `statusCheckRollup`, which needs `statuses:read` too ([checks](checks.md)). Read check runs over REST or `Commit.checkSuites`.

So 155 to 158 need a second writer with `contents:write`: `mender`.

## What each card takes from here

| Card | Takes | Watch for |
| --- | --- | --- |
| 151 | Built: the [`app-writers` story](base-world.md#app-writers) has the grants above (`gate`), a `contents:write` variant (`mender`), a second App (`critic`) and a read-only control (`watcher`) | Make tokens with `apptest`, not `token_issued`: a fixed token that names no installation is the bot's first |
| 152 | Built: the grant and reach checks on both APIs and in the domain, the plain issue guard, and the refusals of `AppWrite` | [How to test a write before enabling it](#what-the-code-does-now) |
| 153 | Built: [who wrote it](#who-wrote-it), and the refusal of an App that can't be rendered | Nothing to call: a REST operation in `conversationWrite`, or a mutation through `appMayComment` or `reviewPull`, has it. `TestConversationWriteListsEveryRoute` fails for a new comment or review route in neither `conversationWrite` nor its exceptions |
| 154 | Built: [marker comments](#marker-comments), and an issue comment's [viewer fields](#who-wrote-it) | For a `viewerCan*`, ask the mutation's own gate (`writeGateOf`) and guards, with a record of reach of its own (`withReached`): a query's fields resolve side by side |
| 155 | Built: [reviews](#reviews), without inline comments | `COMMENT` everywhere; dismissals only with `contents:write` and no review rule. A pending review's body can't be edited, for people either: submit with the new body |
| 156 | Built: [who a verdict counts for](#who-a-verdict-counts-for), and what later changes do to it | Merge attempts are a **person's**: an App's merge stays unmodelled |
| 157 | Built: [inline comments and threads](#inline-comments-and-threads), and the [viewer fields](#who-wrote-it) of review comments and threads | Resolving is GraphQL's alone and takes `mender`. In a list, don't ask `viewerCan*`: it loses the threads the App didn't start |
| 158 | [The consumer](#a-consumer-to-build-for) | With `gate`, "revisit the approval" is one that never counts: use `mender` for one that does. Changing the base is refused by name while an approval stands under a stale-dismissal rule (card 132): assert that, and exercise the retarget where it is supported |

Tests that pin today's refusals move with the rows: `writeAsEverything` ([write_test.go](../internal/github/rest/write_test.go)) follows `botWrites` by itself; `TestPullViewerCanAskThenTry` ([pr_viewer_test.go](../internal/github/graphql/pr_viewer_test.go)) expects the bot refused. A human's answers don't change in any card.

## Public observations

Read-only on 2026-12-22, about 02:50 to 03:05 UTC. REST comment lists as an anonymous viewer; the rest through `gh`. Public repositories only, no bodies copied. Settings, installations and when a grant changed are unknown.

- **Attribution.** The latest 100 conversation comments of `cli/cli` and of `vercel/next.js`, and review comments and reviews of the latter: every bot comment had `performed_via_github_app` set, and the review comments and reviews inspected had no such key. Associations were `CONTRIBUTOR` or `NONE`.
- **Attribution, again** (card 153, the same day, 04:13 to 04:18 UTC, through `gh` as an ordinary user, in both REST versions). 400 recent issue events in each of `vercel/next.js`, `cli/cli`, `kubernetes/kubernetes`, `home-assistant/core` and `microsoft/vscode`: every event whose actor was a bot had `performed_via_github_app: null`, by at least a dozen Apps and of kinds that include `labeled`, `closed`, `review_requested` and `review_dismissed`. Two `vercel/next.js` pull requests with dismissals by `vercel[bot]` read the same from the single event, the issue's events and the timeline, while that bot's `commented` items named its App and its `reviewed` items had no key. The few events with an App there were a person's or organisation's, by way of Copilot. Issues and pull requests a bot opened had `null` too.
- **Verdicts.** 320 pull requests, found by searching for 13 known review Apps, whose latest opinionated reviews were all by bots:

  | Bots' standing reviews | `authorCanPushToRepository` | `reviewDecision` | Pull requests |
  | --- | --- | --- | --- |
  | approvals | true | `APPROVED` | 167 |
  | approvals | true | `REVIEW_REQUIRED` | 27 |
  | with a change request | true | `CHANGES_REQUESTED` | 121 |
  | approvals | false | `REVIEW_REQUIRED` | 2, one repository |
  | approvals | false | `APPROVED` | 1, Copilot's |
  | mixed, a change request from one that can push | both | `CHANGES_REQUESTED` | 2 |

  So some bot approvals do count. The 27 may need more approvals or a code owner. The Copilot case contradicts "no write, no effect", at least where no rule is known, and Copilot may be special. Nothing here varies one thing at a time.

- **Threads.** In 25 recent pull requests reviewed by one App, 87 resolved threads were resolved by a bot, every one started by a bot. None was a person's thread resolved by a bot, which shows nothing either way. `resolvedBy` was as [above](#inline-comments-and-threads). That App (`coderabbitai`) asks for `contents:write` and `pull_requests:write`.

## Open questions

Each keeps its refusal until a capture settles it. The steps are in [App writer live evidence](../tasks/backlog/app-writer-live-evidence.md), and for verdicts in [verdict captures](../tasks/backlog/app-verdict-captures.md).

| Question | Until then | Card |
| --- | --- | --- |
| [P21](domain-pull-requests.md#open-questions): does a bot's approval count toward a rule, and is `contents:write` what decides it? | Served as I, by the verdict table | 156 |
| P21: a bot's login, type, association and `performed_via_github_app` | O and D above; served as I | 153 |
| P22: which routes and errors an App without Pull requests gets | no-grant | 152 |
| Does a `contents:read` App's change request block? Does its approval show without a rule? | Refused; where a later change leads there, `reviewDecision` and the merge are | 156 |
| Is eligibility judged by the token, the installation then, or the installation now? | Narrowed `contents` refused; else the installation now (I) | 156 |
| May an App dismiss its own approval, and on a protected branch? | Refused under a review rule | 155 |
| Does `contents:write` unlock resolution, and for another's thread? | Own thread only | 157 |
| Does an App's review end a team's request? | Refused | 155, 157 |
| May an App moderate others' comments, or write to a locked conversation? | Refused | 154, 157 |
| Can an installation token really use the replies endpoint? | Served | 157 |
| Who sees a private App in `performed_via_github_app`? | Everyone who can read the comment | 153 |
| What does an installation see as a private member's association? | Unchanged rule | 153 |
