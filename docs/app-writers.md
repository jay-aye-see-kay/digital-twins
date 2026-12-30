# App writers

> What a GitHub App's installation token can write on a pull request in the twin: a worked example to run, the grants, what each write answers, what is refused by name, and how sure we are of each rule.

An App can keep its own conversation comments ([marker comments](#marker-comments)), [react](#reactions), [review](#reviews), write [inline comments and answer threads](#inline-comments-and-threads), resolve the threads it started, report [checks](#checks), and [merge](#merges). It works over GraphQL and both REST versions, except that only GraphQL resolves threads. Whether its verdict counts depends on [its `contents` grant](#who-a-verdict-counts-for).

What people answer, and what the App itself writes, reach it as [webhooks](webhooks.md#events): `pull_request_review`, `pull_request_review_comment`, `pull_request_review_thread` and `issue_comment`, the last for an App with Issues.

**All of it is offline and believed.** No recording of GitHub has an installation token writing any of this. Test a consumer against it, and don't take a pass as proof of what GitHub does.

Not supported, and refused: an App opening, editing or reverting a pull request, asking for reviewers, writing to plain issues, pinning, minimizing, marking files viewed, or using auto-merge; and user-to-server tokens. An App's own administration is out of scope here ([server](server.md#apps) has what there is).

To start an App of your own, copy [`examples/reviewer`](webhooks.md#a-worked-example), which decides by itself, from its webhook. The gate below is the same work told what to do by a test, with each write and refusal spelled out.

## A review gate

`TestAppReviewGate` ([app_review_gate_workflow_test.go](../internal/server/app_review_gate_workflow_test.go)) is a whole consumer, to read top to bottom: an automated review gate on alice's pull request in a private repository. The owner protects `main` through GitHub's own API, and from then on that rule holds the merge. It uses HTTP and `git push` alone.

    nix develop
    go test -v -run TestAppReviewGate ./internal/server    # the steps, then the refusals
    mise run contracts                                     # each as a registered example, with its source and limits

| Step | What happens | Who, and the grant it takes |
| --- | --- | --- |
| 1 | Exchange the App's JWT for a token; read the pull request, its files and its diff. Owen protects `main` and reads the rule back: the merge is `BLOCKED` | `gate`: `contents:read`, `pull_requests:read`; owen: admin |
| 2 | Start a check run on the head, `in_progress` | `gate`: `checks:write` |
| 3 | Look for its marker comment by author and body, and post it; edit that one from then on | `gate`: `pull_requests:write` |
| 4 | Submit a `COMMENT` review with an inline comment | `gate`: `pull_requests:write` |
| 5 | Approve, and complete the check. `gate`'s approval shows and doesn't count; `mender`'s counts. Alice resolves the two open threads, dana's and `gate`'s | `mender`: `contents:write` too |
| 6 | Alice pushes, and the tokens have expired. With new ones: the check stays on the old commit, the marker keeps its ID, the inline comment's thread is outdated and still resolved, both approvals are dismissed | `gate` |
| 7 | Check the new head; start a thread. Approved and with the check green, that thread alone holds the merge. Then fail the check too; bob dismisses the approval | `gate`, and `mender` for the thread and the approval |
| 8 | Alice changes the base to `release` and back. The head, its checks and the threads stay; the diff changes | — |
| 9 | Alice answers; `mender` approves and resolves its thread; `gate` passes the check. Each is needed. `gate` may not merge; `mender` does | `mender`: `contents:write` |
| 10 | Everything reads the same over both REST versions and GraphQL, to each App and a member, and after a replay. An outsider finds nothing | — |

- **Two Apps**, because one grant decides so much. `gate` can report but not decide: without `contents:write` its approval never counts, its request for changes is refused, and it can neither resolve a thread, dismiss a review nor merge. A real App with `contents:write` can play both.
- **GitHub's rule decides what blocks**, not the consumer: one approval that a push dismisses, the check `gate` from that App alone (pinned by `app_id`), and [conversations resolved](domain-branch-protection.md#what-a-rule-does-to-a-merge). The consumer decides only what to say, and when its own thread is settled. The rule doesn't include admins, so owen [could get past it](domain-branch-protection.md#who-gets-past).
- **Every open thread blocks**, whoever started it. An App can resolve only its own, and only with `contents:write`, so a person has to resolve dana's and the one `gate`'s comment on the diff starts.
- **The merge is the App's**, `mender`'s. Until everything the rule asks for is there, it is refused in the same words as bob's, a person with write. The refusal names one thing at a time: the approval, then the threads, then the check (the order and the threads' words are guesses).
- **`mender`'s approval is dismissed** in step 7, by a person here; an App with `contents:write` [could too](#who-a-verdict-counts-for). It has to go before step 8: a change of base under an approval that might be dismissed is refused.
- **`/__control` is used once**, to let two hours pass.
- **Check runs are read by commit**, not from `statusCheckRollup`, which takes `statuses:read` as well ([checks](checks.md)).

`TestAppReviewGateRefusals`, beside it, asks for what the gate can't do and checks that nothing is appended: a new base while an approval stands under a rule that dismisses stale ones (refused to people too), a new base or auto-merge by an App, a merge or an update of the branch without `contents:write`, a request for changes or a dismissal without `contents:write`, a dismissal under a rule that names who may and not the App, resolving without `contents:write` or in another's thread, another App's check run, and reading or changing the branch's rule without `administration`.

**By hand**, or from a consumer in another language, run the same world and sign the App's JWT with its fixture key (`API` is any free port):

```sh
API=localhost:8080
BIN=$(mktemp -d) && go build -o "$BIN/" ./cmd/github-twin ./cmd/app-key
"$BIN/github-twin" --addr "$API" --clock-run --seed-file internal/world/stories/app-writers.jsonl &
TWIN=$!
curl -s --retry 60 --retry-connrefused --retry-delay 1 -o /dev/null $API/__control/status
KEY=$BIN/gate.pem && "$BIN/app-key" gate > "$KEY"
b64() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
now=$(date +%s)
claims=$(printf '{"alg":"RS256","typ":"JWT"}' | b64).$(printf '{"iss":"fake-client-gate","iat":%d,"exp":%d}' $((now - 60)) $((now + 540)) | b64)
JWT=$claims.$(printf %s "$claims" | openssl dgst -sha256 -sign "$KEY" -binary | b64)
ID=$(curl -s -H "Authorization: Bearer $JWT" $API/orgs/acme/installation | jq .id)
TOKEN=$(curl -s -X POST -H "Authorization: Bearer $JWT" $API/app/installations/$ID/access_tokens | jq -r .token)
curl -s -H "Authorization: Bearer $TOKEN" -H 'Accept: application/vnd.github.diff' $API/repos/acme/shop/pulls/1
curl -s -H "Authorization: Bearer $TOKEN" $API/repos/acme/shop/issues/1/comments -d '{"body":"<!-- gate:marker --> hello"}' | jq .html_url
```

Then protect `main` as its owner. The merge is held from here on, until `gate` has passed the check of that name, an approval counts and every thread is resolved:

```sh
OWNER="Authorization: Bearer fake-token-owen"
APP=$(curl -s -H "$OWNER" $API/apps/gate | jq .id)
curl -s -X PUT -H "$OWNER" $API/repos/acme/shop/branches/main/protection -d '{
  "required_pull_request_reviews": {"required_approving_review_count": 1, "dismiss_stale_reviews": true},
  "required_status_checks": {"strict": false, "checks": [{"context": "gate", "app_id": '"$APP"'}]},
  "required_conversation_resolution": true,
  "enforce_admins": false,
  "restrictions": null
}' | jq .
curl -s -H "Authorization: Bearer $TOKEN" $API/repos/acme/shop/pulls/1 | jq -r .mergeable_state    # blocked
curl -s -X PUT -H "Authorization: Bearer fake-token-bob" $API/repos/acme/shop/pulls/1/merge -d '{}' | jq -r .message
```

Stop it from the same shell:

```sh
kill "$TWIN" && wait "$TWIN"
rm -r "$BIN"
```

`mender`, `critic` and `watcher` work the same way. The world, its Apps and its people are in [base world](base-world.md#app-writers). To merge as the App, make `mender`'s token the same way and `PUT` as bob does above. A rule can also be set by an App with `administration:write` ([over REST](domain-branch-protection.md#reading-and-writing-rules)), or in a seed ([its JSON](domain-branch-protection.md#causes)).

## How sure we are

| Label | Meaning |
| --- | --- |
| **D** documented | GitHub's pinned specs (`specs/github/`) or its public docs, read 2026-12-22, say it of installation tokens |
| **R** recorded | A capture shows it. **No capture has an installation token writing any of this**; an R below is a human's |
| **O** observed | Seen by hand on public repositories on 2026-12-22 ([what was seen](#public-observations)). We don't control those settings, so an O supports a rule and never proves it |
| **I** inferred | Believed: carried over from a rule for people, from REST to GraphQL, or from an O |
| **U** unknown | No basis to choose. The twin refuses by name |

A test that passes offline changes no label. Milestone scopes, MET and the replay's denominators don't change because of this work.

The live evidence is blocked: `ghtwin-app-writer` is registered but can't be installed ([test org](test-org.md), [card 046](../tasks/ready/046-test-org-personas.md)). [Open questions](#open-questions) lists what to capture when it can.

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
| … in REST: `installationGate` ([apps_auth.go](../internal/github/rest/apps_auth.go)) | For every operation in `conversationWrite` or `mergeWrite`, before the handler runs |  |
| … in GraphQL: `checkRepoReach` ([mutation_check.go](../internal/github/graphql/mutation_check.go)) | From `appMayComment` for comments, `reviewPull` for reviews, review comments and threads, `lifecyclePull` for merges, once the subject is found. `nodeGate` asks it earlier, for a mutation that refuses some input or state of its own first |  |
| … and if a mutation forgets: `requireReach` ([mutation.go](../internal/github/graphql/mutation.go)), as REST's `writeGated` | Was reach checked, in this request, on the repository each event names? If not, a twin error, and nothing is appended. The settings mutations are exempt by name (`reachUnchecked`) | The request |
| `renderable` (REST: noted by `installationGate`, refused by `commandEvent` and `commandAll`), `checkCallerWritable` (GraphQL: from the same three) | Can REST serve the App, with a homepage and permissions? If not, unsupported, before anything is appended | The token's App |
| `plainIssueComment` (REST), `appMayComment` (GraphQL) | Is it a plain issue? Without `issues:write`, no-grant; with it, unsupported | The token |
| `reviewwrite.AppWrite` ([reviewwrite.go](../internal/github/reviewwrite/reviewwrite.go)), from both APIs once the subject is found | Is it another actor's comment or review comment, or a locked conversation? Then unsupported, for every App and token | The object |
| `reviewwrite.AppVerdict` (from `pullwrite.Review`) and `AppDismissal` (from both APIs), before a review write appends | Is it a verdict whose effect isn't known, with threads or without, or a dismissal without `contents:write`? Then unsupported | The token, as narrowed, its installation (`Grant.Installed`), and for a verdict the base branch |
| `reviewwrite.AppResolution` (GraphQL alone: REST resolves nothing) | Did another actor start the thread, by its first comment's author? Then unsupported | The object |
| `pullwrite.AppPushesHead` ([pullwrite.go](../internal/github/pullwrite/pullwrite.go)), from both APIs before a branch is updated | Does the token hold `contents:write`, and cover the head's repository? If not, no-grant | The token, as narrowed |
| `commentAccess`, `reviewAccess`, `threadAccess`, `pushAccess` ([app_access.go](../internal/eventlog/prdomain/app_access.go)) | Does the **event's** installation grant the write on this repository (`BotGrant`)? If not, `ErrAppPermission`, which both APIs answer as no-grant | The installation, at the event |
| `orgdomain.CheckActing` ([state.go](../internal/eventlog/orgdomain/state.go)) | Does the event's installation exist, is it the actor's App's, and is it not [suspended](server.md#apps)? | The event |
| `PermissionOf` and `BotLevel` | The bot's role: admin with `administration:write`, write with `contents:write`, else read. Still asked, besides the grant: a dismissal needs write, which for a bot means `contents:write` | The installation |

An event keeps its installation, not its token or the token's narrowing (`Writer.Append`, [write.go](../internal/twin/write.go)). So the API checks the token, the domain checks the installation, and replay needs no live token. Don't put a token in an event, and don't raise `BotLevel` for `pull_requests:write`: that would also let the bot push.

> **Warning: the domain can't see a token's narrowing.** It judges a bot by its installation. A token narrowed to `contents:read` still has its installation's `contents:write` in every domain check, and one narrowed to some repositories still has them all. So a rule that depends on contents (or administration), or on reach, must be checked against the token by the API, before it appends. `Repository.Permission`, as the API reads it, is the token's own.

Rules that still turn on the bot's role, and who checks the token for each:

| Rule | The domain's check, and the token's |
| --- | --- |
| Whether a verdict counts | `Voter.Counts`: the installation's `contents` now. `AppVerdict` asks the same of the installation, and refuses a token narrowed below it, before a verdict is appended |
| Dismissing a review | `ReviewDismissed` needs write, and [to be let](domain-branch-protection.md#what-a-rule-does-to-a-merge) by a rule that names who may. `AppDismissal` asks the token's `contents` first, not its role, which `administration` raises too |
| Resolving another actor's thread | `authorOrWrite` allows write. The token's `contents:write` is checked (`mutationWrites`), then whose thread it is (`AppResolution`) |
| Merging, and updating a branch | `pushAccess` asks the installation's `contents`, not the role. The token's is asked by the write gate for a merge, and by `AppPushesHead` for an update |
| Getting past a branch's rule | `WhoPasses`: the bypass list, and `administration:write` on the installation, refused by name (B13) even to a token narrowed off it |
| `viewerCan*` on an issue comment, a review, a review comment and a thread | For an App each asks its mutation's own gate and guards |

The domain's rule holds for seeded events too: a story's App needs the grant when it writes. The domain doesn't refuse a plain issue's comment by an App with `issues:write`: that is the APIs' unsupported case, not a rule of GitHub's. GitHub Actions' bot has no installation: with a [job's token](actions.md#job-tokens) the job's permissions are checked in its place, and what a seed tells of it without a job isn't checked.

Not closed: a repository's settings answer as to a reader, not no-grant, on a public repository outside a selected installation ([backlog](../tasks/backlog/app-administration-reach.md)).

**Testing a write before it is enabled.** `f.openToApps(...)`, in the REST and GraphQL packages' tests (`app_access_test.go`), serves the fixture's twin with the named operations or mutations open to Apps. It passes a copy of the table to the unexported `newAPI`; `New`, which the binary uses, always passes the real one. To enable a write, change the App column of its row in the [operations table](../internal/github/optable/optable.go) and its row in `mutationWrites`, and take it out of the `openToApps` calls, which fail for a write that is already open. REST's tests open `closedConversationOps()`, derived from the route table and the operations table: empty now, and there for the next one. The tables there (`TestAppConversationAccess` and `TestAppConversationReach`, and their GraphQL twins) then test it as served.

## Grants

| Write | Grant | Sure |
| --- | --- | --- |
| Pull request conversation comment, REST | `pull_requests:write` **or** `issues:write` | D: "at least one of" ([issue comments](https://docs.github.com/en/rest/issues/comments)) |
| The same on a **plain issue** | `issues:write`; `pull_requests:write` alone doesn't do | I: the docs give both permissions for one endpoint and don't split them by subject |
| Reviews and review comments, REST | `pull_requests:write` | D ([permission table](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps), [reviews](https://docs.github.com/en/rest/pulls/reviews), [review comments](https://docs.github.com/en/rest/pulls/comments)) |
| Dismissing a review | `pull_requests:write`; on a protected branch also an administrator or someone listed as able to dismiss | D for both: `dismissal_restrictions` lists `apps`. That the second is asked only under a rule that has the list is I, from _about protected branches_ |
| The same writes, GraphQL | As REST's | I: GitHub publishes no permissions per mutation, and [says to test](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/choosing-permissions-for-a-github-app#choosing-permissions-for-graphql-api-access) |
| Resolving and unresolving a thread | `pull_requests:write` **and** `contents:write` | I, from public reports ([threads](#inline-comments-and-threads)) |
| Merging, now or asynchronously, and reading the asynchronous result, REST | `contents:write` alone | D ([permission table](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps), read 2026-12-23) |
| Updating a pull request's branch, REST | `pull_requests:write`, **and** `contents:write` on the head's repository | D: the same table, and the operation's own note |
| The same, GraphQL | As REST's | I |
| Check runs and suites | `checks:write` | D for REST, I for GraphQL |
| A reaction to a pull request or to a conversation comment, REST | `issues:write`; `pull_requests:write` doesn't do | D: the [permission table](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps) lists the four operations under "Issues" alone, as [each one's page](https://docs.github.com/en/rest/reactions/reactions) does (read 2026-12-28) |
| A reaction to a review comment, REST | `pull_requests:write` | D: the same two pages |
| The same, GraphQL, and a reaction to a review | As REST's; a review's as a review comment's | I |

**The reply conflict.** Both pinned REST descriptions mark `pulls/create-reply-for-review-comment` `enabledForGitHubApps: false`, alone among these operations. The endpoint's page and the permission table list installation tokens with `pull_requests:write`. The twin follows the two pages (I). `pulls/create-review-comment` with `in_reply_to` has no such conflict. `pulls/update-branch` is marked the same way, and contradicted by the table and by its own note about "a request on behalf of a GitHub App"; the twin lets an App make it (I).

## Refusals

Nothing is appended before any of these.

| Name | When | REST | GraphQL | Sure |
| --- | --- | --- | --- | --- |
| **no-grant** | The token lacks the permission, narrowed away or never held | 403 `Resource not accessible by integration` | `FORBIDDEN`, same words | D for the 403 status; I for the REST words. GraphQL: the docs say a 401 response, public reports show an error with these words; the type is I |
| **no-reach, public** | A public repository the token or installation doesn't cover | as no-grant | as no-grant | I |
| **no-reach, private** | A private one | 404 | `NOT_FOUND` | I |
| **dead token** | Expired, revoked or uninstalled | 401 `Bad credentials` | 401 | The twin's rule today ([server](server.md#apps)) |
| **hidden** | Another actor's pending review | 404 | `NOT_FOUND` | R for people, I for an App |
| **unsupported** | Any U below | 501 naming the case | `NOT_IMPLEMENTED` naming the case | The twin's own, never GitHub's answer |

An App's unsupported cases, each named in its refusal (those both APIs share are in [`reviewwrite`](../internal/github/reviewwrite/reviewwrite.go)):

| Case | Where |
| --- | --- |
| Editing or deleting **another actor's** conversation comment | `AppWrite` |
| Any plain issue comment, even with `issues:write` (without it: no-grant) | `plainIssueComment`, `appMayComment` |
| Writing to a **locked** conversation. The domain asks for write, which for a bot means `contents:write`; whether GitHub does is U. Discarding or editing its own review there is refused too | `AppWrite` |
| A verdict or dismissal outside [the supported cases](#who-a-verdict-counts-for) | `AppVerdict`, `AppDismissal` |
| `reviewDecision`, and a merge by anyone, while they turn on an App's verdict whose effect [became unknown](#who-a-verdict-counts-for) | `UnknownDecision` |
| Resolving or unresolving a thread **another actor** started, one the App replied in included | `AppResolution` |
| Any field of a thread's `resolvedBy` that a `Bot` hasn't, when a bot resolved it (not of a bot in `participants`) | `botAsUser` |
| Editing or deleting **another actor's** review comment | `AppWrite` |
| Any write whose App is registered without a homepage or permissions, which REST can't render (as `checkAppWritable` does for checks) | `renderable`, `checkCallerWritable` |

What `reviewwrite` already refuses for people (a pending review's body edit, a reply to a reply, deleting a thread's first comment while it has replies, and the rest) stays refused for an App. A reply in another actor's pending review counts, hidden as it is, in the same words ([backlog](../tasks/backlog/hidden-reply-deletion.md)).

## Operations

Both REST versions have every REST operation here, with the same grants. "Success" is I for an App in every row but the controls, whatever its grant's label. "Reads back" means through **both** APIs, with a fresh token, and after replay.

### Marker comments

| REST | GraphQL | Expected | Refused | Reads back |
| --- | --- | --- | --- | --- |
| `issues/create-comment` | `addComment` | 201 with `Location`; the payload's edge | no-grant, no-reach, plain issue, locked; blank body 422 (R, people) | One more comment, by the bot, last by ID; the pull request's `updatedAt` moves |
| `issues/update-comment` | `updateIssueComment` | 200, same ID, for the bot's own | another actor's; blank body | Same count and ID, new body, later `updatedAt` |
| `issues/delete-comment` | `deleteIssueComment` | 204; the payload, for the bot's own | another actor's; gone already 404 | Absent from both lists; a human's comment still there |
| `issues/list-comments`, `issues/get-comment` | `PullRequest.comments`, `node(id:)` | The marker is found by author and body | needs `issues:read` or `pull_requests:read` (D) | — |

`TestAppMarkerLifecycle` and its neighbours ([app_marker_workflow_test.go](../internal/server/app_marker_workflow_test.go)) run it over the public server, and replay the log with every writing token revoked. To know:

- A person moderates the bot's comment by the rules for anyone's: an admin edits it, write deletes it. It stays the bot's.
- With `issues:write` alone an App may post, but not read the pull request. `addComment` then makes the comment and answers `subject` as `FORBIDDEN` beside it, by the twin's rule for reading a pull request (I).

GitHub has no "upsert": finding the marker and choosing create or update is the consumer's job.

### Reactions

| REST | GraphQL | Expected | Refused | Reads back |
| --- | --- | --- | --- | --- |
| `reactions/create-for-issue`, `create-for-issue-comment`, `create-for-pull-request-review-comment` | `addReaction`, on a review too | 201 with the reaction, the bot's; the same again 200 with the first, and nothing appended | no-grant, no-reach, plain issue, locked; a content outside the eight 422 (R, people) | One more in the list and the rollup, `user` the bot with `type` `Bot`; GraphQL's `Reaction.user` null and the group's `reactors` the `Bot`; no `updatedAt` moves |
| `reactions/delete-for-issue`, `delete-for-issue-comment`, `delete-for-pull-request-comment` | `removeReaction` | 204, for the bot's own | another actor's 403 "Must have admin rights to Repository.", as for a person (I); gone already 404; GraphQL FORBIDDEN for one it hasn't | Absent from the list and the counts |

`TestAppReactions` in each API's package runs the table of tokens against subjects; in GraphQL each asks `viewerCanReact`, then tries. To know:

- **An App reacts to anybody's comment**, unlike editing one: nothing of the comment changes.
- **Reacting to a pull request takes `issues:write`**, though it is a pull request, and reacting to a line's comment `pull_requests:write`: an App that reviews and acknowledges commands with 👀 needs both. With `issues:write` alone it reacts to a pull request that it can't read, as it [comments on one](#marker-comments).
- **A plain issue's reaction is unsupported**, with `issues:write` too, as every write there by an App. **A locked conversation's** is unsupported in an App's words; [a person's is too](domain-issues.md#assignees-and-reactions).
- **The domain doesn't ask the installation's grant** for a reaction, as it does for a comment: worlds saved before this, the base world among them, tell of a bot that reacted with `pull_requests:write` alone, and must still load. Each API checks the token, and a seed may tell of any bot's reaction.

### Reviews

| REST | GraphQL | Expected | Refused | Reads back |
| --- | --- | --- | --- | --- |
| `pulls/create-review` with `event: COMMENT` | `addPullRequestReview` | 200, `COMMENTED` | no-grant, no-reach, locked, a pending review already | State, author, commit, `submittedAt`; no change to `reviewDecision` |
| … `APPROVE`, `REQUEST_CHANGES` | same | 200, the state | also: its own pull request (422, R for people); [unsupported verdicts](#who-a-verdict-counts-for) | Also `latestReviews` and `reviewDecision` |
| … no `event` | same, no `event` | 200, `PENDING`, no `submitted_at` | a second pending review | Seen by any token of the same App; hidden from everyone else, other Apps included |
| `pulls/submit-review` | `submitPullRequestReview` | 200, same ID | another actor's: hidden; head moved since; verdict cases | As a direct submission |
| `pulls/delete-pending-review` | `deletePullRequestReview` | 200, the review as it was | submitted already; another actor's: hidden | Gone, with its comments |
| `pulls/update-review` | `updatePullRequestReview` | 200, own submitted review | another actor's; pending; blank | New body, same state |
| `pulls/dismiss-review` | `dismissPullRequestReview` | 200, `DISMISSED` | see below; no message; a comment-only review | State on both; a `review_dismissed` event with the bot as actor; `reviewDecision` |

`TestAppReviewSubmission` and its neighbours ([app_review_workflow_test.go](../internal/server/app_review_workflow_test.go)) run it over the public server and replay the log with the writing tokens revoked. To know:

- **Inline comments** (REST's `comments`, GraphQL's `threads` and deprecated `comments`) go with it, and change nothing about its verdict: `AppVerdict` is asked of a review with threads, sent at once or submitted from a draft, as of one without.
- Pending reviews are keyed by the bot's login, so any token of the App owns one. A push after it started leaves it on the old commit, when it can be discarded but not submitted, as a person's.
- A review's `commit` over GraphQL takes `contents:read` in a private repository, on the answer to a write too: without it the review is written, and `commit` is null beside a `FORBIDDEN` ([who may read it](domain-git.md#who-may-read-it)). REST's `commit_id` doesn't.
- A bot's review ends nobody's review request. A person dismisses a bot's verdict by the rules for anyone's.
- **Its own pull request.** An approval is the 422 (REST) or `UNPROCESSABLE`, whatever the token's contents. As for people, REST answers a request for changes, and any verdict that submits a pending review, 501: GitHub's words there aren't recorded.

### Who a verdict counts for

One rule says whose verdict counts, `prdomain.Voter.Counts` ([merge.go](../internal/eventlog/prdomain/merge.go)), and one adds them up, `prdomain.Decide`. The merge gate (`Domain.decision`), the projection (`writeDecisions` in [decision.go](../internal/projection/prproj/decision.go)) and what the APIs accept (`reviewwrite.AppVerdict`) all ask it. A bot is judged by its installation's `contents`, never its role, which `administration` raises too.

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

(A change of base is refused while an approval stands and either rule dismisses stale ones.)

**Unknown is refused, not guessed**, and only where the answer turns on it. If every way the unknown verdicts could count gives the same decision, that is served: a person's change request, say, or a person's approval where no rule asks for more. Otherwise:

|  | Answer |
| --- | --- |
| `reviewDecision` | `NOT_IMPLEMENTED` on that field alone; the rest of the pull request reads as usual |
| A merge, and `mergeStateStatus` and `mergeable_state` | As usual if the rule asks for no approval, or is unmet either way. Else the merge is unsupported by name (501, `NOT_IMPLEMENTED`), and the state is `UNKNOWN`, or `BLOCKED` where a required check blocks |
| A merge by [someone who gets past](domain-branch-protection.md#who-gets-past) the reviews | Goes ahead; `merge-async` without `bypass_rules` is unsupported |

`UNKNOWN` is a real value ("cannot currently be determined"), used so that REST's whole pull request needn't fail; GitHub wouldn't stay there. A person clears it by dismissing the review; so does the App by reviewing again, where it may.

A bot with `administration:write` and no `contents:write` is a writer to `latestOpinionatedReviews(writersOnly: true)` and `authorCanPushToRepository`, which read its role; only the decision treats it as unknown.

GitHub Actions' bot is unknown throughout, whether a seed tells of its review or a [job](actions.md#job-tokens) asks for one, which is refused: whether it may approve is a setting of its own ([A54](actions.md#open-questions)).

**A code owner's approval, and one of the last push.** An App's counted approval is one of the last push, if the App didn't push it and approved after it, and never a code owner's: a CODEOWNERS file can't name an App in a way the twin models ([B18](domain-branch-protection.md#open-questions)). An approval that isn't counted is neither. So under "require review from code owners" a person who owns the files must approve beside the App, and under "require approval of the most recent push" the App can approve a fix that a person pushed, not its own ([the rules](domain-branch-protection.md#what-a-rule-does-to-a-merge)). `TestConsumerNeedsAnOwner` plays it.

**Dismissal.** By hand: supported with `contents:write` on both token and installation, for its own review or another's (I: "anyone with write permissions" can dismiss). Refused with `contents:read` (U: the endpoint's grant is only `pull_requests:write`, but the domain asks for write). Under a rule that names who may dismiss, the App must be one of them (D: the list has `apps`); one that isn't is refused by name ([B24](domain-branch-protection.md#open-questions), or B13 with `administration:write`). A person dismisses a bot's verdict by the rules for anyone's. Stale dismissal is not an App's write: a push does it to a bot's approval, counted or not, as to a person's (R for people, I). GitHub documents it as happening when the **diff** changes; the twin dismisses on any move of the head.

### Inline comments and threads

| REST | GraphQL | Expected | Refused | Reads back |
| --- | --- | --- | --- | --- |
| `pulls/create-review-comment` | none that publishes at once: `addPullRequestReview` with `threads` and `event: COMMENT` | 201 with `Location`; a one-comment `COMMENTED` review | no-grant, no-reach, locked, place not in the diff | Comment, its review, and a GraphQL thread with the same path, line and side |
| `pulls/create-review` with `comments` | `addPullRequestReview` with `threads` | As the review | as the review | As above, under one review |
| none | `addPullRequestReviewThread` | A thread in the bot's pending review, starting one if needed | another actor's pending review: hidden | Pending until submitted |
| `pulls/create-reply-for-review-comment`, or `in_reply_to` | `addPullRequestReviewThreadReply` | 201; the comment. Any published thread, human or bot | a reply to a reply | Same thread, `in_reply_to_id`, its own review |
| `pulls/update-review-comment` | `updatePullRequestReviewComment` | 200, own | another actor's; pending | New body, `isResolved` unchanged |
| `pulls/delete-review-comment` | `deletePullRequestReviewComment` | 204, own | another actor's; a first comment with replies | Gone; its review too if left empty |
| **none** | `resolveReviewThread`, `unresolveReviewThread` | The bot's own thread, with `contents:write` | `contents:read`: no-grant; another actor's thread: unsupported | `isResolved`, `isCollapsed`, `resolvedBy`; REST shows nothing |

**Resolution needs more than replying.** Two projects report `Resource not accessible by integration` with `pull_requests:write` and `contents:read` ([leveret#140](https://github.com/leveret-dev/leveret/issues/140), an App; [pr-guardian#17](https://github.com/ksprashu/pr-guardian/issues/17), a workflow token). Both only suspect `contents:write`; neither tested it. Public Apps do resolve their own threads, and the one checked asks for `contents:write`. For people, the author of the pull request or anyone with write may resolve (D). So the grant is I, and another actor's thread is U. The token and the domain both ask for the two grants, and `AppResolution` refuses another actor's thread. Who started a thread is its first comment's author: a reply doesn't make it the App's.

**`resolvedBy` is a `User` in the schema, and a bot can be one.** GitHub shows a `User` with the bot's `BOT_` ID, its `[bot]` login, and a URL under `github.com/slug%5Bbot%5D` (O), and so does the twin (`resolverModel`, [convert_pr.go](../internal/github/graphql/convert_pr.go)), to every viewer. The other fields a `Bot` has too (`databaseId`, `avatarUrl`, the times) read as the bot's (I). The rest of `User`'s (`name`, `email`, `followers`, `viewerCanFollow` and so on) are `NOT_IMPLEMENTED` for a bot (`botAsUser`, [gate.go](../internal/github/graphql/gate.go)): what GitHub says there is U. A nullable one is null beside its error; a non-null one nulls `resolvedBy`, and never the thread. A bot among a pull request's `participants` is a `User` too, and answers those fields as a person with an empty profile would, which is [doubtful](../tasks/backlog/bot-participants.md).

`TestAppThreadLifecycle` and its neighbours ([app_thread_workflow_test.go](../internal/server/app_thread_workflow_test.go)) run it over the public server, compare what both REST versions and GraphQL read, and replay the log with the writing tokens revoked. To know:

- **Everything but resolving takes `pull_requests:write` alone**, on a token narrowed to just that too.
- **`addPullRequestReviewComment`**, deprecated, isn't in the table, and is open for what the twin does for people: a reply (`inReplyTo`), and a new comment by `position` in the App's own pending review. A new one without a pending review is refused, as a person's is: whether GitHub starts one or publishes the comment isn't known.
- **A reply joins the App's pending review** over GraphQL if it has one, as a person's does; without one it is published at once. REST refuses a comment or reply from anyone with a pending review.
- **A push** that changes the line leaves the thread outdated, where it was made. It can still be answered, and resolved.
- **Resolving moves nothing else**: not the pull request's `updatedAt`, and nothing REST reads. An edit of a comment leaves its thread resolved, and so does a reply (R for people that REST has no field; I for the rest).
- A bot's inline comment ends nobody's review request. A person deletes it with write, resolves its thread by the rules for anyone's, and an admin's edit of it is refused by name, as of anyone's.
- **"Blocking"** means unresolved, under a rule that [requires conversations resolved](domain-branch-protection.md#what-a-rule-does-to-a-merge). `TestConsumerAppHoldsMerge` holds a person's merge with an App's thread alone.

### Checks

| REST | GraphQL | Grant | Use |
| --- | --- | --- | --- |
| `checks/create`, `checks/update` | `createCheckRun`, `updateCheckRun` | `checks:write` | 201, 200; another App's run is not found; a user is refused. The [review gate](#a-review-gate) uses both over REST |
| `checks/create-suite`, `checks/rerequest-suite`, `checks/rerequest-run` | `createCheckSuite`, `rerequestCheckSuite`; none for a run | `checks:write` | As any App's |
| `checks/set-suites-preferences` | `updateCheckSuitePreferences` | `administration:write` | As any App's |
| `repos/create-commit-status` | none | `statuses:write` | By `statusAccess`: the resource's own grant, not `BotLevel` |

[Checks](checks.md) describes them. They are tested offline and not recorded.

### Merges

| REST | GraphQL | Expected | Refused | Reads back |
| --- | --- | --- | --- | --- |
| `pulls/merge` | `mergePullRequest` | 200; the payload | no-grant, no-reach; what the base's rule holds, in a person's words | Merged by the bot, in both APIs and a clone |
| `pulls/merge-async`, `pulls/get-merge-async-result` | none | 202, then `merged`, or `enqueued` with a [merge queue](merge-queue.md#refusals) | the same; another caller's result | As above |
| `pulls/update-branch` | `updatePullRequestBranch` | 202; the payload | no-grant, no-reach; what is refused to people | The head is a merge commit by the bot |
| none | `enqueuePullRequest`, `dequeuePullRequest` | the entry, its `enqueuer` the bot | no-grant; what is refused to people ([merge queue](merge-queue.md#refusals)) | Merged by the bot once it lands |

`TestAppMergesPull` ([app_merge_workflow_test.go](../internal/server/app_merge_workflow_test.go)) updates, approves, checks and merges a pull request over each API; `TestAppMergeAccess` and its GraphQL twin have the grants. All of it is I but the grants. To know:

- **The base's rule** holds an App as [it does a writer](domain-branch-protection.md#who-gets-past), and its own approval counts like any other with `contents:write`. It gets past only by being on the bypass list. With `administration:write` it is refused by name where an admin would get past (B13).
- **The bot** is `merged_by`, `mergedBy`, the actor of `merged`, `closed` and, under `delete_branch_on_merge`, `head_ref_deleted`. In git it is who a person who merges would be: a merge commit's author, a rebase's committer. A squash is its pull request's author's, whoever merges (R for people).
- **With `contents:write` alone** `mergePullRequest` merges, and answers `pullRequest` as `FORBIDDEN` beside it, as [`addComment`](#marker-comments) does `subject`.
- **A head in a fork** is no-grant for an update: a token covers one account's repositories, and a fork is in another's. Merging one is as for a person.
- **A locked conversation** doesn't stop a merge or an update: a lock is on comments.
- Auto-merge, a revert, `repos/merge` and the refs APIs stay closed to Apps.

## Who wrote it

The App comes from the event's actor, never from whoever is reading.

| Field | Comment | Review | Review comment | Sure |
| --- | --- | --- | --- | --- |
| REST `user` | `slug[bot]`, `type: Bot`, `BOT_` node ID | same | same | O |
| GraphQL `author` | `Bot`, login `slug`, page `/apps/slug` | same | same | O |
| `performed_via_github_app` | The App: `id`, `slug`, `client_id`, `node_id`, `owner`, `name`, `description`, `external_url`, `html_url`, times, `permissions`, `events`; no `installations_count` | **Omitted** | **Omitted** | D for the schemas in both versions; O for the contents and the omissions |
| … on REST's issue events and timeline | A `commented` item: the App, as the comment | A `reviewed` item: **omitted**. A `review_dismissed` event: **`null`**, as every bot's event observed | A `line-commented` item's comments: **omitted** | O; the schemas allow either on an event |
| `author_association` | `NONE`, or `CONTRIBUTOR` with commits | same | same | O (`read_assoc.go`) |

- A comment by a person has `performed_via_github_app: null`. A user-to-server token would make it an App's; those are out of scope.
- **An event's `null` is right.** GitHub sends a bot's `review_dismissed` with a null App, on pull requests where the same bot's comments name their App ([what was seen](#public-observations)). The actor says which bot it was.
- An App registered without its homepage or permissions has no object to send. Its writes are refused; a comment a seed gives it makes the lists that hold it 501, naming the reason.
- An issue a bot opened is still 501 ([backlog](../tasks/backlog/bot-opened-issues.md)).
- Whether another viewer sees a **private** App's object there is U: the Apps observed are public. The twin shows it to every reader of the comment (I), as check runs do theirs.
- `github-actions[bot]` reads the same way with its own App (O). Don't derive other Apps' rules from it: whether Actions may approve is a setting of its own.
- An installation isn't a member. What it sees as the association of a **private member** is U ([association](../tasks/backlog/installation-review-association.md)); leave the rule alone.

**Viewer fields.** `viewerCan*` on pull requests but the merge's below and `viewerCanReact`, and `viewerCanMinimize` everywhere here, are `NOT_IMPLEMENTED` for a bot ([resolver_pr_viewer.go](../internal/github/graphql/resolver_pr_viewer.go)). `viewerCanReact`, on a pull request, a conversation comment, a review, a review comment and a plain issue, says what `addReaction` would do (`appCanReact`). On a review comment `viewerCanUpdate`, `viewerCannotUpdateReasons` and `viewerCanDelete`, and on a thread `viewerCanReply`, `viewerCanResolve` and `viewerCanUnresolve`, say what their mutations would do, from their own gate and guards: true, false where that is no-grant, or the mutation's `NOT_IMPLEMENTED`. Resolving a thread already resolved is false, as for a person. `TestAppThreadViewerCan` asks, then tries the write. A review's `viewerCanUpdate`, `viewerCannotUpdateReasons` and `viewerCanDelete` ask their mutations' own gate and guards (`appMayReview`), except that deleting a submitted review is false, as for a person, where the mutation is `NOT_IMPLEMENTED`; `TestAppReviewViewerCan` asks, then tries the write. No field speaks for submitting or dismissing. On a pull request `viewerCanUpdateBranch` and `viewerMergeHeadlineText` and `viewerMergeBodyText` ask the merge mutations' gate and guards; `viewerCanMergeAsAdmin` is false, or `NOT_IMPLEMENTED` for an App with `administration:write` where an admin would get true (B13): `TestAppMergeViewerCan`. On an issue comment (`mayWrite`, [resolver_issue_comment.go](../internal/github/graphql/resolver_issue_comment.go)) each says to an App what its mutation would do, from the mutation's own gate and guards: true where it is accepted, false where it is no-grant, and the mutation's `NOT_IMPLEMENTED` where that is (another actor's comment, a locked conversation, a plain issue, and a pin, reaction or minimize with the grant). `viewerCannotUpdateReasons` follows `viewerCanUpdate`. `TestAppCommentViewerCan` asks, then tries the write.

**Asking `viewerCan*` of a list loses nodes.** These fields are non-null, so a `NOT_IMPLEMENTED` on one nulls its whole node: `comments { nodes { body viewerCanUpdate } }`, asked by an App, answers `null` and an error for every comment by somebody else, and `reviews` the same. So does `reviewThreads { nodes { viewerCanResolve } }` for every thread another actor started, comments and all, to an App with `contents:write`, and `viewerCanUpdate` for a review comment. What GitHub answers there is unknown, so the twin keeps the refusal. Instead select `viewerDidAuthor`, `author` and `body`, which every node answers, find the App's own, then ask `viewerCan*` of that node alone by its ID. `TestAppFindsItsOwn` ([app_viewer_test.go](../internal/github/graphql/app_viewer_test.go)) does so for both lists. A thread has no `viewerDidAuthor`: ask its first comment's, `comments(first: 1) { nodes { viewerDidAuthor } }`. A list of threads that selects no `viewerCan*` returns every one (`TestAppReadsThreads`, [app_thread_test.go](../internal/github/graphql/app_thread_test.go)).

## Public observations

Read-only on 2026-12-22, about 02:50 to 03:05 UTC. REST comment lists as an anonymous viewer; the rest through `gh`. Public repositories only, no bodies copied. Settings, installations and when a grant changed are unknown.

- **Attribution.** The latest 100 conversation comments of `cli/cli` and of `vercel/next.js`, and review comments and reviews of the latter: every bot comment had `performed_via_github_app` set, and the review comments and reviews inspected had no such key. Associations were `CONTRIBUTOR` or `NONE`.
- **Attribution, again** (the same day, 04:13 to 04:18 UTC, through `gh` as an ordinary user, in both REST versions). 400 recent issue events in each of `vercel/next.js`, `cli/cli`, `kubernetes/kubernetes`, `home-assistant/core` and `microsoft/vscode`: every event whose actor was a bot had `performed_via_github_app: null`, by at least a dozen Apps and of kinds that include `labeled`, `closed`, `review_requested` and `review_dismissed`. Two `vercel/next.js` pull requests with dismissals by `vercel[bot]` read the same from the single event, the issue's events and the timeline, while that bot's `commented` items named its App and its `reviewed` items had no key. The few events with an App there were a person's or organisation's, by way of Copilot. Issues and pull requests a bot opened had `null` too.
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

What only GitHub can answer. Each keeps its refusal, or its inferred rule, until a capture settles it. The steps are in the backlog: [live evidence](../tasks/backlog/app-writer-live-evidence.md) (the setup and safety rules, and the first questions), [verdicts](../tasks/backlog/app-verdict-captures.md), [threads](../tasks/backlog/app-thread-captures.md), [association](../tasks/backlog/installation-review-association.md) and [the rest](../tasks/backlog/app-remaining-captures.md).

| Question | Until then | Capture |
| --- | --- | --- |
| [P21](domain-pull-requests.md#open-questions): does a bot's approval count toward a rule, and is `contents:write` what decides it? | Served as I, by the verdict table | verdicts 1 |
| Does a `contents:read` App's change request block? Does its approval show without a rule? | Refused; where a later change leads there, `reviewDecision` and the merge are | verdicts 1 |
| Is eligibility judged by the token, the installation then, or the installation now? | Narrowed `contents` refused; else the installation now (I) | verdicts 3, 4 |
| May an App dismiss its own approval, and on a protected branch? | Yes, unless the rule names who may and not the App | verdicts 6, live evidence |
| Does a push dismiss a bot's stale approval as it does a person's? | It does, on any move of the head | live evidence |
| Does `contents:write` unlock resolution, and for another's thread? | Own thread only | threads, live evidence |
| Can an installation token really use the replies endpoint? | Served | threads |
| What is the rest of `resolvedBy` for a bot, and `viewerCan*` on what isn't the App's? | Refused by name | threads |
| Does a reply over GraphQL join the App's pending review? | It does | threads |
| What does an installation see as a private member's association? | Unchanged rule | association |
| P21: a bot's login, type, association and `performed_via_github_app` | O and D above; served as I | the rest |
| P22: which routes and errors an App without Pull requests gets | no-grant | the rest |
| May an App moderate others' comments, or write to a locked conversation? | Refused | the rest |
| Does `pull_requests:write` alone let an App react to a pull request, against the docs? What does `addReaction` ask on a review? May an App react on a plain issue? | No; `pull_requests:write`; refused | [reaction edges](../tasks/backlog/capture-reaction-edges.md) |
| [P24](domain-pull-requests.md#open-questions): does an App's review end a team's request? | It doesn't: a bot is in no team ([a member's does](domain-pull-requests.md#a-teams-request)) | the rest |
| Who sees a private App in `performed_via_github_app`? | Everyone who can read the comment | the rest |
| Does a change of base dismiss a stale approval, a person's or an App's? | Refused under a rule that dismisses them | [base changes](../tasks/backlog/capture-graphql-pull-lifecycle.md) |
