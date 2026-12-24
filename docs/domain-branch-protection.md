# GitHub branch protection domain

> What the twin models of GitHub's branch protection (milestone 6): the rule keyed by pattern, which rule a branch gets, what each setting does to a merge, a push and an API write, who may bypass it, CODEOWNERS, who may read and write rules, REST against GraphQL, an App that merges, and the open questions.

It builds on [pull requests](domain-pull-requests.md) (reviews, threads, the merge), [checks](domain-checks.md) (required status checks) and [git](domain-git.md) (refs and pushes).

## How to read this

The terms are those of [domain.md](domain.md#how-to-read-this). Each rule carries how sure we are:

| Label | Meaning |
| --- | --- |
| **C** captured | A recording shows it (scenario and step) |
| **D** documented | **Believed**, from GitHub's pinned specs (`specs/github/`) or its public docs, read 2026-12-23. The pages are in [Sources](#sources), named here by their short name |
| **T** third party | **Believed**, from someone else's tests or reports of GitHub, named in [Sources](#sources) |
| **I** inferred | **Believed**: carried over from a neighbouring rule |
| **W** wording | The outcome is documented, its words aren't: the twin's words are a guess, pointing at B1 |
| **B*n*** | Not settled: refused by name, or served as said there, until a capture. See [Open questions](#open-questions) |

**Nothing is captured with an App's token, over GraphQL, or with a pattern.** What is captured is scaffolding of milestone 3's and 4's recordings: one admin protecting `main` of a public repository over REST.

**A setting the twin stores but doesn't enforce would lie.** So a rule with a setting whose effect isn't built is refused whole, by name (`ErrProtectionUnmodelled`, a 501 over REST and `NOT_IMPLEMENTED` over GraphQL), from every source: a seed, `/_twin/events` and both APIs. The card that builds the effect takes the setting off that one list. None is on it now; the cases still refused are in [Open questions](#open-questions).

The scope, operation by operation, is [milestone 6](milestones-scope.md#milestone-6-branch-protection).

## The rule

```mermaid
erDiagram
    REPOSITORY ||--o{ RULE : "has, one per pattern"
    RULE }o--o{ BRANCH : "matches by pattern"
    BRANCH }o--o| RULE : "gets one: the effective rule"
    RULE ||--o{ REQUIRED_CHECK : "requires, in order"
    RULE ||--o{ ALLOWANCE : "names actors: push, bypass, dismiss, force"
    ALLOWANCE }o--|| ACTOR : "user, team or App"
    PULL_REQUEST }o--|| BRANCH : "base"
    CODEOWNERS }o--|| BRANCH : "read from the base"
```

A **rule** belongs to a repository and is keyed by its **pattern**: a branch name (`main`) or a wildcard (`release/*`). It has a creator, a database ID and settings. It matches branches that exist and ones that don't yet: the branch needn't exist (D _managing_). Two rules can't have one pattern (T: _already protected_; B2).

**The effective rule.** Only one rule applies to a branch at a time (D _about_). It is, in order (D _managing_):

1. the rule whose pattern is the branch's exact name;
2. else, among the wildcard rules that match, the one created first (the lowest database ID; editing a rule doesn't move it, I).

`prdomain.EffectivePattern` ([pattern.go](../internal/eventlog/prdomain/pattern.go)) is that choice and the matching below, for the domain and the projection alike. Every question below ("is this merge blocked", "may this push happen", "what does REST show") is asked of the effective rule alone. Settings of two matching rules never combine.

**A wildcard** is a pattern with `*`, `?`, `[` or `]`. Matching is Ruby's `File.fnmatch` with `File::FNM_PATHNAME` (D _managing_), against the branch name without `refs/heads/`, case-sensitively:

- `*` and `?` don't match `/`, nor a leading `.` of a path part; `**/` at the start of a path part matches any number of directories, none included; a `**` not followed by `/` is a `*`.
- `[abc]`, `[a-c]`, `[^a]` and `[!a]` are sets; an unclosed `[` matches nothing, not even itself. `\` escapes the next character. Braces are ordinary characters.

What Ruby 2.6 answers, for the matcher's test table:

| Pattern | Matches | Doesn't match |
| --- | --- | --- |
| `main` | `main` | `Main` |
| `*` | `main` | `release/1.0`, `.hidden` |
| `*/*` | `release/1.0` | `a/b/c`, `a/.b` |
| `release/*`, `release/**` | `release/1.0` | `release/1.0/hotfix` |
| `release/**/*` | `release/1.0`, `release/1.0/hotfix` | `release` |
| `**/*` | `main`, `a/b/c` | `.a/b` |
| `**` | `main` | `a/b` |
| `qa**/**/*` | `qa-1/a/b` | `qa` |
| `ma?n`, `[mn]ain`, `[m-n]ain`, `ma\in` | `main` | `ma/n` |
| `[^m]ain`, `[!m]ain`, `{main,dev}`, `mai[n` |  | `main` |

**Settings.** The three names of each. All are off by default (C: `PUT` answers, `merge-gate` 002).

| Setting | REST (`PUT` body) | GraphQL field; input where it differs |
| --- | --- | --- |
| **Pull request required**, with a number of approvals, 0 to 6 | `required_pull_request_reviews` (null: off), `required_approving_review_count` (left out: 1, D spec) | `requiresApprovingReviews`, `requiredApprovingReviewCount` |
| … dismiss stale approvals | `dismiss_stale_reviews` | `dismissesStaleReviews` |
| … a code owner's approval | `require_code_owner_reviews` | `requiresCodeOwnerReviews` |
| … approval of the last push | `require_last_push_approval` | `requireLastPushApproval` |
| … who may dismiss reviews | `dismissal_restrictions` `{users, teams, apps}` | `restrictsReviewDismissals`, `reviewDismissalAllowances`; `reviewDismissalActorIds` |
| … who may skip the pull request | `bypass_pull_request_allowances` `{users, teams, apps}` | `bypassPullRequestAllowances`; `bypassPullRequestActorIds` |
| **Status checks required**, in order, each from any source or one App | `required_status_checks` `{strict, checks: [{context, app_id}]}` (or `contexts`) | `requiresStatusChecks`, `requiredStatusChecks` |
| … branch up to date | `strict` | `requiresStrictStatusChecks` |
| **Conversations resolved** | `required_conversation_resolution` | `requiresConversationResolution` |
| **Signed commits** | not in `PUT`: `POST` and `DELETE /required_signatures` | `requiresCommitSignatures` |
| **Linear history** | `required_linear_history` | `requiresLinearHistory` |
| **Admins included** | `enforce_admins` | `isAdminEnforced` |
| **Locked** (read-only) | `lock_branch` | `lockBranch` |
| … a fork's locked branch may still sync | `allow_fork_syncing` | `lockAllowsFetchAndMerge` |
| **Push restricted** to people, teams, Apps | `restrictions` `{users, teams, apps}` (null: off) | `restrictsPushes`, `pushAllowances`; `pushActorIds` |
| … creating a matching branch too | `block_creations` | `blocksCreations` |
| **Force pushes allowed** to everyone who can push | `allow_force_pushes` | `allowsForcePushes` |
| … or only to some | none: GraphQL only | `bypassForcePushAllowances`; `bypassForcePushActorIds` |
| **Deletion allowed** | `allow_deletions` | `allowsDeletions` |
| **Merge queue required** | none: the [web page only](merge-queue.md#turning-it-on) | none |
| Deployments required | none: GraphQL only | `requiresDeployments`: always false here, and refused when set (no milestone models deployments) |

Limits: an App must be installed on the repository with `contents:write` to be allowed to push (D spec); users, teams and Apps in `restrictions` total 100 at most (D spec); the actor lists need an organisation's repository (D _about_, spec); `block_creations` acts only with push restrictions, and without them is accepted and reads back false, over both APIs, so it goes when they are turned off (T _BloodHound_, for GraphQL); linear history needs a repository that allows squash or rebase merges (D _about_; how the refusal reads is B3).

## Causes

Three events, which are also the three actions of GitHub's `branch_protection_rule` webhook, which an App with `administration:read` can [subscribe to](webhooks.md#events). The actor needs admin on the repository: an admin, or an App whose installation has `administration:write` (D _permissions_).

| Event | Cause |
| --- | --- |
| `branch_protection_rule_created{repo, pattern, rule}` | A rule made. A pattern that has one is `ErrExists` |
| `branch_protection_rule_edited{repo, pattern, new_pattern, rule}` | Its settings changed: `rule` is all of them as they stand after. `new_pattern` when that changed too (GraphQL only) |
| `branch_protection_rule_deleted{repo, pattern}` | The rule removed |

`rule` lists what is on; a setting left out is off. One with nothing on still protects its branches, and `reviews` with 0 approvals asks for a pull request but no review (I). `new_pattern` is one that no rule has, this one included:

```json
{
  "reviews": {
    "approvals": 1,
    "dismiss_stale": true,
    "code_owners": false,
    "last_push": false,
    "dismissers": { "users": [], "teams": [], "apps": [] },
    "bypassers": { "users": ["bob"] }
  },
  "checks": { "strict": false, "required": [{ "context": "gate", "app_id": 12 }] },
  "conversations": true,
  "signatures": false,
  "linear_history": false,
  "enforce_admins": true,
  "lock": false,
  "fork_syncing": false,
  "pushers": { "apps": ["mender"] },
  "block_creations": false,
  "force_pushes": false,
  "force_pushers": null,
  "deletions": false,
  "merge_queue": null
}
```

**Decision: one whole-rule event, keyed by pattern**, not one for each half of a rule ([events_rule.go](../internal/eventlog/prdomain/events_rule.go), [protection.go](../internal/eventlog/prdomain/protection.go)).

- _The settings after, not the fields sent._ A partial write (REST's sub-resources, a GraphQL update) is worked out by the command handler from the rule as it stands, under the writer's lock. A diff event would need three states per field (absent, null, value) in every seed, and a reader would have to replay a rule to know it. The change itself is the two rules' difference, which is what a webhook's `changes` needs.
- _Stories._ `story.RepoRef`'s `Protect(pattern, rule)` sets the whole rule and `Unprotect` deletes it. `RequireReviews` and `RequireChecks` change one half and keep the other: one event, `_created` or `_edited`, or `_deleted` when nothing is left on.
- _IDs._ The rule's database ID is its `_created` event's sequence, its creator that event's actor; an edit keeps both. Node ID `BPR_` in the repository. An allowance's node ID is made from the rule, the list and the actor, so an edit that keeps an actor keeps the ID (prefixes believed, B4).
- _Actor lists_ name logins and slugs in the event, and are kept as account, team and App IDs, so a rename doesn't lose one. Someone listed without write can still not push: an allowance never grants access.

**The plan.** Protection exists for public repositories on every plan, and for private ones when the organisation is on Team or Enterprise (D _plans_). The domain keeps `org_plan_set` for this. A rule event on a private repository of a `free` organisation is `ErrProtectionPlan`; a private repository owned by a user, or by an organisation whose plan was never set or isn't one of GitHub's, is refused by name (the twin doesn't know users' plans). Making a repository private, or lowering the plan, while a rule would be stranded is refused by name (`orgdomain.ErrRulesStranded`, B5).

**Linear history needs a method that keeps one**: the repository "must allow squash merging or rebase merging" first (D _about_). Asking for it where neither is allowed, and turning both off while a rule asks (`orgdomain.ErrLinearHistoryStranded`), are refused by name (B3).

`ErrProtectionUnmodelled` also covers: the same context twice or more than 100 contexts, an actor listed twice, a repository owned by a user with an actor list, and [every case a B question names](#open-questions).

**A rename** of a branch moves an exact-name rule with it, and leaves wildcard rules: the new name gets whichever rule matches it (D _renaming_; the wildcard half I). Renaming a branch with an effective rule needs admin (D _renaming_); a writer's is refused by name (`ErrProtectedBranchNeedsAdmin`), as no document gives the answer. So is renaming a locked branch, by anyone the lock holds (B27). A rule for a branch that isn't there doesn't hold the contents write that makes it (I). A rename onto a name that has its own exact rule stays refused.

**In the projection** ([apply_rule.go](../internal/projection/prproj/apply_rule.go)) `branch_rules`, `required_checks` and `branch_rule_actors` hold everything a rule says. The `effective_rules` system keeps the rule of every branch there is, and of every pull request's base, in the table of that name, before the systems that read it; SQL asks a branch for its rule through the view `branch_protection`. What holds a branch is asked of its [layers](rulesets.md#what-the-decision-functions-need) instead, the rule being one.

**Nothing else moves.** A rule change bumps no `updatedAt` (C: `review-decision`; [the table](domain-pull-requests.md#updatedat)).

## What a rule does to a merge

A merge into a protected base has to pass each block below. The same list decides `mergeStateStatus` and REST's `mergeable_state`, so the domain (which refuses) and the projection (which shows) share one pure function, as `prdomain.Gate` does for checks.

| Block | Holds the merge while | State | The refusal's words |
| --- | --- | --- | --- |
| Lock | the base is locked | `BLOCKED` | `Cannot change this locked branch` (T _BloodHound_, for a push) |
| Push restricted | the **merger** isn't on the list | no change (B6) | `You're not authorized to push to this branch.` (T _Wikimedia_, for a push) |
| Reviews | `reviewDecision` isn't `APPROVED` ([review decision](domain-pull-requests.md#review-decision)) | `BLOCKED` (C `merge-gate`) | `At least 1 approving review is required by reviewers with write access.` (C `merge-gate` 037) |
| Code owners | an owned changed file has no owner's approval ([below](#codeowners)) | `BLOCKED` | `Waiting on code owner review from alice, acme/web.` (W): the owners of the first file by path that waits |
| Last push | nobody but the last pusher has approved the last push | `BLOCKED` | `New changes require approval from someone other than the last pusher.` (W; T _last pusher_, for the page) |
| Conversations | a review thread is unresolved | `BLOCKED` | `All comments must be resolved.` (W) |
| Required checks | one is missing, pending or failing ([checks](domain-checks.md#derived-state)) | `BLOCKED` | `Required status check "gate" is expected.` and the rest there |
| Signatures | a commit the merge brings in isn't verified | `BLOCKED` | `Commits must have verified signatures.` (W) |
| Up to date | `strict`, and the head lacks the base's tip | `BEHIND` | `Head branch is not up to date with the base branch` |
| Linear history | the method is `merge` | no change (I: a squash still works) | `This branch must not contain merge commits.` (W) |

A refused merge is REST's 405 (D spec: "Method Not Allowed if merge cannot be performed"; C for reviews) and GraphQL's `UNPROCESSABLE` with the same words (I). Conflicts, a wrong `sha`, drafts and disabled methods come first, for everyone ([the merge's order](domain-pull-requests.md#mergeability)). With several blocks the twin names the first in the table's order (I, B7). A state with no label is inferred.

- **Push restrictions** reach merges because a merge pushes to the base: the docs count it among the pushes a rule limits (D _about_).
- **Approvals** count from people with write, and Apps by [their own table](app-writers.md#who-a-verdict-counts-for). A pull request required with 0 approvals doesn't hold a merge, and `reviewDecision` is null.
- **Someone with write who asked for changes** holds the merge until they approve or the review is dismissed (D _about_, _reviews_; C `review-decision`), as `Decide` has it. Another open pull request with the same head and a blocking review also holds it (D _about_): refused by name (B8).
- **Code owners and the last push are asked for with 0 approvals required too** (D _last pusher changelog_ for the push; I for owners, part of the same requirement). Unmet, `reviewDecision` is `REVIEW_REQUIRED` (I). Both turn on approvals that count: one by someone without write, or an App without `contents:write`, is neither an owner's nor one of the last push. [Who gets past](#who-gets-past) the reviews gets past both.
- **Last push** (D _about_): an approval by someone other than the person who made the most recent push to the head, submitted after it (T _last pusher_: an earlier one doesn't do) for the commit it left. Earlier approvals still count toward the number; they aren't dismissed. Someone who approved before may approve again. One approval may do for the number, the owner and the push. The last pusher is the actor of the head's latest move, whichever way it moved: a git push, an API's commit or ref, an update from the base, another pull request merged into it. A branch's pusher before the pull request opened counts, and so does a push while it was closed, once it is open again.

  Whether these ask for a new approval isn't known, so where the decision turns on one it is refused by name, in `reviewDecision` and the merge, as an App's unknown verdict is (`prdomain.Unknown`):

  | Case | Cleared by |
  | --- | --- |
  | A move of the head that leaves the diff as it was, "Update branch" included, or a new merge base under the same head (B9) | an approval after it by someone who made neither push; the next real push |
  | An approval sent after the push for an older commit, such as a review started before it (B50) | an approval of the head |
  | A head nobody is known to have pushed: a branch that came with its repository, as a fork's does (B51) | a push |

  "The same diff" is the same files with the same lines taken out and put in, wherever they are (`prdomain.SameDiff`, [heads.go](../internal/eventlog/prdomain/heads.go)).

- **Conversations** (D spec: "all conversations on code"): every review thread the pull request has, on a line or on a file, whoever started it, **outdated ones included** (the literal reading, B10). A thread in a pending review isn't there yet. Conversation comments and a review's own body have nothing to resolve. Resolving unblocks at once, in the tick, and so do deleting the thread's only comment and moving to a base that doesn't ask; answering a thread or outdating it doesn't. Any App with `pull_requests:write` can hold a merge this way, and lets it go by [resolving its own thread](app-writers.md#inline-comments-and-threads). The one function is `prdomain.ConversationsOpen` ([conversations.go](../internal/eventlog/prdomain/conversations.go)). A closed pull request keeps its last state, as for [checks](checks.md#the-merge-gate) (I).
- **The lock** makes the branch read-only (D _about_): no merge by any method, and `prdomain.Violations` has the rest.
- **A linear history** holds the `merge` method alone. What the head holds doesn't matter to a squash or a rebase, merges included (I).
- **Signatures** (D _about_: "unsigned commits on the head branch can block a squash merge, even though GitHub would sign the final squash commit"): the pull request's own commits are checked, whatever the method. The one function is `prdomain.SignaturesOf` ([signatures.go](../internal/eventlog/prdomain/signatures.go)):

  | Commit | Counts as |
  | --- | --- |
  | One GitHub made and committed: a merge, a squash, `createCommitOnBranch`, the first commit | verified (C `git-rest` 660, `merge-ok` 055; D schema for `createCommitOnBranch`). The twin has no key, so it still serves these as `unsigned` |
  | A person's without a signature: a push, the contents API, a rebase | unsigned (C for contents; D _signatures_ for a rebase) |
  | One pushed with a signature (`gpgsig`), or pushed as if GitHub had committed it | not known: the twin can't verify it. The merge is refused by name and the merge state is `UNKNOWN`, unless another commit is unsigned or something else blocks |

  A rebase of commits that are all verified makes ones GitHub can't sign (D _signatures_): refused by name (B26).

- **Stale approvals** are dismissed when the head moves, as today. GitHub goes by the diff (D _about_), so a push that leaves the diff alone, or a base that brings the change in, would differ (B9).
- **Dismissing a review** takes write (D _about_). With dismissers named, it takes admin or being on the list, as a user, a team's member or an App (D spec); anyone else is refused by name, as no document gives the status (B24), and so are an admin not named when admins are included (B24) and an App with `administration:write` not named (B13). An App needs `contents:write` too, as a person needs write (I). The one function is `prdomain.MayDismiss` ([dismissers.go](../internal/eventlog/prdomain/dismissers.go)). A push's stale dismissal asks nobody.
- **Deleting the head branch** with the merge (`delete_branch_on_merge`) when a rule protects the head branch from deletion: the merge is refused by name (B11). A rule that allows deletions lets it go.
- **`viewerCanMergeAsAdmin`** is false under "admins included".

## Who gets past

Three different exemptions. Each lifts only what its row says (T _BloodHound_, which tested them one by one; D _about_ for the first).

| Who | Skips | Unless |
| --- | --- | --- |
| An admin (role, not scope) | every block above but a conflict, and pushing directly; the lock too (I: T tested it with the custom role, not an admin) | "admins included" (`enforce_admins`), which makes an admin a writer for all of it (C `git-rest` 255 to 258) |
| … and always, an App with `administration:write` too | push restrictions and `block_creations`, at a push and at a merge | never: `enforce_admins` doesn't touch these (T, for people). D _about_: "People and apps with admin permissions to a repository are always able to push to a protected branch or create a matching branch" |
| Someone in the bypass list | the pull request and what hangs off it: approvals, code owners, last push. So they may push directly too (D _bypass changelog_) | Not checks, conversations, signatures or the lock (T for the lock). With `enforce_admins` on as well: refused by name (B12) |
| Someone in the push list | the push restriction, and `block_creations` with it | They still need the pull request and the checks (D _about_). Being listed gives nobody a permission: someone who has lost write since stays on the list and can't push (I) |
| Someone in the force push list | "no force pushes" | Overrides nothing else (D _about_) |

**Force pushes and deletions are blocked for everyone, admins included**, whatever `enforce_admins` says, until the rule allows them (D _managing_: "rules applied to everyone including administrators").

**In the twin** one function answers it for every block, `prdomain.WhoPasses` ([bypass.go](../internal/eventlog/prdomain/bypass.go)): held, past it, or one of the two cases refused by name. A setting's own code says whether its block holds; nothing else asks who is an admin or on a list. `prproj.Reader.LayersFor` gives an API the same actor and [layers](rulesets.md#what-the-decision-functions-need), of which the rule is one. What follows from the table (I, but where said):

- **A team** on a list covers its child teams' members too (D spec, `teams/list-members-in-org`: "Team members will include the members of child teams"). Whoever makes a team is in it.
- An admin on the bypass list, under a rule that includes admins, is a listed writer there: B12.
- **A merge state is nobody's own**: `BLOCKED` for an admin and a bypasser too (C `merge-gate` for an admin).
- `merge-async` without `bypass_rules`, by someone who would get past the unmet rule, is refused by name.

**An App** is a writer here when its installation has `contents:write`, and gets past only by being listed. Is one that also has `administration:write` an admin? For push restrictions, yes (the quote above says "people and apps"). For the first row the docs say only "people with admin permissions", so where that would decide it, a merge, a push or an API write is refused by name (B13). Where nothing blocks the App, or admins are included, it is served as a writer.

## What a rule does to a branch

Every way of moving a protected branch other than a merge of a pull request is an **update**, a **creation** or a **deletion**, judged by one pure function that returns all violations in order, `prdomain.Violations` ([update.go](../internal/eventlog/prdomain/update.go)). The words are the same everywhere; each door wraps them its own way.

| Violation | When | Words |
| --- | --- | --- |
| Locked | an update or a deletion (even with deletions allowed, D _about_) | `Cannot change this locked branch` (T) |
| Restricted | an update, or a creation under `block_creations`, by someone not listed; not a deletion the rule allows (D _about_: a restriction is on pushes) | `You're not authorized to push to this branch.` (T) |
| Merge queue | an update; a creation is refused by name ([Q110](merge-queue.md#open-questions)) | `Changes must be made through the merge queue` ([I](merge-queue.md#what-the-rule-holds)), before the others |
| Pull request required | an update, whatever the number of approvals | `Changes must be made through a pull request.` (C `git-rest` 255) |
| Required checks | without a pull request required: an update to a commit whose required checks haven't passed | as for a merge. The docs show a failed one as `Required status check "ci-build" is failing` on a push (D _troubleshooting_) where the merge says `has failed.` (B7) |
| Merge commit | linear history, and the update brings one in | `This branch must not contain merge commits.` (W) |
| Unsigned | signatures, and the update brings one in | `Commits must have verified signatures.` (W) |
| Not a fast-forward | force pushes not allowed to this person | `Cannot force-push to this branch` (C `git-rest` 257) |
| Deletion | not allowed | `Cannot delete this branch` (C `git-rest` 258) |

- Several violations are one message, joined by a space (C `git-rest` 257: `Changes must be made through a pull request. Cannot force-push to this branch`). Only that pair is captured; the order of the rest is the table's (I, B7).
- **To whom.** Each violation is asked of [who gets past](#who-gets-past), so a bypasser needs no pull request but is held by the checks, which the rule then names to them alone. Where that isn't known (B12, B13) the change is refused by name, whatever else is wrong with it.
- **The checks** are those reported on the new tip. A commit the write itself makes (contents, `createCommitOnBranch`, a merge of branches) has none, so a required check always holds it: `Required status check "ci" is expected.` (I).
- **What comes first** (I): what is wrong with the request (a file's `sha`, a branch that isn't there, a move that isn't a fast-forward without `force`, a conflict) is answered before the rule is asked, since GitHub asks it when the ref moves. A deletion is the other way round: a branch that can't be deleted says so before what deleting it would do to a pull request. Deleting the default branch stays refused by name, protected or not ([refs](domain-git.md#refs)).
- **The commits it brings** are those the new tip has and the old one hasn't. `POST /merges` and the two update-branches make a merge commit, which GitHub signs, so a linear history always refuses them and required signatures ask about the commits merged in.
- **A commit the twin can't verify**, where signatures are required, makes the whole answer a refusal by name, but for someone past the signatures.
- **Creating** a branch a pattern matches is checked only against `block_creations` with push restrictions (T _BloodHound_, five cases; D _rules_ for signatures), but for a [merge queue](merge-queue.md#open-questions), whose answer isn't known (Q110). Everything else starts once it exists. It is asked of every way to make one: a ref, a first push, a revert's branch, and a rename's new name (I), each by the wildcard or the rule that name gets.
- **A push that lands an approved pull request.** Pushing a pull request's head, or its merge, to the base is accepted when the pull request meets the rule, and marks it merged (D _troubleshooting_, _merges_). An update under "pull request required" whose new commits hold an open pull request's head into this branch is refused by name (B14), not told to open one, unless the person needs none.

The doors:

| Door | Refused as |
| --- | --- |
| `PATCH /git/refs/…`, `DELETE /git/refs/…` | 422, the words, `documentation_url` `https://docs.github.com/articles/about-protected-branches` (C `git-rest` 255 to 258, 582 to 585) |
| `PUT /contents/…` | 409 `Could not create file: Changes must be made through a pull request.` (C `git-rest` 259); `Could not update file: …` and `Could not delete file: …` (W) |
| GraphQL's `updateRef`, `updateRefs`, `deleteRef`, `createCommitOnBranch`, `mergeBranch` | `UNPROCESSABLE` with the words (I) |
| `POST /merges`; `PUT /pulls/{n}/update-branch` and `updatePullRequestBranch` onto a protected head; a creation refused over `POST /git/refs`, a rename, `createRef`, `updateRefs` or `revertPullRequest` | made when nothing is violated, else refused by name with the violations (B15): the outcome is documented, no status is |
| `git push` | see below |

Of these an App's token may only update a pull request's branch ([App writers](app-writers.md#merges)), and is held as a person is (I). The fields that say beforehand ask the same function: `viewerCanEditFiles`, `viewerCanUpdateBranch` and `viewerCanDeleteHeadRef` ([GraphQL](graphql-pull-requests.md#what-the-viewer-can-do)).

**`git push`** (D _troubleshooting_, _about_): the client sees, once per refused ref,

```
remote: error: GH006: Protected branch update failed for refs/heads/main.
remote: error: Changes must be made through a pull request.
! [remote rejected] main -> main (protected branch hook declined)
```

with one `remote: error:` line per violation (I), and GitHub's reason beside the ref (W). It is the same for a person and for an App's installation token. The twin's push stays all or nothing across refs ([how](git.md#pushes)); whether GitHub takes the others is B16.

## CODEOWNERS

All of this is believed: no capture has such a file. The parser and the matcher are [`internal/codeowners`](../internal/codeowners/codeowners.go), which knows no repositories. Who owns a path, and who of them counts, is one function for the domain and the projection: `prdomain.LoadCodeOwners`, then [`CodeOwners.Of`](../internal/eventlog/prdomain/codeowners.go).

**The file** (D _codeowners_): the first found of `.github/CODEOWNERS`, `CODEOWNERS`, `docs/CODEOWNERS`, at the tip of the pull request's **base branch**. One of 3 MB or more "won't be loaded", and owns nothing. Code owners need the same plan as protection: on a private repository of a Free organisation the file has no effect.

**A line** is a pattern, then owners separated by spaces; `#` starts a comment, also after a pattern. An invalid line is skipped and the rest hold. Owners are `@login`, `@org/team` or an email. One that is none of these makes its line invalid, and so does an App's bot, `@app[bot]`: "GitHub Apps can't be used in CODEOWNERS", which GitHub reports as an `Invalid owner` (T _bots_). The whole line goes, its other owners with it, and an earlier line that matches has the file (T _bots_).

**Matching.** gitignore's rules, without `\#` escapes, `!` negation and `[ ]` ranges (a line using them is invalid), and case-sensitive. **The last matching line wins**, alone: its owners are the file's, and a matching line with no owners makes the file unowned.

| Pattern                  | Owns                                            |
| ------------------------ | ----------------------------------------------- |
| `*`                      | every file                                      |
| `*.js`                   | every `.js` file at any depth                   |
| `/build/logs/`           | everything under the root's `build/logs`        |
| `docs/*`                 | files directly in the root's `docs`, not deeper |
| `apps/`                  | everything under any directory `apps`           |
| `/docs/`, `/apps/github` | the root's                                      |
| `**/logs`                | everything under any `logs`                     |

A renamed file is matched by both its names, and the owners of each are asked (T _renames_). That a merge then needs an approval for each name is inferred (B17).

**Who counts.** A user with write on the repository, from any source; a team of the repository's organisation that is visible and has write on the repository itself (or by a parent team), even if its members have it elsewhere (D). An email is a user's if it is their noreply address or one they verified: the docs have the owner found by it "just like we do for commit author emails" (B41). Anyone else is an unknown owner: an error for that line's owner, and not assigned. A line keeps its other owners.

**Review requests.** "Code owners are automatically requested for review when someone opens a pull request that modifies code that they own", and for a draft when it is marked ready (D: "notified", taken as asked, I). The docs stop there. GitHub's timelines show it does the same whenever a change brings in an owner (T):

| What happens to an open pull request that isn't a draft | Are owners it never asked, asked? |
| --- | --- |
| A push to its head, by anyone | Yes, within about a second (T _pushes_) |
| A new base | Yes, by the new base's file (T _bases_) |
| It is opened again | Yes, by the base's file as it is now (T _reopened_) |
| A draft made ready | Yes (D) |
| Its base is deleted and it is [retargeted](domain-pull-requests.md#retargets) | Refused by name (B19) |
| Its base moves, to a new CODEOWNERS file too | No: a later push, by the file as it is then, does (T _base's file_) |

It is an effect of the event that does it (`pr_opened`, `pr_ready_for_review`, `pr_edited`, `pr_reopened`, or whatever moves the head: a git push, a contents write, a ref, a merge into it), computed in its tick, never a `pr_review_requested` event:

- The owners of every changed file are asked, not only of those the push touched ("any of the files in the diff", T _pushes_), users and then teams, each in the order the files by path name them (B42), a team as a team. The author isn't asked, nor someone who is asked already.
- **An owner is asked once.** Someone who has reviewed isn't asked by a push, a new base, a reopening or a draft made ready: neither an owner who was asked (T _reviewed_), nor one who reviewed before anyone asked them, or before they owned a file (T _reviewed first_, a push and a draft made ready; the other two I); nor is one whose request was withdrawn, by a push or a reopening (T _withdrawn_). After a withdrawal, a new base does as a push does (I). For a team only a withdrawal, then a reopening, is seen; the rest is I. So a team whose request [a member's review ended](domain-pull-requests.md#a-teams-request) isn't asked again by a push that touches more of its files, nor by a draft made ready: the end isn't a withdrawal (B40). A team never asked is asked even where a member has reviewed, as that review wasn't made for the team (I, B19). Someone asked by hand and withdrawn was never asked as an owner, so a push that brings in their files asks them (T _by hand_).
- A request stays when a push takes the owner's files out again (T _kept_).
- `ReviewRequest.asCodeOwner` is true, until someone asks the same owner by hand. The timeline's `review_requested` is by whoever caused it: who pushed, not the author (T _pushes_), even when they are the owner asked (T _own push_); for a new base or a reopening by someone else, I. `updatedAt` is the cause's own (I).
- An App is told of each ([webhooks](webhooks.md#events)).

Refused by name (`ErrOwnersUnmodelled`, a 501 over REST and `NOT_IMPLEMENTED` over GraphQL), from every source:

- a retarget that would bring in an owner (B19);
- marking ready a draft that asked an owner whose request was then withdrawn, and who hasn't reviewed it (B40), and one that has owners to ask while closed;
- a changed file owned by a team with [review assignment](domain-pull-requests.md#a-teams-request) on, when the team would be asked (B46);
- a file that is a symlink or a submodule, or whose repository's plan isn't known.

**"Require review from code owners"** (D _about_): for each changed file that has owners, at least one approval that counts must be from one of them: the user, or a member of the team. Any one owner is enough for a file; one approval may cover many. A file whose only owner is the author can never pass, but for a bypass (the literal reading). It is worked out afresh when the files, the base's CODEOWNERS file, a team or someone's access changes, not from whom the pull request asked. Where the file can't be read (a symlink, a plan that isn't known) and the decision turns on it, it is refused by name.

**`GET /codeowners/errors`** (D spec; `contents:read`): `errors[]` of `line`, `column`, `source`, `kind`, `suggestion`, `message`, `path`, for the file at `ref` (default branch if left out), 404 without a file. The spec's examples give two kinds, `Invalid pattern` and `Invalid owner`, with their `message` layout. `Unknown owner`, one who doesn't count, is a third (W: [people](https://github.com/corona-warn-app/cwa-documentation/issues/911) [quote](https://github.com/SO4-Markets/so4-oracle/issues/999) [it](https://github.com/AgroTrades-CO/agrotrades/pull/40)). They are in the order of the lines. A file that has no effect is refused by name (B44). GraphQL's `Repository.codeowners` isn't served.

## Reading and writing rules

**Who.** Admins, and Apps with `administration:read` to read and `administration:write` to write (D _permissions_).

| Viewer | REST read | REST write | GraphQL |
| --- | --- | --- | --- |
| Admin | 200, or a 404 below | done | `branchProtectionRule(s)` |
| Sees the repository, isn't admin | 404 `Not Found` (D spec: the only refusal it lists) | 403 `Must have admin rights to Repository.` (I, B20) | the rule, as an admin reads it (B28); and `Ref.refUpdateRule`, which is for them |
| App without the grant | 403 `Resource not accessible by integration` (I) | the same | `FORBIDDEN`, but for `refUpdateRule`, which needs no grant (I) |
| Doesn't see the repository | 404 `Not Found` | 404 `Not Found` | `NOT_FOUND` |

`GET /branches/{b}` keeps showing everyone the summary `protected`, `protection.enabled` and the required contexts (C `git-rest` 253).

**The answers that aren't a rule:**

| Case | Answer |
| --- | --- |
| No effective rule | 404 `Branch not protected` (D status, W) |
| No such branch, on any of the 33 operations | 404 `Branch not found` (D status; the words are `get-branch`'s, C) |
| A branch name with a wildcard | 404 `Branch not found` (D spec: "Cannot contain wildcard characters"; no branch can have one) |
| A private repository without the plan | 403 `Upgrade to GitHub Pro or make this repository public to enable this feature.` (D status for `PUT` and `DELETE`, W) |
| A part that is off: checks, reviews, restrictions | 404, naming the part (D status where listed, W): `Required pull request reviews not enabled`; `GET enforce_admins` and `required_signatures` answer 200 `enabled: false` (I) |
| A body GitHub's schema refuses | 422 `Invalid request.` and what is wrong (D status): a key left out `"restrictions" wasn't supplied.` (C, other operations), a wrong type `For 'properties/enforce_admins', "yes" is not a boolean.` (W, in the form `issues-rest` shows for labels), a count outside 0 to 6 `7 must be less than or equal to 6.` (W). A null where the description allows none is refused by name, but for a `PUT`'s switches, where it is off |
| A write to an archived repository | 403, as every other write (I) |
| A context, user, team or App the domain refuses | refused by name: no document gives the answer |

They are asked in this order (I): the token (401), the repository, who, archived, the plan, the branch, the rule, the part; then the body. A malformed body is answered before any of them.

**A rule with a [merge queue](merge-queue.md#turning-it-on)** reads as if it had none, over both APIs, and can be deleted. Every other write of it is refused by name, as neither API can name that setting (Q4 there).

**REST is per branch.** Its 33 operations are the whole rule (`GET`, `PUT`, `DELETE`) and each part of it.

- **`PUT`** replaces the rule: four keys are required, each null to turn it off (`required_status_checks`, `enforce_admins`, `required_pull_request_reviews`, `restrictions`), and a switch left out takes its documented default, false. It says nothing of what it can't express, so `required_signatures` and the force push list stay as they were (I, B21). An actor list left out of a `PUT` over a rule that has one is refused by name (B21); an empty object turns it off (D spec). `required_pull_request_reviews: {}` requires one approval (I, from "require at least one"). A `PUT` or `PATCH` that leaves the rule as it is records nothing (I). The answer (C `merge-gate` 002): `url`, `required_pull_request_reviews`, `required_signatures`, `enforce_admins`, `required_linear_history`, `allow_force_pushes`, `allow_deletions`, `block_creations`, `required_conversation_resolution`, `lock_branch`, `allow_fork_syncing`, each switch as `{enabled}`, the null parts absent. `required_status_checks` (`url`, `strict`, `contexts`, `contexts_url`, `checks`) comes after `url`, as in the spec's example (D); its `enforcement_level`, in `GET`'s schema alone, is left out. `X-Accepted-OAuth-Scopes: ""` (C for the writes but `DELETE` of the review part, I for the rest).
- **`DELETE`** is 204 (C `merge-gate` 155), the rule gone. Of the review part it is 204 too, and the rest of the rule stays, so the branch is still protected (I).
- **Parts.** `PATCH …/required_pull_request_reviews` changes what it is sent and answers the part (C `review-decision` 072); `POST` and `DELETE` on `enforce_admins` and `required_signatures` are switches (200 with the object, 204); a list's `POST` adds, `PUT` replaces and `DELETE` removes, each answering the whole list with 200 (D spec). `contexts` bodies may be `{contexts: […]}` or a bare array, `teams` likewise (D spec), and `users` and `apps` too (T _go-github_, which sends an array for all three).
- **The bypass list** is `bypass_pull_request_allowances` in the review part, after `url` (D spec's order, no capture), with `users`, `teams` and `apps` as those objects are elsewhere. The key is there only when the list names someone (I); one sent empty turns it off. A list that names a team the viewer can't see (a secret one, to an admin of the repository alone) is refused by name, to read or to write.
- **Who may dismiss reviews** is `dismissal_restrictions`, before the bypass list: `url`, `users_url` and `teams_url` (D spec's example, which has none for `apps`), then the three lists. An empty object turns it off (D spec); empty lists, as GraphQL's `restrictsReviewDismissals` with nobody named, leave only admins (I). Naming someone new is held to what the push list is (B52).
- **Who may push** is `restrictions` ([service_protection_pushers.go](../internal/github/rest/service_protection_pushers.go)): `url`, `users_url`, `teams_url`, `apps_url`, then the three lists as those objects are elsewhere (D spec's order, no capture), between `required_status_checks` and the review part. In a `PUT`, `users` and `teams` are required and `apps` may be left out, unless the rule has Apps (B21). Three empty lists leave the restriction on, letting in only admins; null, or `DELETE …/restrictions` (204), turns it off. With it off, all 14 operations are 404 `Push restrictions not enabled` (W). A name there already keeps its place. Refused by name, with nothing written: someone who isn't there, or can't write to the repository, or more than 100 in all (B31); taking off someone who isn't on the list (B32); and the list of teams on its own when one of them has child teams (B33).
- **`checks` and `contexts`** (D spec). `contexts` is closing down. `contexts` may be left out beside `checks` in a `PUT`, though the spec requires it (T _go-github_); neither is a 422 (W). Both lists sent and naming different contexts: refused by name, unless `contexts` is empty. An answer's `app_id` is null for any source.
- **The App a check is pinned to.** `app_id` names it, and `-1` is any source. A check without one, and any context, is pinned to "the GitHub App that has recently provided this check, or any app if it was not set by a GitHub App". One function settles it for every write (`prproj.Reader.PinChecks`, [read_protection.go](../internal/projection/prproj/read_protection.go)), and the event records the result, never that it was left out. It reads the repository's check runs of exactly that name, on any commit:

  | Reports of the name | Pinned to |
  | --- | --- |
  | None, or only a person's commit status | any source |
  | Runs of one App, the latest created within 7 days | that App. A person's status beside them, or that App's own, changes nothing (I) |
  | Runs of one App, the latest older; two Apps, however long ago; an App's commit status and no run | refused by name (B22) |

  It is settled once, when the rule is written: a check required before its first run stays any source's, whoever runs it later, until a `PUT` or a `PATCH` names it again without an App.

- **The checks part on its own** (D spec; what it leaves open is I). `PATCH …/required_status_checks` changes `strict` and the list, each if sent; a list sent is the whole list. `POST …/contexts` adds after what is there, and a name there already keeps its place and its App. `PUT …/contexts` is the whole list, each name pinned afresh. `DELETE …/contexts` removes and answers what is left; a name that isn't required is refused by name (B25). A list left empty leaves the part on. `DELETE …/required_status_checks` takes the part off, 204, and the rule stays. With the part off, all seven are 404 `Required status checks not enabled` (W). The contexts writes with no body, or a null in it, are refused by name.
- **A report from another App** than the one pinned doesn't satisfy the check, and the merge's refusal says `Required status check "gate" is expected.`, as if nothing had reported. GitHub may have words of its own for that case (`Required status check "gate" was not set by the expected GitHub App.`, for which there is no source to cite), and the twin doesn't use them (B1).

**When the branch's rule is a wildcard.** REST can't name a pattern (D spec), so:

- a **read** shows the effective rule, with the branch's URLs (I, B23);
- **`PUT`** makes an exact-name rule for that branch, which then wins over the wildcard (I, B23);
- **`DELETE`** and every write to a part are refused by name (B23): GitHub could change the wildcard for every branch, or refuse.

**GraphQL is per rule.** `Repository.branchProtectionRules` lists them in creation order; `Ref.branchProtectionRule` is the effective rule; `node(id:)` finds one by its `BPR_` ID. The reads are in [resolver_rule.go](../internal/github/graphql/resolver_rule.go), [resolver_rule_allowance.go](../internal/github/graphql/resolver_rule_allowance.go) and [resolver_ref_update_rule.go](../internal/github/graphql/resolver_ref_update_rule.go). All of it is believed.

- **The settings** are the fields in [the table](#the-rule), as the rule has them. One the domain refuses reads false, which is true: no rule can have it. `requiredDeploymentEnvironments` is not implemented, as null or an empty list isn't documented. `creator` is who made the rule, an edit notwithstanding.
- `matchingRefs` are the "refs that are protected by this rule" (D schema): those whose effective rule it is. `query:` is not implemented.
- `branchProtectionRuleConflicts`: one per existing branch that this rule and another both match, for each such other rule: `ref`, `branchProtectionRule` this one, `conflictingBranchProtectionRule` the other. By branch name, then the other's age. The rule that wins the branch and the one that loses it both list it (I, B4).
- **The four allowance connections** are the rule's actor lists: users, then Apps, then teams, each in the order given (I), and empty where the setting is off. `actor` is a `User`, a `Team` or an `App`. A team the viewer can't see is refused by name in `actor` alone, as REST refuses the list. An allowance is a node, `[0, repository, rule, actor]` under `PA_`, `BFPA_`, `BPRA_` or `RDA_` (B4); gone from the list, it is `NOT_FOUND`.
- `refUpdateRule` is "viewable by non-admins" (D schema): the effective rule's switches, for whoever sees the branch. Null without a rule. Two fields are about the viewer:
  - `viewerCanPush`: write, outside an archived repository, and no violation by [the update function](#what-a-rule-does-to-a-branch). It is about the viewer, not a commit (I): the update asked about is a fast-forward with its required checks passed, signed, and without a merge commit. So it is false for a writer where a pull request is required, and true where only checks are. An App also needs `contents:write` on its token. Where [who gets past](#who-gets-past) isn't known (B12, B13) it is refused by name.
  - `viewerAllowedToDismissReviews`: write, outside an archived repository, and being let by a rule that names dismissers. An App also needs `contents:write` on its token. Where [who may](#what-a-rule-does-to-a-merge) isn't known (B13, B24) it is refused by name.
- `requiresApprovingReviews` is whether the review part is on, so it is true with a count of 0, as the webhook's level and REST's part are (I, B29).

**The mutations** ([mutation_protection.go](../internal/github/graphql/mutation_protection.go)) write a rule by its pattern, one event each. All of it is believed.

- `createBranchProtectionRule` turns on what it is sent. `updateBranchProtectionRule` changes the inputs it is sent and keeps the rest; a list sent is the whole list, and an input sent as null is one left out (I). `pattern` moves the rule, which keeps its ID and so its place among the wildcards. An update that leaves the rule as it is records nothing (I). Both answer the rule; `deleteBranchProtectionRule` answers `clientMutationId` alone.
- **Parts.** `requiresApprovingReviews`, `requiresStatusChecks`, `restrictsPushes` and `restrictsReviewDismissals` are switches with more hanging off them, as [the table](#the-rule) has it. One turned off takes that along (I). `restrictsPushes` with nobody named is a rule that lets in only admins, and `blocksCreations` without it is taken and reads false (T _BloodHound_). Something asked of a part that is off is refused by name (B30), but for one sent as off, 0 or empty, as a client that sends every input does. `lockBranch` and `lockAllowsFetchAndMerge` are two switches, as over REST.
- `requiresApprovingReviews: true` with no count is refused by name, unlike REST's documented 1 (B21). `requiresDeployments: true` and any `requiredDeploymentEnvironments` are refused by name.
- **Checks.** `requiredStatusCheckContexts` is REST's `contexts`, and `requiredStatusChecks` its `checks`, with the same rules for both sent ([rulewrite](../internal/github/rulewrite/rulewrite.go)) and for the App of a check given without one. `appId` is an App's node ID, and `"any"` is any source (D schema).
- **Actor IDs** are node IDs of users, teams and Apps. One that names nobody, something else, or a team or App the viewer can't see is `NOT_FOUND`; a team of another organisation, and an App that couldn't be shown in the list, are refused by name.
- **Refusals:**

  | Case | Answer |
  | --- | --- |
  | Someone who isn't an admin | `FORBIDDEN` `alice does not have the correct permissions to execute …` (I) |
  | An App without `administration:write`, or whose token doesn't reach the repository | `FORBIDDEN` `Resource not accessible by integration` (I); a private repository it doesn't reach is `NOT_FOUND` |
  | A rule or repository that isn't there, or that the viewer can't see | `NOT_FOUND` |
  | A pattern in use | `UNPROCESSABLE` `Name already protected: main` (T, B2) |
  | A private repository without the plan | `FORBIDDEN`, in REST's words (W, B29) |
  | An empty pattern or one no branch can have; a count outside 0 to 6; a blank context; an archived repository | refused by name (B29) |

| Thing | REST | GraphQL |
| --- | --- | --- |
| Keyed by | branch: the effective rule | the rule's ID; `Ref` for the effective one |
| A wildcard rule | seen through a branch; not written | read and written |
| Force push list, deployments | not shown | shown |
| Signatures | its own operations | an input |
| Creator, database ID, conflicts | not shown | shown |
| Someone not admin | nothing but `get-branch`'s summary | `refUpdateRule` |

## An App that merges

|  | Token | Settled by |
| --- | --- | --- |
| `PUT /pulls/{n}/merge`, `merge-async` and its result; `mergePullRequest` | `contents:write` | D _permissions_; the mutation I, as REST's |
| `PUT /pulls/{n}/update-branch`; `updatePullRequestBranch` | `pull_requests:write`, **and** `contents:write` on the head's repository | D _permissions_, and the operation's note in the spec |
| Reading whether it can merge | `pull_requests:read` | D |

- The grant is the token's, as narrowed, checked by the API; the domain checks the installation ([App writers](app-writers.md#three-separate-questions)).
- Protection treats it as a writer ([above](#who-gets-past)): the same blocks, words and statuses as a person's.
- Without the grant: 403 `Resource not accessible by integration`, `FORBIDDEN` over GraphQL.
- The bot is `merged_by`, `mergedBy`, the actor of the timeline's `merged`, and the merge commit's author as `slug[bot]` with its noreply address; GitHub commits it (I). A squash is its pull request's author's, whoever merges (C `merge-ok`).
- An App whose own approval counts may merge on it: nothing in the docs separates approver and merger (D _about_ restricts only the author's approval).

The twin does all of this: [App writers](app-writers.md#merges) has the details.

An App may also write rules. With `administration:write` its installation reads and writes all 33 operations and the three mutations as an admin does.

## Not modelled

[Rulesets](rulesets.md), which apply beside the rule, the strictest winning, are a model of their own. The [merge queue](merge-queue.md), which waits on the same blocks as [auto-merge](domain-pull-requests.md#auto-merge) does, is a model of its own too, for a ruleset's and for [protection's own](merge-queue.md#turning-it-on). Required deployments. Custom roles with "bypass branch protections" or "push protected branch" (Enterprise). `allow_fork_syncing` is stored and has no effect until [merge-upstream](../tasks/backlog/merge-upstream.md) is served. The past-week rule on which contexts the settings page offers isn't an API rule.

## Build state

What runs today: rules by pattern, from GraphQL, a seed or `/_twin/events`, and a branch's own from REST, whole and by its parts; pull request reviews (`approvals`, `dismiss_stale`, `code_owners`, `last_push`, and who may dismiss one, `dismissers`) and status checks (`checks`), with their blocks and the up-to-date one; conversations resolved (`conversations`); admins included and the bypass list ([who gets past](#who-gets-past)); updates and deletions of a protected branch from every source, `git push` included, with force pushes and deletions allowed (`force_pushes`, `deletions`) and the force push list (`force_pushers`), which REST can't write; push restrictions and blocked creations (`pushers`, `block_creations`), at the merge, an update and a creation; the lock (`lock`), a linear history (`linear_history`) and signatures (`signatures`), at the merge and at an update; and GraphQL, to read and to write ([per rule](#reading-and-writing-rules), and [checks](checks.md#required-checks)); and the merge queue (`merge_queue`), from a seed or `/_twin/events` alone. That is every setting of [the rule](#the-rule): none is refused whole any more.

| Card | Builds |
| --- | --- |
| [166](../tasks/done/166-branch-rule-model.md) | **Built**: the rule, patterns, the effective rule, the plan |
| [167](../tasks/done/167-rest-branch-protection.md) | **Built**: REST, the whole rule and its review part |
| [168](../tasks/done/168-rest-required-checks.md) | **Built**: REST, the required checks and which App they are pinned to |
| [169](../tasks/done/169-admin-merge-bypass.md) | **Built**: admins included, and the bypass list, at the merge |
| [170](../tasks/done/170-conversation-resolution-gate.md) | **Built**: conversations, at the merge |
| [171](../tasks/done/171-app-pull-merges.md) | **Built**: an App merging, and updating a branch |
| [172](../tasks/done/172-app-gate-protection.md) | **Built**: [the review gate](app-writers.md#a-review-gate) on GitHub's own API |
| [173](../tasks/done/173-protected-branch-updates.md) | **Built**: updates and deletions of a protected branch over the APIs; force pushes and deletions allowed |
| [174](../tasks/done/174-protected-git-pushes.md) | **Built**: `git push`'s answer; lock, linear history and signatures, for merges and updates |
| [175](../tasks/done/175-push-restriction-lists.md) | **Built**: push restrictions and block creations |
| [176](../tasks/done/176-graphql-protection-reads.md) | **Built**: GraphQL's reads, `refUpdateRule` included |
| [177](../tasks/done/177-graphql-protection-mutations.md) | **Built**: GraphQL's mutations |
| [178](../tasks/done/178-codeowners-review-requests.md) | **Built**: CODEOWNERS, its errors and the reviews it asks for |
| [179](../tasks/done/179-strict-review-rules.md) | **Built**: code owner approval, last push approval, who may dismiss reviews |

## Open questions

Each keeps its refusal, or the rule served as said, until a capture ([capture-branch-protection](../tasks/backlog/capture-branch-protection.md)).

|  | Question | Until then |
| --- | --- | --- |
| B1 | The exact words of every refusal marked W | the words above |
| B2 | Creating a rule for a pattern that has one: the words, the type; are patterns compared ignoring case? | T's words, `UNPROCESSABLE`; case counts |
| B3 | Requiring linear history when neither squash nor rebase is allowed, and turning both off under such a rule | refused by name |
| B4 | Node ID prefixes of the allowances, and their order; which side of a conflict is which, and whether the losing rule lists it too | as above; both list it |
| B5 | A rule on a repository that becomes private on Free, or whose plan lapses | refused by name |
| B6 | Does a push restriction change `mergeStateStatus`, or only the viewer's merge? | only the merge |
| B7 | The order of blocks, and whether a merge names one or all; `is failing` or `has failed.` | the first; `has failed.` |
| B8 | Another open pull request with the same head and a blocking review | refused by name |
| B9 | What is a "reviewable push": does an update from the base, or a push that leaves the diff alone, need a new approval or dismiss one? | last push: refused by name where the decision turns on it, until someone else approves again. Dismissal: any move of the head |
| B10 | Do outdated or minimized threads count toward conversation resolution? | outdated do; a thread whose root is minimized does too, though the twin can't minimize a review comment |
| B11 | `delete_branch_on_merge` with a protected head branch | refused by name |
| B12 | Does `enforce_admins` switch off the bypass list? | refused by name when both are set and it matters |
| B13 | Does an App with `administration:write` bypass as an admin does? | refused by name when it matters |
| B14 | Pushing a mergeable pull request's commits to its base | refused by name |
| B15 | The status and words of a refused `POST /merges`, `update-branch` and `POST /git/refs` | refused by name |
| B16 | A push of several refs of which one is protected | none is taken |
| B17 | Does a merge under "require review from code owners" need an owner of a renamed file's old name as well as one of its new? | both, as both are asked |
| B19 | Does a retarget from a deleted base ask new owners, and as whom? To ask: delete a merged base whose child's files have an owner only on the new base. Is a team asked for the first time where a member reviewed before? A timeline shows an anonymous reader only "a team" | refused by name; yes |
| B20 | A writer's `PUT`: 403 or 404? | 403 where the repository is visible |
| B21 | Which settings a `PUT` leaves alone; a GraphQL rule with reviews on and no count | as above |
| B22 | How recent is "recently provided", which App when several did, and does an App's commit status count? | refused by name, but for one App's run within 7 days |
| B23 | REST on a branch whose rule is a wildcard | reads and `PUT` as above; the rest refused by name |
| B24 | Dismissing a review without being listed: the status and words; may an admin always, under `enforce_admins` too? | refused by name; an admin may, unless `enforce_admins` is on and the list leaves them out, when it is refused by name |
| B25 | Removing a required context that isn't there: an error, or the list as it is? | refused by name |
| B26 | Rebasing verified commits where signatures are required: refused, or merged unsigned? | refused by name |
| B27 | Renaming a locked branch | refused by name, but for someone past the lock |
| B28 | What `branchProtectionRules`, `branchProtectionRule` and `node(id:)` show someone who isn't an admin: the rule, null, or an error. That `refUpdateRule` exists for them suggests less than the whole | the whole rule, its lists included |
| B29 | What the mutations answer to a pattern no branch can have, a count outside 0 to 6, a blank context, an archived repository and a plan without protection; what `requiresApprovingReviews` reads with a count of 0 | refused by name, the plan as `FORBIDDEN`; true |
| B30 | A mutation that sends a setting of a part that is off, such as a count without `requiresApprovingReviews`: kept, dropped, or the part turned on? | refused by name, unless sent as off |
| B31 | Letting someone push who isn't there, can't write to the repository, or is an App without `contents:write`; more than 100 in all: a 422 and its words, or left out of the list? | refused by name; someone on the list who loses write stays |
| B32 | Taking someone off the push list who isn't on it: an error, or the list as it is? | refused by name |
| B33 | `GET …/restrictions/teams` "includes child teams" (D spec): does it list those of a team on the list? | refused by name where one has any; `restrictions` itself shows the teams named |
| B40 | Does marking a draft ready ask an owner whose request was withdrawn without a review, as a push doesn't? To ask: withdraw it, convert to a draft, mark ready. The one public case found had asked the owner again by hand between | refused by name |
| B41 | Which addresses name an owner: any verified one, or only a public one? What does the error of an unknown address suggest? | noreply and verified; `suggestion` is null |
| B42 | The order owners are asked in | users, then teams, by path |
| B44 | `codeowners/errors` for a file that has no effect: 3 MB or more, or no plan for it. [Two people](https://github.com/orgs/community/discussions/55942) got `"errors": []` for a private repository's malformed file whose page showed errors, and neither says the plan. To ask: a malformed file on a private repository of a Free organisation, and one of 3 MB | refused by name |
| B45 | In an error, is `column` counted in characters or bytes, and what does a tab count? Is one owner unknown on two lines two errors? | characters, a tab one; yes |
| B46 | Which members does a team with review assignment on ask as a code owner, in what order and by whose events, and does the team stay asked beside them without "require review from code owners"? | refused by name |
| B50 | Last push approval: does an approval sent after the push, for a commit from before it, count? | refused by name where it matters |
| B51 | Who is the last pusher of a branch that came with its repository (a fork, a template, the first commit)? | refused by name where it matters |
| B52 | Naming someone who can't write to the repository among those who may dismiss reviews, or more than 100 | refused by name, as for the push list (B31); someone on the list who loses write stays |

**Which matter most to an App that reviews and merges**: B9 (its approval after an update from the base), B13 (an App that also manages rules), B10 (an outdated thread left open), B22 (a check required before or after its first run), B7 (the words it matches on), and [P21](domain-pull-requests.md#open-questions) (whether a bot's approval counts).

## Sources

GitHub's docs, under `docs.github.com/en/`, read 2026-12-23. The branch pages are in `repositories/configuring-branches-and-merges-in-your-repository/`.

| Name here | Page |
| --- | --- |
| _about_ | [About protected branches](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches) |
| _managing_ | [Managing a branch protection rule](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/managing-a-branch-protection-rule) |
| _troubleshooting_ | [Troubleshooting required status checks](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks) |
| _reviews_ | [Pull request reviews](https://docs.github.com/en/pull-requests/reference/pull-request-reviews) |
| _codeowners_ | [About code owners](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners) |
| _renaming_ | [Renaming a branch](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-branches-in-your-repository/renaming-a-branch) |
| _rules_, _rulesets_ | [Available rules](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets), [About rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets) |
| _signatures_ | [About commit signature verification](https://docs.github.com/en/authentication/managing-commit-signature-verification/about-commit-signature-verification) |
| _merges_ | [Pull request merges](https://docs.github.com/en/pull-requests/reference/pull-request-merges) |
| _permissions_ | [Permissions required for GitHub Apps](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps) |
| _plans_ | [GitHub's plans](https://docs.github.com/en/get-started/learning-about-github/githubs-plans) |
| spec, schema | [REST branch protection](https://docs.github.com/en/rest/branches/branch-protection) and `specs/github/`: the same operations in both API versions |
| _last pusher changelog_ | [Last pusher and locked branch](https://github.blog/changelog/2022-10-20-new-branch-protections-last-pusher-and-locked-branch) (GitHub, 2022); its staleness by merge base is in [Security enhancements to required approvals](https://github.blog/changelog/2023-06-06-security-enhancements-to-required-approvals-on-pull-requests/) (GitHub, 2023) |
| _bypass changelog_ | [Allow bypassing required pull requests](https://github.blog/changelog/2021-11-19-allow-bypassing-required-pull-requests/) (GitHub, 2021) |

Third parties, read the same day. Each is one party's report, not GitHub's word:

- _BloodHound_: [Mitigating controls](https://bloodhound.specterops.io/opengraph/extensions/github/mitigating-controls), a table of tests against live repositories: pushes and creations under reviews, restrictions, lock and `enforce_admins`. It tested people and custom roles, no Apps and no merges.
- _Wikimedia_: [T282449](https://phabricator.wikimedia.org/T282449), a push refused with GH006 and the restriction's words.
- _last pusher_: [community discussion 77578](https://github.com/orgs/community/discussions/77578), an approval from before the last push that didn't count, and the pull request page's words.
- _already protected_: [a public gist](https://gist.github.com/flipdazed/587dd0069f683aee77f01f0b9dfb21f6) quoting `createBranchProtectionRule`'s error.
- _go-github_: [the client's request types](https://github.com/google/go-github/blob/v75.0.0/github/repos.go), which say of `contexts` and `checks` that only one is sent, and send each list of who may push as an array.
- Public pull requests' timelines, in repositories that use GitHub's own CODEOWNERS, for [who is asked, and when](#codeowners). Their pages show the time, the actor and "as a code owner" of each request:
  - _pushes_: [community discussion 84184](https://github.com/orgs/community/discussions/84184): pushing to an open pull request "automatically triggers review requests from everyone who is associated with any of the files in the diff". [nixpkgs 319526](https://github.com/NixOS/nixpkgs/pull/319526), in the push's second. [cpython 120971](https://github.com/python/cpython/pull/120971): someone who isn't the author pushes a change to a workflow file, and is the one who asks its owners.
  - _bases_: nixpkgs [340300](https://github.com/NixOS/nixpkgs/pull/340300), [315720](https://github.com/NixOS/nixpkgs/pull/315720) and [326926](https://github.com/NixOS/nixpkgs/pull/326926), within two seconds, by who changed it. nixpkgs' [contribution guide](https://github.com/NixOS/nixpkgs/blob/ebaf43d1633e9783c4681e9632841153dc0335b0/CONTRIBUTING.md) warned of both, and advised a draft meanwhile.
  - _reopened_: [nixpkgs 261801](https://github.com/NixOS/nixpkgs/pull/261801): opened again months later, it asks an owner it hadn't in the same second, and not the one it had.
  - _reviewed_: cpython [120835](https://github.com/python/cpython/pull/120835) and [143126](https://github.com/python/cpython/pull/143126), whose later pushes ask new owners and not the one who reviewed; [163113](https://github.com/python/cpython/pull/163113), a reopening; [159945](https://github.com/python/cpython/pull/159945) and [163155](https://github.com/python/cpython/pull/163155), drafts made ready; [nixpkgs 328896](https://github.com/NixOS/nixpkgs/pull/328896), a new base.
  - _withdrawn_: cpython [120914](https://github.com/python/cpython/pull/120914), whose later pushes ask two new owners and not the one who left; [119231](https://github.com/python/cpython/pull/119231) and [125734](https://github.com/python/cpython/pull/125734); [103905](https://github.com/python/cpython/pull/103905), a team and a reopening.
  - _reviewed first_: a push, cpython [121073](https://github.com/python/cpython/pull/121073) (approved by one of the file's two owners, it asks the other alone) and airflow [75387](https://github.com/apache/airflow/pull/75387); a draft made ready, airflow [76493](https://github.com/apache/airflow/pull/76493), [75521](https://github.com/apache/airflow/pull/75521) and [77219](https://github.com/apache/airflow/pull/77219), each asking a file's other owners and not the one who had commented.
  - _own push_: [airflow 76334](https://github.com/apache/airflow/pull/76334): someone pushes to a bot's pull request, and asks another owner and himself.
  - _base's file_: [cpython 121073](https://github.com/python/cpython/pull/121073): the file [gave an owner](https://github.com/python/cpython/pull/123812) its one path while it was open, and she is asked ten months later, by its next push. nixpkgs 261801's reopening went by the base's file as it was then.
  - _renames_: [airflow 60994](https://github.com/apache/airflow/pull/60994), one file moved out of an owned directory to where nobody owns it, which asks the directory's owners; [44116](https://github.com/apache/airflow/pull/44116), an owner of the old name only.
  - _by hand_: [cpython 102763](https://github.com/python/cpython/pull/102763), one case.
  - _bots_: [community discussion 23064](https://github.com/orgs/community/discussions/23064), GitHub's staff, and a reader who got the `Invalid owner`. [asyncapi/website 547](https://github.com/asyncapi/website/pull/547) and others before it ask none of the people on a line with a bot, and [618](https://github.com/asyncapi/website/pull/618), opened once the bot was off it, asks them. [A tool's notes](https://github.com/BargLabs/darz/blob/main/docs/checks.md) on a test repository say the line is skipped and an earlier one applies.
  - _kept_: community discussions 84184 and [66936](https://github.com/orgs/community/discussions/66936).
- [Trunk's failure list](https://docs.trunk.io/merge-queue/reference/github-api-failures) quotes merge refusals for reviews and checks.
