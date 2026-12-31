# Writes

> How to add a type of write, and an endpoint of GitHub's API that makes one. How a twin takes a write, once it is made, is in [state](state.md).

## Decisions

- **References are logins and `owner/name`, not IDs**, as people write them. They are matched case-insensitively and keep the case they were created with, as on GitHub. What has no name or number (a comment, a review) is referred to by its database ID.
- **One cause, one type** (`repo_archived` and `repo_unarchived`), but where [the domain](domain.md) names one cause (`repo_visibility_changed`).
- **A pointer in a payload means "this field changes".** Its `json` tags are for what is kept or compared as JSON: an attempt at a webhook, a run that is owed, the tests' tables.
- **Settings default to GitHub's.** `OrgCreated` carries none, and `OrgSettingChanged` changes them.
- **Invented rules are labelled `believed:` in code**, with their source. A recording replaces each.
- **The harness's settings are writes** by `twin`: [fault rules](faults.md), [invitation limits](rate-limits.md#invitations) and [delays](consistency.md). So are [tokens](server.md#tokens): one that a consumer asks for over the API is issued by its App.
- **A story may be direct.** `collaborator_added` for a non-member is one write, where the API takes an invitation and its acceptance.

## Adding a write type

1. In the domain's package, a struct with `json` tags in `snake_case` and a `WriteType()` method, which has only the cause.
2. One entry in its feature: its check, its change and its `updatedAt` rule ([where things are](state.md#where-things-are)).
3. Its row in the write type table, in its domain's file of [`internal/github/writetypes`](../internal/github/writetypes/writetypes.go): `type | gate | size | rules | access | webhook`. Webhook is `family` with a rule in each family it causes, or `silent:` and the reason ([adding an event](webhooks.md#adding-an-event)). Gate, size, rules and access say whether [some of the systems](state.md#systems-that-look-narrowly) run after it. That there is a row says that the type changes none of [REST's constants](rest-organisation.md#how-a-body-is-made). A test names a type without a row, and the twin doesn't start with one that is neither in a family nor silent.

## Identifiers

`internal/ids` makes them of the write alone.

- **The database ID of what a write creates is the write's number**, so ordering by ID is creation order.
- **What else the same write creates** is `ids.Child(seq, i)`, `seq * 1000 + i`: a review has the number, and its comments the children, the first too. IDs of a kind still rise with the number. So a write creates at most 999 of a kind, and a client with 32-bit IDs overflows beyond about 2.1 million writes.
- **One number can be two things**, as on GitHub, where each kind counts for itself: an App and its bot have one. Only a lookup within a kind matters.
- **A node ID** is derived and never stored: the kind, `_`, then URL-safe unpadded base64 of the MessagePack array `[0, id]`. Checked against the test org on 2026-11-29: `O_kgDOFZhgGw` for organisation 362307611, `U_kgDOFZiGQg` for user 362317378, `R_kgDOV_KiMQ` for repository 1475519025. `BOT` and `A` are believed. What is in a repository carries its ID too (`ids.NodeInRepo`, and [the pull request domain's shapes](domain-pull-requests.md#identifiers)).

## Who a write is by, beside its actor

- **`Installation`** is what an App's bot acts through, by the number of its `app_installed`, if it has an installation token. It bounds the bot's reach to that account (`orgdb.CheckActing`), as the bot is one actor for all of its App's installations. A story's bot without it may act through any.
- **`Job`** is the job of GitHub Actions whose [own token](actions.md#job-tokens) it was, by its check run. The write is by `github-actions[bot]`, and refused once the job is over. A runner's reports, and what the twin does of a run by itself, have none.

The API's way in (`twin.Writer.Write`) fills both in from the credential, so no handler can leave them out.

## Writes

A write endpoint is a command handler ([decision](writes-now.md)). It runs [holding the twin](server.md#concurrency), as a read does, and in this order:

1. **Who may write at all** (`writeGate`, before the handler): 401 for nobody, 403 for an App that the operation isn't open to or whose installation lacks the permission. A mutation's comes before anything in its input is looked at, so an App without the permission hears `FORBIDDEN` even where it sent what the twin doesn't model.
2. **What it names, as the caller sees it.** A repository that the caller can't see is a 404, not a 403. Then what GitHub answers before the rule: a role, the token's scope, a body it can't read (400) or that the twin doesn't model (501).
3. **One write**, with the caller as its actor, at the clock's now. The rule itself is the write's check, so it isn't written twice, and a story that does the same is refused the same. The refusal comes back, and the operation's `refusals` say what GitHub answers: a 422 in its shape, a 409. One that it doesn't map is a 500, never a guess.
4. **The answer, read back** as a read would have it: 201 with a `Location`, 200, 204, or GitHub's 202.

`ReposDelete` in `service_repo_write.go` is the shortest whole example. Statuses and messages of refusals are believed until a capture records them, and say so where they are defined. A secondary rate limit comes only from a [scripted fault](faults.md), which fires before the handler.

**A PATCH writes only what changes.** The handler drops each field that has its current value, so a client that restates the whole resource makes one write or none. What GitHub's one PATCH changes may be several causes here. An issue's go together (`commandAll`), all or none, in one second. Two of a repository's at once (its settings, visibility, archiving) are a 501.

**Request bodies carry no defaults.** The REST generator [strips them](rest-codegen.md#the-trimmed-description), so what wasn't sent is unset and a PATCH changes only what it names. A create applies GitHub's default itself, by name, and a flag that the twin doesn't model is a 501 only if it was sent as other than that (`offDefault`). GraphQL's input defaults stay: its specification makes "left out" and "sent the default" the same request.

**One file per domain**: REST's writes in `service_<domain>.go` or `service_<domain>_write.go`, mutations in `mutation_<domain>.go`, the agreement test in `internal/github/agreement/writes_<domain>_test.go`.

### The pieces every write uses

REST's are in `internal/github/rest/write.go` and GraphQL's in `internal/github/graphql/mutation.go`, where each says more of itself.

| Piece | What it does |
| --- | --- |
| [The operations table](../internal/github/optable/optable.go) | A row for each operation, mutations included: the scopes and App permissions it accepts, how it treats an App ([App writers](app-writers.md#what-the-code-does-now)), and the types it writes, by which [the replay](fidelity.md#writes) sends the recorded request. GraphQL's own part is `mutationWrites` |
| `auth.MayWrite` | The one rule for who may write at all, asked by both APIs' `writeGate`. REST's comes before every handler of an operation whose row says how it treats an App, and GraphQL's is part of [the field gate](graphql-codegen.md#decision), before every mutation's resolver. `TestEveryWritePassesTheWriteGate` sends every served write as an App |
| `command`, `refusals` | The operation's one write, and its answer to each kind of refusal. `orgdomain.RefusalOf` classifies a refusal once, for both APIs |
| `commandAll`, `cause` | Several writes as one, each with its own refusals |
| `notBlocked` | Whether the caller is [blocked](domain.md#a-blocked-users-writes-to-issues-and-pull-requests), by `blocks.Refused` |
| `x.requireAccepted`, `x.requireScope` | The token's scope: by the operation's row, or named by the operation where the header doesn't say it (`TestScopeChecksAgreeWithTheTable` lists those). A mutation's are in `fieldScopes` |
| `x.validationFailed`, `x.badBody` | GitHub's 422 and 400 |
| `orgdomain.CheckNewRepoName`, `NewRepoVisibility` | An input rule that both APIs apply before the check sees the value. A new one goes beside them |
| `finish` (`conditional.go`), `deprecatedOps` (`version.go`) | Headers of a 201 and a PATCH's 200, and of an operation that GitHub calls deprecated |
| `fieldPermissions`, `typePermissions` (`apps.go`) | What an App needs for a field or a type of GraphQL's, where an answer reads it |
| `orgdb.AccessKey` | Every new SQL read binds it, never the login, so an installation token reads only what it reaches. Nothing enforces it: review checks it |
| `twintest.WantWrites`, `WantNoWrite` | "This request made exactly these writes", and "this one was refused, and left nothing" |
| `entityAgrees` | Compares REST with GraphQL after a write over the API. Every write of the operations table must be sent by such a test (`everyWriteSent`, [API agreement](api-agreement.md#writes)) |

### Commands

Most writes need no more. Where REST and GraphQL would otherwise make the same choice between causes, or the same checks in the same order, the decision is a **command**, one function that both call:

| Command | Called by |
| --- | --- |
| [`pullwrite.Merge`](../internal/github/pullwrite/merge.go) | `pulls/merge`, `pulls/merge-async`, `mergePullRequest` |
| [`pullwrite.Update`](../internal/github/pullwrite/update.go): a pull request's title, body, base and state | `pulls/update`, `issues/update` on a pull request, `updatePullRequest`, `closePullRequest`, `reopenPullRequest` |
| [`pullwrite.Review`](../internal/github/pullwrite/review.go): a review submitted at once, started, or submitted once pending | `pulls/create-review`, `pulls/submit-review`, `addPullRequestReview`, `submitPullRequestReview` |

| In the command | In each API's adapter |
| --- | --- |
| What the write needs of the caller's role and the thing's state, and the order of those checks | Who may write at all, and finding the thing as the viewer sees it |
| What an input left out means | Reading the input, and refusing what only that API takes |
| Which writes are made, all or none | The write function it is handed (`writeAll`) |
| Which refusal a domain error is | Its status, error type and words |
|  | Reading the result back and answering |

It returns a typed outcome (`Merged`, `MergeConflicts`, …), and an error only for a fault of the twin's or an answer that the write function made. Each adapter is a `switch` on the outcome, which lint keeps exhaustive, so a new reason to refuse fails until every API answers it. `TestMergeAnswers`, `TestPullUpdateAnswers`, `TestReviewCreateAnswers` and `TestReviewSubmitAnswers` climb every refusal in order, with the APIs' answers side by side.

What stays each API's: an update's labels, assignees and milestone, which are read and ordered differently; a new review's comments, as only GraphQL has a thread without a path; a reply. Updating a plain issue is no command, as REST and GraphQL [differ in it](../tasks/backlog/update-issue-differences.md). The [next candidate](../tasks/backlog/shared-write-commands-next.md) is in the backlog.

## Not yet written

What [the domain](domain.md) has and no write says: renamed and transferred repositories, billing managers, a repository's `internal` visibility, installations on user accounts, and GPG keys. A repository with forks can't be deleted.
