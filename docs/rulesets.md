# GitHub rulesets domain

> How the twin will model a repository's rulesets (milestone 6): the ruleset, how every matching one combines with the branch's protection rule, who bypasses which, the words of a refusal, reading and writing, and the open questions. A design: the [cards](../tasks/backlog/ruleset-cards.md) build it.

It extends [branch protection](domain-branch-protection.md), whose blocks, words and functions it reuses. The labels C, D, T, I and W are [that doc's](domain-branch-protection.md#how-to-read-this); **R*n*** is an [open question](#open-questions) here. Pages and reports were read 2026-12-24 and are in [Sources](#sources). **Nothing about rulesets is captured.**

**Built so far** is said in each section: where one says "does", it is built; where it says "will", it is the design. A ruleset with a rule whose effect isn't built is refused whole, by name, from [one list](#the-model).

## The ruleset

```mermaid
flowchart LR
    P[the branch's protection rule, at most one] --> L
    R1[ruleset 1] -->|active, conditions match| L
    R2[ruleset 2] -->|active, conditions match| L
    L[the branch's layers] --> A{which hold this actor?}
    L --> S[reviewDecision, mergeStateStatus, auto-merge: all of them]
    A --> M[merge gates]
    A --> V[Violations: update, creation, deletion]
```

A ruleset belongs to a repository and has (D spec):

| Part | Values | In the twin |
| --- | --- | --- |
| `name` | any; two in one repository can't share one (T _duplicate name_) | the same, across targets |
| `target` | `branch` (default), `tag`, `push`, `repository` | `branch` and [`tag`](#tags); the others refused |
| `enforcement` | `active`, `disabled`, `evaluate` (Enterprise only) | `active` and `disabled`; `evaluate` refused |
| `conditions.ref_name` | `include` and `exclude`: full refs, patterns, `~DEFAULT_BRANCH`, `~ALL` | the same |
| `rules` | a list, each a type with parameters | [below](#rules) |
| `bypass_actors` | actor and mode | [below](#who-gets-past) |

Up to 75 a repository (D _about_). Two names that differ only in case are refused by name (R21).

**Which refs.** One `include` must match and no `exclude` may (D spec), against the full ref, `refs/heads/main`. `~DEFAULT_BRANCH` is whatever is the default branch now (I). The branch needn't exist (D spec, `rules/branches`). Patterns are fnmatch with `FNM_PATHNAME` (D _creating_), so `prdomain.MatchesBranch` is the matcher, asked by `prdomain.RulesetMatches`, for a [tag](#tags) too. GitHub lists `\` escapes and `[^a]` sets as unsupported; a pattern with either is refused by name, as is one that doesn't start with `refs/heads/`, or `refs/tags/` for tags, and isn't one of the two `~` names (R1). An empty `include` matches nothing (I, from "one of these must match").

A fork doesn't get its parent's rulesets (D _organisation_).

### The model

- **Domain**: `prdomain.Ruleset` is what one says (`ruleset.go`), checked in `ruleset_check.go`, its conditions in `ruleset_conditions.go`, its events in `events_ruleset.go`. `Domain.Rulesets` has a repository's, by ID, and `Domain.MatchingRulesets` the active ones that match a branch or a tag, named in full.
- **Projection**: `rulesets`, `ruleset_conditions`, `ruleset_checks`, `ruleset_dismissers` and `ruleset_bypass` hold what the events say, nothing derived. `prproj.Reader` has `Rulesets`, `RulesetByID` and `MatchingRulesets`, with the bypass actors' IDs. `Ruleset.AppliesTo` is the one rule for which branches and tags, on both sides.
- **The refused list** is `refusedParts` in `ruleset.go`, one line for each part, and `UnmodelledRuleTypes` for the rules with no model. A card that builds an effect takes its line off.
- **A ruleset without rules** asks nothing of a branch, whoever it lets past, so it is no layer, and none of the refusals below for a branch that a ruleset matches (R9, R18) arise (I).

## Rules

| Rule type | Status | As a setting the model has |
| --- | --- | --- |
| `pull_request` | first slice | `Reviews` (`Approvals` 0 to 10, `DismissStale`, `CodeOwners`, `LastPush`, `Dismissers`), `Conversations`; `allowed_merge_methods` is new |
| `required_status_checks` | first slice | `Checks`; `do_not_enforce_on_create` is new |
| `non_fast_forward` | first slice | not `ForcePushes` |
| `deletion` | first slice | not `Deletions` |
| `required_linear_history` | first slice | `LinearHistory` |
| `creation` | first slice | new: nobody makes a matching branch |
| `update` | first slice | new: nobody moves a matching branch, a merge included |
| `required_signatures` | first slice, its own card | `Signatures`, and creations too |
| `pull_request` with `required_reviewers` | refused; later | its own team and file pattern matching, beside CODEOWNERS |
| `branch_name_pattern`, `tag_name_pattern`, `commit_message_pattern`, `commit_author_email_pattern`, `committer_email_pattern` | refused; later | their own matching on names, messages and emails, regular expressions included |
| `merge_queue` | refused until the queue [lands](merge-queue.md#what-is-built) what it builds, though its parameters are read, checked and kept | the [merge queue](merge-queue.md) |
| `workflows`, `required_deployments`, `code_scanning`, `code_quality`, `code_coverage`, `copilot_code_review`, `license_compliance_scanning` | refused | no domain |
| `file_path_restriction`, `max_file_path_length`, `file_extension_restriction`, `max_file_size` | refused | push rulesets, private and internal repositories only (D _available_) |

**A ruleset with anything refused is refused whole**, by name (`ErrRulesetUnmodelled`, a 501 and `NOT_IMPLEMENTED`), from a seed and `/_twin/events`, and from both APIs when they write one. A disabled one too: it could be switched on. An effect no card has built yet is on that same list, as [branch protection](domain-branch-protection.md#how-to-read-this) did it.

**What a rule leaves out is allowed.** Protection forbids force pushes and deletion until a setting allows them; a ruleset only where it has the rule (T _atrium_: a deletion went through without `deletion`). The translation has to set `ForcePushes` and `Deletions` for a ruleset without those rules.

Two parameters have no effect here, are stored and are shown: `update_allows_fetch_and_merge`, as protection's `allow_fork_syncing`, and `require_extra_approval_for_unattributed_changes`, which acts only on pull requests Copilot opens by itself (D _available_), which no event makes.

## How they combine

GitHub's rule (D _about_): "A ruleset does not have a priority. Instead, if multiple rulesets target the same branch or tag in a repository, the rules in each of these rulesets are aggregated. If the same rule is defined in different ways across the aggregated rulesets, the most restrictive version of the rule applies. As well as layering with each other, rulesets also layer with protection rules". Its example: a ruleset with signed commits and 3 reviews, over protection with a linear history and 2 reviews, gives all three with 3 reviews.

**Decision: a list of layers, never one merged rule.** A branch's layers are its effective protection rule, if any, then every active ruleset that matches, by ID. A change has to satisfy each. Merging them into one rule first would be wrong, because a bypass lifts one ruleset only (T _spike_, _devctl_), and would lose where a refusal came from. GitHub's own log has the same shape: a rule suite is a list of evaluations, each naming its `rule_source`, with `protected_branch` one of the kinds (D spec's example).

"Most restrictive" follows, since each requirement is a condition and all must hold:

| Rule type | Over several layers | Source |
| --- | --- | --- |
| Pull request required | if any asks | D _about_ |
| Approvals | the highest number | D _about_'s example; T _mergify_ |
| Code owners, last push, conversations | if any asks | D _about_ |
| Dismiss stale approvals | if any asks, whoever pushes | D _about_ for the setting; whose push, I |
| Who may dismiss | must be allowed by every layer that restricts it | I |
| Merge methods | those every layer allows, and the repository. None left: no merge | D _available_ for one ruleset and the settings, T _staff_; I between rulesets |
| Required checks | every one of every layer. A context pinned to an App in one layer and to none in another is two, both to be met. The same pair twice is one | D _about_; the pair I (R2) |
| Up to date (`strict`) | if any layer asks that also requires a check: it "will not take effect unless at least one status check is enabled" (D spec) | D _about_; per layer, I (R2) |
| Linear history, signatures | if any asks | D _about_'s example |
| No force push, no deletion, no creation, no update | if any forbids. Protection that _allows_ force pushes doesn't override a ruleset that forbids them | D _about_, _available_ ("Enabling force pushes will not override any other rules") |
| Lock, push restrictions, admins included | protection's own; no ruleset has them | D spec |

### What the decision functions need

The rule functions take a branch's layers ([layers.go](../internal/eventlog/prdomain/layers.go)). `RulesetLayer` makes a ruleset's, with every rule the model has: what the refused ones do together is built and tested with made-up layers.

```go
// Layer is one source's requirements of a branch.
type Layer struct {
	Source  RuleSource     // SourceProtection or SourceRuleset, with its ID and its pattern or name
	Rule    ProtectionRule // in the settings protection already has
	Ruleset *RulesetExtras // nil for protection: Creation, Update, Methods, ChecksNotOnCreate, Bypass
}
```

- **`layers(branch)`** is what every gate and check asks, protection's first. `effectiveRule(branch)` stays for what is protection's alone: the rule an API reads, and who may rename. `prproj.Reader.LayersFor` gives an API the same, with the viewer as the layers see them.
- **`AsksOf(layers)`** is the strictest of each setting: the highest number, and whether any asks. A gate asks it of all the layers, or of some.
- **`WhoPasses(actor, layer, block, atMerge)`** is asked of each layer. A ruleset's looks at `RulesetExtras.Bypass`, its bypass actors, only: no admin, `enforce_admins` or list of protection's counts there. Where the answer is R4's or R40's it is refused by name, and only then: a block nobody would hit is not asked.
- **`Evaluated(actor, layers)`** are the layers that are there for an actor: all but the rulesets they are [exempt](#exempt) from. A merge, `MayDismiss`, `Bypassed` and the reads that foretell a write ask it first.
- **A merge** asks each layer's blocks in turn ([merge_rules.go](../internal/eventlog/prdomain/merge_rules.go)): `mergeGates` says which hold it, whoever makes it, and `held` what each does to this actor. Protection alone is refused for its first. With a ruleset among them, `mergeRules` lists every violation, as `Violations` does for another update: one block from several layers is one, with the highest number of approvals that isn't met and [the checks counted together](#the-words), and where one of them isn't known the merge is refused by name. A ruleset whose requirements are met changes nothing of protection's own answer.
- **`AsksOfMerge`** says whether a layer can ask anything of a merge. A ruleset about creations, deletions and force pushes alone can't, so it is left out of `viewerCanMergeAsAdmin`, and alone is nothing for auto-merge to wait for (R51). One with a pull request rule can, though it asks for no approval: with nothing to wait for, auto-merge is refused for a clean status, as under a protection rule (I).
- **`Decide` and `Gate` know no layers.** `reviewAsks` and `gateRequirements` give them what the layers ask together, a context that several require in the same way once (`RequiredOnce`).
- **`Violations`** goes through the layers: `Violation{Block, Words, From []RuleSource}`. One block named by two layers is one violation, in the first's words, from two sources (R3), but for the checks, which `checksTogether` words for all the layers at once. Which layer's checks haven't passed matters here, so `BranchChange.Checks` is a verdict for each source, for a creation on the commit the branch is made at. Where passage of any layer isn't known the whole change is refused by name, though another refuses it too: the answer names every violation, and one of them would be a guess.
- `needsPull`, which hides the checks when a pull request is needed, is protection's alone ([below](#the-words)), and hides protection's own checks only.
- **`BlockUpdate` and `BlockCreation`** are a ruleset's. The merge methods aren't a block: `MethodAllowed` takes the layers, and comes before them.
- **`MayDismiss`** wants a yes from every layer that restricts dismissals. An admin is held like anyone by a ruleset's; a bypass actor is R30.
- **`merge-async` without `bypass_rules`** is refused by name where the viewer gets past any layer that asks for what isn't met, though another may hold them too. Each layer is asked for itself: an admin past a protection rule that is met, whom a ruleset holds, is told what the ruleset holds the merge for.
- **`Bypassed`** is `Violations` for the rulesets that let the actor past, but don't exempt them, for [the notice](#the-words).

`reviewDecision`, `mergeStateStatus` and auto-merge ask all the layers, whoever looks: a bypass actor still reads `REVIEW_REQUIRED` and `BLOCKED`, and auto-merge doesn't use a bypass (T _bypass by API_), as [protection](domain-branch-protection.md#who-gets-past) has it. Someone [exempt](#exempt) is the exception.

The number in a merge's refusal (`At least 2 approving reviews…`) is the highest of the layers that hold the merger, so one they get past doesn't raise it. `Reader.RequiredApprovals` is the highest of all the layers, whoever looks.

**In SQL** ([apply_layers.go](../internal/projection/prproj/apply_layers.go)) `branch_layers` is a system's table, one row per branch and source (`rule_id` or `ruleset_id`), kept after every event, since a new default branch changes what `~DEFAULT_BRANCH` matches, and the view `branch_asks` its strictest, `AsksOf` as `MAX` of each column. The view `branch_layer_checks` has every context they require. The decision and gate systems read those; `branch_protection` stays protection's own.

## Who gets past

Bypass actors are named in the ruleset, each with a mode (D spec). Admins, organisation owners and Apps that administer are held like anyone unless they are listed (T _spike_: an admin read `never`), so B13's question doesn't come up.

| `actor_type` | Who | In the twin |
| --- | --- | --- |
| `RepositoryRole` | everyone with the role: `actor_id` 5 is admin (T _spike_), 2 maintain and 4 write (T _role IDs_) | served. Someone whose role is above the one listed is refused by name where it decides (R4). Any other ID is refused |
| `OrganizationAdmin` | organisation owners; not for a user's repository, `actor_id` ignored (D spec) | served |
| `Team` | its members, child teams' too (I, as for protection's lists). Not a secret team (D _creating_) | served; a secret team refused (R5) |
| `Integration` | an App by ID. One that isn't installed is a 422, `Actor … integration must be part of the ruleset source or owner organization` (T _orbital_) | served |
| `User` | a person, on a repository's ruleset (D _user bypass_) | served |
| `DeployKey` | any deploy key with write | refused: no domain |

Who someone is comes from `prdomain.RuleActor`: their role on the repository, whether they own the organisation, and their teams. A role lets past those who have exactly it.

Being listed gives nobody access (I). What a mode does, for its own ruleset alone (T _spike_, _devctl_):

| Mode | A merge of a pull request | Any other update, creation or deletion |
| --- | --- | --- |
| `always` | gets past, unasked: a plain `PUT …/merge` merges (T _bypass by API_) | gets past |
| `pull_request` | gets past the same way (T _bypass by API_) | held (D _creating_; T _spike_) |
| `exempt` | the rules aren't run (D spec) | the same |

One report says a bypassed ruleset's higher approval count still held a bot (T _contrary_). It was an explanation, not a test, and two tests go against it; it is R6. Another has admins on the list unable to merge under `update` (T _contrary_), where the _spike_'s admin could.

**Beside protection's own bypass.** Each source's exemption lifts that source only (I, from the two tests above): an admin past the protection rule is held by a ruleset that doesn't list them, and a ruleset's bypass actor by the protection rule. Someone in both layers' lists gets past both.

A `merge-async` without `bypass_rules` that needs a bypass stays refused by name, as [protection's](domain-branch-protection.md#who-gets-past). So does a merge by a bypass actor with a method the ruleset doesn't allow (R7: GitHub's staff say a bypass was added, a later report over the API that it isn't honoured): only where a ruleset they get past is what disallows it, for one that holds them refuses it plainly.

### Exempt

An exempt actor's rules aren't evaluated (D spec), so the layer isn't there for them. Built. All believed; what isn't marked is inferred from that.

- **Writes.** They get past at a merge, an update, a creation, a deletion and a rename, as `always` does. They may also merge by a method the ruleset doesn't allow and dismiss a review it keeps to others, which for a bypass actor are R7 and R30. `merge-async` needs no `bypass_rules` for that ruleset. Another ruleset, or protection, holds them all the same.
- **The merge state** is the viewer's: the same pull request read `mergeStateStatus: BLOCKED` to an admin under `pull_request` and `CLEAN` under `exempt` (T _spike_). The systems keep everyone else's in the `pulls` row. Someone exempt has theirs worked out from the other layers when they read it, by the same rules ([read_exempt.go](../internal/projection/prproj/read_exempt.go)), over both APIs and before a push has reached the pull request too. A closed one's is as things are now, where everyone else's keeps what the checks were at the close. Nothing the twin serves filters by the merge state.
- **Someone who may be exempt**, being above an exempt role (R4) or an App with as much access (R40), reads `UNKNOWN` where that makes a difference, as for [a review whose weight isn't known](domain-pull-requests.md#review-decision), and is refused by name where it decides a write.
- **`reviewDecision`** is everyone's, and refused by name to someone exempt where it would be another without the ruleset (R161). `isRequired`, and `required` over REST, are about the branch, whoever asks (R163).
- **Auto-merge** can't be enabled by someone who is, or may be, exempt from a ruleset that asks something of a merge: refused by name (R160). One enabled before they were exempt waits for every layer.
- **`viewerCanMergeAsAdmin`** leaves the ruleset out: there is nothing to bypass.
- **A webhook's `mergeable_state`** is nobody's own, so an exempt App is told `blocked` (R162).
- **Stale approvals** are dismissed by an exempt person's push too, as [whoever pushes](#how-they-combine).
- **The notice** of a push says nothing of the ruleset. For someone past it always who may be exempt as well, the push is taken and the notice says in the twin's words that it isn't known.

## What it holds

**A merge.** [Protection's blocks](domain-branch-protection.md#what-a-rule-does-to-a-merge), plus `update`, which holds every merge for whoever isn't past it (T _atrium_, _spike_), with `mergeStateStatus` `BLOCKED` (T _spike_). A merge method that isn't allowed changes no merge state (I, as linear history). It is refused before anything a layer holds the merge for, as a method the settings turn off (I). Built: `update`, all of `pull_request` but `required_reviewers`, the checks, `strict` (`BEHIND`), linear history, which refuses a merge commit alone, and [signatures](#signatures).

**An update** ([protection's list](domain-branch-protection.md#what-a-rule-does-to-a-branch)) by `update`, `pull_request`, the checks, linear history, [signatures](#signatures) and `non_fast_forward`; all are built. `strict` is about pull requests, and holds no other update (I). Under `pull_request`, one that lands an open pull request's head stays refused by name (B14); under `update` alone it is refused like any (I).

**A dismissal** of a review by anyone but those a ruleset's `dismissal_restriction` names, an admin too (I), is refused by name, as [protection's](domain-branch-protection.md#what-a-rule-does-to-a-merge) (B24).

**A deletion** by `deletion` only; `update` doesn't hold it (T _atrium_).

**A creation** by more than protection has:

| Rule | At a creation |
| --- | --- |
| `creation` | refused (D _available_) |
| `required_status_checks` | held, unless `do_not_enforce_on_create` (D spec; T _sw-books_: a new branch from a commit without the checks). Built: what has been reported on that commit counts, so one at a commit whose checks passed is made, and a revert's, whose commit is new, never is. What comes after on the branch is an update, and held |
| `required_signatures` | "we check only the commits that aren't accessible from other branches" (D _available_). Built, [below](#signatures) |
| `pull_request`, `required_linear_history`, `update`, `non_fast_forward`; protection's checks | not held (I: there is nothing to update; R8) |

**A rename** of a branch a ruleset matches, or onto such a name, is refused by name for whoever isn't always past all of them (R9). Someone who is renames it over GraphQL; REST's answer says whether the branch is protected, so where a ruleset and no protection rule matches the new name it is refused by name before anything is written (R18). A condition that names a branch stays as written.

**Auto-merge** can be enabled where only a ruleset asks for something (T _bypass by API_), an `update` included (I), and then waits for every layer. A method the ruleset doesn't allow is refused as one the settings turn off (I); one it stops allowing under a pull request that waits leaves it waiting (I, as P28 of [auto-merge](domain-pull-requests.md#auto-merge)).

### Signatures

Which commits count as signed is [protection's rule](domain-branch-protection.md#what-a-rule-does-to-a-merge), `prdomain.SignaturesOf`: GitHub's own are verified, a person's without a signature isn't, and one that came signed, or as if GitHub had committed it, the twin can't verify. All believed.

- **A merge** is held by an unsigned commit of the head, whatever the method, and reads `BLOCKED`. One of a commit that can't be verified is refused by name and reads `UNKNOWN`. A rebase of verified ones is refused by name ([B26](domain-branch-protection.md#open-questions)).
- **An update** is held by an unsigned commit it brings in, so by a push or a contents write, but not by `createCommitOnBranch`. One that can't be verified is refused by name.
- **A creation** is held by an unsigned commit that no other branch reaches (`BranchChange.Starts`). One only a tag or a pull request has counts as new: a tag isn't a branch (I). A branch made at another's tip, renamed, or made by a revert, whose commit is GitHub's, brings none. A protection rule asks nothing of a creation, even beside a ruleset that does.
- **Several refs in one write**, a push or `updateRefs`: the other branches are as they were before it, in whatever order its refs come ([writing.go](../internal/eventlog/prdomain/writing.go), R130). So a second branch at the same new commit doesn't let the first through, and one made as the branch that had its commits goes does.
- **A bypass actor's** push is told of the unsigned commits, at a creation too. Where they can't be verified the push is taken, as the outcome is known, and the notice says in the twin's own words that this part of it isn't (R131). So it does for an annotated tag moved forward (R153).

### The words

| Where | Shape | Source |
| --- | --- | --- |
| `git push` | `remote: error: GH013: Repository rule violations found for refs/heads/main.`, then as below, then `! [remote rejected] main -> main (push declined due to repository rule violations)` | T _GH013_ |
| `PUT /pulls/{n}/merge` | 405, `Repository rule violations found`, a blank line, the violations | T _atrium_, _bench-coach_ |
| `mergePullRequest` | the same message, `UNPROCESSABLE` | T _librarian_, _picard_ for the message; the type I |
| `PUT /contents/…` | 409, the same message; making the first branch of an empty repository where that is held, refused by name (R50) | T _atrium_ |
| `PATCH /git/refs/…` | 422, the same message | T _atrium_ |
| `DELETE /git/refs/…` | 422, the same message | I, from `PATCH` |
| `POST /git/refs`, a creation | 422, `Reference update failed` | T _atrium_, _hanzo_ |
| `revertPullRequest`, a creation | `UNPROCESSABLE`, `Repository rule violations found` and the violation | T _revert_; the type I |
| other GraphQL ref mutations | the same, `UNPROCESSABLE` | I |
| `POST /merges`, `update-branch`, a rename | refused by name with the violations | as protection's B15 |

A push's refusal in full, with a line per violation:

```
remote: error: GH013: Repository rule violations found for refs/heads/main.
remote: Review all repository rules at https://github.com/acme/api/rules?ref=refs%2Fheads%2Fmain
remote:
remote: - Changes must be made through a pull request.
remote:
remote: - Required status check "test" is expected.
```

A merge asked for with `merge-async` is refused by name with the violations, as under protection. How several violations are parted over the APIs isn't settled: the reports elide it (R3). The twin parts them by a blank line (W). A REST refusal cites the operation's own documentation, not protection's article (I, R52). `prdomain.RulesetRefused` says a refusal has this shape, and `RulesetWords` is its message.

| Violation | Words | Source |
| --- | --- | --- |
| update | `Cannot update this protected ref.` | T _atrium_, _spike_ |
| creation | `Cannot create ref due to creations being restricted.` | T _atrium_, _revert_ |
| force push | `Cannot force-push to this branch` | T _animichi_, _factoryctl_ |
| pull request | `Changes must be made through a pull request.` | T, all of them |
| approvals | `At least 1 approving review is required by reviewers with write access.` | T _devctl_ |
| a check | `Required status check "test" is expected.`; failed, `… is failing.`; several, `2 of 2 required status checks are expected.`; the rest below, W | T _spike_, _librarian_, _agaric_ |
| merge method | `Merge commits are not allowed on this repository.`, without the header, as the setting's refusal; the other methods W | T _methods_ |
| deletion, linear history, signatures, conversations, code owners, last push | protection's | W |

- **A satisfied rule isn't named** (T _bench-coach_, _spike_): a merge under `update` and `pull_request` names only the first.
- **A push is told of the pull request and the checks both** (T _spike_, _bench-coach_, _agaric_), where protection names the checks only to someone who needs no pull request.
- **Several checks** are counted, not named: "n of m", where m is every check that the layers holding this actor require, each once (R2), passed ones too, and n those that haven't. So a writer whom protection's one check and two rulesets' three hold is told of 4, and an admin, past protection, of 3 (I). One that hasn't passed is named, however many are required (I). Those in progress or failing are said as the expected are, `2 of 2 required status checks are failing.`, and a mix as `3 of 4 required status checks have not succeeded: 1 expected, 1 in progress, 1 failing.` (W, R100). Where whether a layer holds the actor isn't known, the number isn't, and the whole is refused by name.
- **Protection alone** keeps [its own words](domain-checks.md) for a check, the first and `… has failed.`, whatever rulesets match.
- **Order**: update (T _atrium_), force push, pull request, checks (T _animichi_), then protection's order; by ruleset ID across rulesets (I). T _spike_, with two rulesets, had the update last, which fits. A merge has the approvals and the conversations in the pull request's place.
- **What is missing of the reviews is named once**: the approvals, else a code owner's, else the last push's, as protection's merge has it (R80).
- **Protection and a ruleset both violated.** That it is refused is certain, how it reads isn't (R10). The twin answers in the ruleset's shape with every violation (W). With protection's alone, protection's shape, whatever rulesets match.
- **A push that uses a bypass** goes through and is told so: `remote: Bypassed rule violations for refs/heads/main:`, then what it would have been refused for, parted as in a refusal and with the checks counted for the rulesets bypassed (R120). There is one such block per branch and tag, creations and deletions too, in the order git sends the refs (I). A write over an API isn't told (I). An exempt one isn't told (I, D spec: no bypass entry). Protection's own bypasses print one as well (D _bypass messages_), which the twin doesn't; the words there are R11.

## Causes

| Event | Cause |
| --- | --- |
| `repository_ruleset_created{repo, ruleset}` | A ruleset made. A name that is taken is `ErrExists` |
| `repository_ruleset_edited{repo, id, ruleset}` | Changed: `ruleset` is all of it as it stands after |
| `repository_ruleset_deleted{repo, id}` | Removed |

They are the webhook's three actions. Each carries the whole ruleset, for [the reasons a protection rule's do](domain-branch-protection.md#causes); a partial `PUT` is worked out by the command handler. The ID is the `_created` event's sequence, and an edit keeps it and `created_at`. Actors are named in the event by login, slug and role, and kept by ID: one renamed stays, a deleted team leaves, and one who has since lost what listing them takes (an App uninstalled, a team made secret) stays through an edit, as [on protection's lists](domain-branch-protection.md#who-gets-past) (I).

```json
{
  "name": "protect main",
  "enforcement": "active",
  "include": ["~DEFAULT_BRANCH"],
  "exclude": [],
  "rules": {
    "pull_request": { "reviews": { "approvals": 1 }, "conversations": true, "methods": ["squash"] },
    "checks": {
      "strict": false,
      "required": [{ "context": "gate", "app_id": 12 }],
      "not_on_create": false
    },
    "deletion": true,
    "non_fast_forward": true,
    "linear_history": false,
    "signatures": false,
    "creation": false,
    "update": { "fetch_and_merge": false }
  },
  "bypass": [
    { "role": "admin", "mode": "pull_request" },
    { "app": "mender", "mode": "always" }
  ]
}
```

A bypass actor is one of `role`, `org_admins`, `team`, `app`, `user` and `deploy_keys`. `target` is left out for `branch`. A rule left out isn't there, and a parameter GitHub's request may leave out (`methods`, `extra_approval`, `not_on_create`, `fetch_and_merge`) is left out where it was (R16). A rule with no model has GitHub's own key (`"workflows": {…}`), and is refused by it. Rules are keyed by type, so a type given twice can't be written; an API request with one is refused by name (R12). The order in which the API shows them is fixed (I, R12).

The actor needs admin, or an App's installation `administration:write` (D _permissions_). The story builder has `Ruleset(name, …)`, which makes one or edits it, and `DeleteRuleset(name)`. A ruleset changes no `updatedAt` but its own (I).

**The plan**: public repositories on every plan, private ones on Pro, Team and Enterprise Cloud (D _about_). So [protection's rule](domain-branch-protection.md#causes) holds here, refusals included: `ErrProtectionPlan` for a private repository of a Free organisation (the message W), by name for a user's. A change of plan or visibility that would strand a ruleset, a disabled one too, is refused as it is for a protection rule (`orgdomain.ErrRulesStranded`).

## Reading and writing

Built: all four rows over REST, and the first three [over GraphQL](#graphql).

| Operation | Who | Notes |
| --- | --- | --- |
| `GET …/rulesets`, `GET …/rulesets/{id}` | anyone with read (D _about_), anonymous on a public repository (I) | list items have no rules, conditions or bypass actors (D spec's example; T _hidden actors_ for the last) |
| `GET …/rules/branches/{branch}` | anyone with read; an App with `metadata:read` (D _permissions_) | below |
| `POST`, `PUT`, `DELETE` | admin; an App with `administration:write` | 201, 200, 204 (D spec) |
| `GET …/rulesets/{id}/history`, `…/{version}` | the same, `write` even to read (D _permissions_) | below |

- **`bypass_actors`** is there only for someone who may write the ruleset, and left out, not empty, for the rest (D spec; T _hidden actors_). **`current_user_can_bypass`** is for every reader: `always`, `pull_requests_only`, `never` or `exempt` (D spec), and only on `GET …/rulesets/{id}`.
- **An App with `administration:read` or less**: GitHub's list has these reads under a permission "Rulesets", and marks that others do (D _permissions_). It isn't among an installation's in the spec, so the twin takes `administration:read`, and refuses by name with less (R13).
- **A disabled ruleset** is one admins see. "Anyone with read access … can view its active rulesets" (D _about_) leaves open whether the others see it, so a list or a read that turns on one is refused by name for them (R14).
- **A list item** has its `target` too, which the description's example leaves out (I).
- **`GET …/rules/branches/{branch}`** is every rule of every active ruleset that matches, each with `ruleset_source_type`, `ruleset_source` and `ruleset_id`, uncombined, for any name, whoever asks (D spec), but one with a `*`, `?` or `[`, which the description rules out (R62). Protection's rule isn't in it (D spec: "from rulesets", I). The order is ruleset ID, then type (I, R12).
- **`includes_parents`** changes nothing without organisation rulesets. `targets` filters.
- **A `PUT`** may leave out any key (D spec); one left out keeps its value, and `rules`, `conditions` and `bypass_actors` given replace the whole of theirs (I, R15). A `POST` without conditions is refused by name (R1).
- **What wasn't sent** (`allowed_merge_methods`, `require_extra_approval_…`, `do_not_enforce_on_create`): GitHub's default as read back isn't documented, so REST leaves the key out, and GraphQL answers not implemented where the field can't be null (R16). An absent list of methods allows all three (I).
- **Refused requests**: a name taken is 422 `Name must be unique` (T _duplicate name_, body W); the App above; the 76th ruleset, 422 (words W). Without permission, as [protection's writes](domain-branch-protection.md#reading-and-writing-rules) (I). Every other 422 is by name (R5).
- **[History](#history)** is the ruleset's own events: a version's ID is its event's sequence, its actor the event's (I), its `state` the ruleset as that event left it (D spec).

### REST

`service_ruleset.go` reads and `service_ruleset_write.go` writes, over `rulewrite`'s `RulesetChange`, `Rules` and `RuleList`, which GraphQL shares. All believed; each line here is inferred unless it says otherwise.

- **Order.** A read: the repository's 404, the plan's 403, the ruleset's 404, then R14. A write: 401 or the App's grant, the repository's 404, `Must have admin rights`, archived, the plan, the ruleset's 404, then the body.
- **Who may write**, and so sees `bypass_actors` and disabled rulesets, is an admin whose token has the repository's scope, or an App with `administration:write` on a repository its installation covers. The answers to a `POST` and a `PUT` have `bypass_actors` and no `current_user_can_bypass`.
- **`current_user_can_bypass`** is the most that any entry gives them (`prdomain.RulesetBypass`). Where a listed role decides it for someone above that role (R4), or for an App (R40), the read is refused by name.
- **A body is read whole**, then refused by the domain if the twin hasn't built what it says. A key that isn't a write's is ignored at the top, where clients send back what they read, and refused by name beneath it. A null is refused by name. A wrong type outside a rule's parameters is 422 `Invalid request.` (W), and so is a `POST` without `name` or `enforcement`.
- **A `PUT` that changes nothing**, or without a body, is a 200 and records no event.
- **An actor already on the ruleset** can be sent back by a writer who can't see it.
- **`integration_id` left out** is a check from any source, and stays left out.
- **An empty `required_reviewers`** asks for nobody, and is the same as leaving it out (R44). One with anybody is refused.
- **A branch's rules** are read as the rulesets are, 404 and the plan's 403 included, but a disabled ruleset is out for everyone (D spec), so R14 doesn't come up. An App needs what every App has.
- **The node ID** is `RRS_` over `[0, "Repository", repository ID, ruleset ID]`, from the description's example, which decodes to `[0, "User", 4, 1]`.

### History

`service_ruleset_history.go`, over `Reader.RulesetVersions` and `RulesetVersion`. Believed.

- **A version** is each event that left the ruleset, its making and its latest state included (I, R61), the newest first (D spec's example). A `PUT` that changes nothing is none.
- **`state`** has what the description's example has: the ruleset with its `bypass_actors`, without `node_id`, `_links` and times.
- **Who it named** keeps the ID they had, a team deleted since too (I).
- **Who may read it.** An App without `administration:write` gets GitHub's 403 (D _permissions_). A person who isn't an admin gets a 404, as for a read of branch protection (I): the description lists a 404 and no 403.
- **A version an App made** is refused by name, and so is a page with one (R60).
- **A deleted ruleset** has no history: 404, as the ruleset (I).
- **Kept in a table**, `ruleset_versions`, a row for each event with the ruleset as JSON and the IDs of who it named. The ruleset's own tables hold only what stands now, and an event's names may be somebody else's later, so the IDs are taken in the event's tick.

### GraphQL

Built: the reads, `Repository.ruleset(databaseId:)` and `rulesets`, `Ref.rules`, and `node(id:)` for a ruleset, a rule and a bypass actor (`resolver_ruleset*.go`), to the viewers REST serves. All believed; each line here is inferred unless it says otherwise. The writes are [the mutations](#the-mutations).

- **Who reads.** As REST: `NOT_FOUND`, then the plan's `FORBIDDEN` in REST's words (R90), then R14. An App without `administration:read` is refused by name (R13), but for `Ref.rules`, which needs what every App has; `RepositoryRule.repositoryRuleset` is refused to it.
- **`bypassActors`** is null for whoever can't write the ruleset (R14), and one asked for as a node is not found. `actor` is the team, the App or the user, and null for a role or the owners, which have fields of their own. A team the viewer can't see is refused by name.
- **There is no `currentUserCanBypass`.**
- **No ruleset by that ID** is null (R91). `includeParents` changes nothing. `targets` filters, before R14 is asked; an empty list is refused by name.
- **`rules(type:)`** filters. `parameters` is null for a type without any, and for an `update` written without its one. `dismissalRestriction` is null where nobody is named, and `allowedActors` are node IDs, users then teams; an App there is refused by name (R42). `requiredReviewers` isn't served.
- **`Ref.rules`** is `GET …/rules/branches/{branch}` in another order: the schema's default is the latest updated first (D schema), which goes by the ruleset's times, ties and one ruleset's rules in REST's order. `TYPE` is refused by name (R93). A [tag](#tags) has those of the rulesets about it, which REST has no operation for.
- **Node IDs.** A rule's (`RRU_`) and a bypass actor's (`RRBA_`) are over the ruleset's and the rule's type, or who is let past, so an edit that keeps them keeps the ID (R92).

#### The mutations

`createRepositoryRuleset`, `updateRepositoryRuleset` and `deleteRepositoryRuleset` (`mutation_ruleset.go`) append REST's events, through the same `RulesetChange`. What REST refuses they refuse: its 422s are `UNPROCESSABLE` in the same words, its 403s `FORBIDDEN`, its 404s `NOT_FOUND`, and what it refuses by name `NOT_IMPLEMENTED`. All believed; each line here is inferred unless it says otherwise.

- **Order.** The App's grant, the repository, who, archived (by name, as branch protection's mutations), the plan, the ruleset, then the input. So a writer is told of a missing permission for a disabled ruleset too, and R14 doesn't come up.
- **A creation's `sourceId`** is a repository. An organisation or an enterprise is refused by name.
- **An update** replaces each part it is sent and keeps the rest (R15). An explicit null is a part left out (R110). One that changes nothing records nothing.
- **The payload** has the ruleset as it now reads; a deletion's has `clientMutationId` alone.
- **A bypass actor** is exactly one of `actorId`, `repositoryRoleDatabaseId`, `organizationAdmin` and `deployKey`, where a false gives nobody; none, or several, is refused by name (R112), and so is an enterprise's. `actorId` is the node ID of a user, a team or an App. One the viewer can't see is `NOT_FOUND`, unless it is on the list already; REST, which has no such answer, refuses it by name (R5), but takes any App.
- **A rule's `parameters`** are under its own type. Another type's are refused by name, and so is a rule's `id`, unless it is that of the ruleset's own rule of that type, as a client that sends back what it read has it (R111).
- **A type REST's description lacks**, as `LOCK_BRANCH`, is refused by name, as any without a model.
- **`dismissalRestriction.allowedActors`** are node IDs, read as `actorId`. An App is refused by name (R42), and so are people on one that is off (R45).

**Fields that say what protection does**, on a branch that a ruleset matches:

| Field | Served |
| --- | --- |
| `branchProtectionRule`, `GET …/protection` | protection's alone: null, 404 without a rule (I) |
| `viewerCanUpdateBranch`, `viewerCanEditFiles`, `viewerCanDeleteHeadRef` | from the layers |
| `isRequired`, and `required` on REST's combined status | whether any layer requires the check (I). `required` is there on a branch with any layer, false where none requires it, and left out without one (I, [C6](domain-checks.md#open-questions)). Built |
| `viewerCanMergeAsAdmin` | false for a `pull_request` bypass (T _luna_), for someone a ruleset holds who isn't an admin, for anyone the protection rule holds, or on a conflict. Refused by name for an `always` bypass and for an admin a ruleset holds (R17), where the ruleset can ask something of a merge |
| REST's `protected` on a branch, `refUpdateRule` | refused by name where only a ruleset with rules matches (R18), a tag's `refUpdateRule` too: `GET …/branches/{branch}`, a page of `GET …/branches` with such a branch on it (any of them, with the `protected` filter) and `…/branches-where-head`; a `status` webhook that lists one is withheld. Where a protection rule matches too, protection's |

## Rule suites

GitHub keeps every evaluation: a push, merge or API write, with `pass`, `fail` or `bypass` and each rule's result (D spec). They are derived, so the twin would work them out and store nothing. But **the log can't give the failures**: a refused push or merge appends no event. A list without them would look complete and lie. So the four operations stay `later`. Serving them needs a decision: whether a refused attempt is a cause, and so an event. The layers and `Violation.From` already have what an evaluation says.

## Tags

Built ([tag.go](../internal/eventlog/prdomain/tag.go)). A `tag` ruleset is one about `refs/tags/`, and all that ever holds a tag: protection has no rule for one. `Violations`, `WhoPasses`, the [words](#the-words) (T _GH013_, a tag's creation) and each door's answer are the branch's, over `git push`, REST's `git/refs` and GraphQL's `createRef`, `updateRef`, `updateRefs` and `deleteRef`. Each line here is inferred unless it says otherwise.

- **Its conditions** start with `refs/tags/`. `~ALL` is every tag, and `~DEFAULT_BRANCH` is refused by name (R150). A ruleset about branches never holds a tag, nor one about tags a branch of the name.
- **Its rules** are `creation`, `update`, `deletion`, `non_fast_forward` and `required_signatures`. `pull_request`, `required_status_checks`, `required_linear_history` and `merge_queue` are refused by name (R151).
- **Its bypass** is `always` or [`exempt`](#exempt), whom the notice tells nothing. `pull_request` "is only applicable to branch rulesets" (D spec), and is refused by name (R152).
- **`creation`, `update` and `deletion`** each hold that change alone, as for a branch.
- **`non_fast_forward`** holds a tag moved to a commit that doesn't have the old one in its history. An annotated tag stands for the commit it names. One moved back is held; where either end is annotated and the commits go forward, whether GitHub calls it forced isn't known, and it is refused by name (R153), but only for someone the rule holds.
- **`required_signatures`** asks about commits (D spec: "Commits pushed to matching refs must have verified signatures"), so an annotated tag's own signature is neither asked for nor read (R155). A move is asked about the commits it brings in. A new tag is asked about those that **no branch** reaches, whatever other tags do (R154), since the words are "the commits that aren't accessible from other branches" (D _available_). So a tag on what a branch has is taken, signed or not. One pushed together with the branch that brings its commits is held, for the branches are as they were before the push (R130). A tag of a tree or a blob brings none.
- **An edit may turn a ruleset** from branches to tags (D spec: a `PUT` has `target`), with conditions to fit. The webhook's `changes` has no place for a target, so an edit of that alone is withheld (R19).
- **Reads.** `Ref.rules` of a tag has its rules, and `Ref.refUpdateRule` is refused by name where a ruleset holds it (R18). `GET …/rules/branches/{branch}` is about branches only.
- **A move of an annotated tag** needs `force` over the APIs, wherever the commits are. A `git push` of one is always recorded as forced, since git asks that of the client and doesn't tell the server.

## Organisation rulesets

Later: they need Team or Enterprise (D _organisation_), which the test org hasn't, so nothing could check them. They would be more layers, by ID, with the organisation as source, matched by repository name, property or ID first; a repository's can only add to them (D _organisation_). Nothing here has to change for that but where `layers` looks.

## Webhooks

Built: `repository_ruleset`, with `created`, `edited` and `deleted`, for Apps with `administration:read` (D _webhooks_). One delivery per event, whichever way it came. All believed.

- **`repository_ruleset`** is the ruleset as REST shows it (D spec), read by the same code as the installation reads the rest, but with its bypass actors as a writer sees them (I), though the App may only read (R72), and disabled ones too. `current_user_can_bypass` is left out: a payload has no one who asks. A `deleted` one is as it was.
- **`changes`**, on an edit alone, has only what changed (D spec):
  - `name` and `enforcement`, each with the old value as `from`.
  - `conditions.updated`, one entry: the `condition` as it now is, and in `changes` the old list, `from`, of `include`, `exclude` or both. A repository's ruleset always has the one condition, `ref_name`, so none is ever `added` or `deleted`. The same patterns in another order are a change, as they read back so (I).
  - `rules`, matched by type, as a ruleset has one of each (R12): `added` as they are now, `deleted` as they were, and `updated`, each a `rule` as it is now. What an updated one was isn't there (R71): compare it with the ruleset as last told.
- **Withheld**: an edit that leaves `changes` empty, which is one of the bypass actors alone, or of nothing at all, as a seed can write one (R19), as [W62](webhooks.md#open-questions). Changed beside something else, the new bypass actors are in the ruleset and nothing says they changed. So is a delivery whose ruleset REST refuses to that installation by name, as an App (R42), or a team it can't see, among who may dismiss.

A rule reaches it once the domain takes it; until then its changes are tested beneath the refusal, as every type's are, against GitHub's schema (`payload_repository_ruleset_test.go`).

## Open questions

Each keeps its refusal, or the rule served as said, until [the capture](../tasks/backlog/capture-rulesets.md).

|  | Question | Until then |
| --- | --- | --- |
| R1 | A condition without `refs/heads/`, with `\` or `[^a]`, and no conditions at all: refused, or stored and never matching? | refused by name |
| R2 | One context required by two rulesets, one pinned to an App: one check or two in "n of n"? Does one ruleset's `strict` cover another's checks? | two; no. Built |
| R3 | The same violation from two rulesets: named once or twice? What parts several in an API's message? | once; a blank line |
| R4 | Does a listed role cover the roles above it? | refused by name where it decides |
| R5 | The words for a role that doesn't exist, a secret team, an actor of another organisation, a user who has been given nothing on the repository, owners or dismissers on a user's repository, a check or pattern that isn't valid, no merge method, and an actor or a method given twice | refused by name |
| R6 | Does a bypassed ruleset's approval count still hold a merge that another ruleset with a lower count also gates? | no |
| R7 | Does a bypass lift `allowed_merge_methods` over the API? | refused by name |
| R8 | Does `pull_request`, `update` or a linear history hold the making of a branch? | no |
| R9 | Renaming a branch a ruleset matches, by an admin who isn't a bypass actor; and whether a condition that names the branch follows | refused by name; it stays as written |
| R10 | How a refusal reads when protection and a ruleset are both violated, and in what order | the ruleset's shape, protection's first |
| R11 | The bypass notice when protection's rule is what was bypassed | none is printed |
| R12 | Two rules of one type in one ruleset; the order rules and rulesets are listed in | refused by name; by ID, then the order of [the event](#causes) |
| R13 | What an installation needs to read a ruleset | `administration:read`, else refused by name |
| R14 | Whether someone who isn't an admin sees a disabled ruleset; `bypassActors` for them over GraphQL | refused by name; null |
| R15 | A `PUT` that leaves out `bypass_actors`, `rules` or `conditions` | they stay |
| R16 | What the optional parameters read back as when they weren't sent | left out over REST; not implemented over GraphQL where not null |
| R17 | `viewerCanMergeAsAdmin` for an `always` bypass, and for an admin past protection but held by a ruleset | refused by name |
| R18 | `protected` on a branch, and `refUpdateRule`, where only a ruleset matches | refused by name |
| R19 | The webhook of an edit that changes only the bypass actors, or nothing | withheld |
| R20 | A linear history required where the repository allows neither squash nor rebase merges, or stops allowing them under it, as [protection's B3](domain-branch-protection.md#open-questions) | refused by name |
| R21 | Whether two rulesets' names may differ only in case | refused by name |
| R30 | Does a ruleset's bypass let its actor dismiss a review, where the ruleset says who may and doesn't name them? | refused by name |
| R40 | Is an App with as much access as a listed role on the list? | refused by name where it decides |
| R41 | What `actor_id` reads back as for `OrganizationAdmin` | left out |
| R42 | Is an `IntegrationInstallation`'s `id` in `allowed_actors` the installation's or the App's? And a `RepositoryRole` there, which the event has no place for | refused by name |
| R43 | A rule without a parameter the description requires, or without `parameters` | refused by name |
| R44 | Whether `required_reviewers: []` reads back as `[]` | left out, as when it isn't sent |
| R45 | A `dismissal_restriction` with `enabled` false and people listed: are they kept? | refused by name |
| R50 | The answer to a contents write that would make the first branch of an empty repository, where `creation` or a required check holds it | refused by name |
| R51 | The words for enabling auto-merge where the base has only a ruleset that asks nothing of a merge: no rule, or a clean status? | refused by name; `viewerCanEnableAutoMerge` is false |
| R52 | Whether an API's message, or a push's, ends with an empty line, and what `documentation_url` a ruleset's refusal has | no; the operation's |
| R60 | The `actor` of a version that an App made: its `type`, and whether `id` is the App's or its bot's | refused by name |
| R61 | Whether a ruleset's making and its latest state are versions, or only what an edit replaced (the description: "the ID of the previous version") | both are |
| R62 | A branch's rules for a name with a wildcard character, which the description says it can't have | refused by name |
| R70 | In the webhook's `changes`, is a list with nothing in it (`rules.added`, `conditions.deleted`) empty, or left out? And what is a condition's `target` there, whose old value the schema has room for? | left out, both |
| R71 | What string `changes.rules.updated[].changes.configuration.from` is: the schema gives its type alone, and a rule's parameters are an object | left out, and `changes` with it |
| R72 | Does the webhook tell an App that can't write the ruleset who gets past it, which REST doesn't? And of a disabled one, as R14? | yes to both |
| R80 | A merge that lacks an approval, a code owner's review and one of the last push, under a ruleset that asks for all three: is each named, or the first? | the first |
| R90 | What GraphQL answers for the rulesets of a private repository whose plan has none | `FORBIDDEN`, in REST's words |
| R91 | `Repository.ruleset` for an ID that isn't there: null alone, or with a `NOT_FOUND`? | null alone |
| R92 | The node IDs of a rule and a bypass actor: their prefixes and parts, and whether an edit keeps them | the twin's own |
| R93 | `Ref.rules`: whether `CREATED_AT` and `UPDATED_AT` are a rule's own times, and whether `TYPE` goes by name or by the enum's order | the ruleset's; refused by name |
| R94 | How `repositoryRoleName` is spelled: `admin`, `maintain` and `write`, or as the website has them | in lower case |
| R100 | How several checks that haven't passed read when they aren't all expected, and whether one of several is named or counted | [the twin's words](#the-words); named |
| R101 | Whether the "n of m" counts the checks of the layers this actor gets past, or each ruleset's apart | only of those that hold them, together |
| R110 | An explicit null in a mutation: a part left out, a list emptied, or refused? | left out |
| R111 | A rule's `id` that isn't of the ruleset's own rule of that type, on a creation too; and parameters of another type than the rule's | refused by name |
| R112 | A bypass actor input that names nobody, or is several at once | refused by name |
| R120 | How the lines of a bypassed push's notice are parted, whether several checks are counted there, and whether a creation or a deletion prints one | as in a refusal; counted; it does |
| R130 | Several refs in one write: do the "other branches" of a new one include those the same write makes, moves or deletes? | no: as they were before it |
| R131 | Whether a bypassed push is told of commits whose signatures the twin can't verify | taken; named as not implemented, beside the rest of the notice |
| R140 | Does `check_suite.app.events`, in a `check_suite` webhook, name `repository_ruleset` for an App subscribed to it? The schemas' lists of its values lack it, where the description's own schema of an App takes any | it does |
| R150 | What `~DEFAULT_BRANCH` means in a ruleset about tags, which the description gives for branches alone | refused by name |
| R151 | `pull_request`, `required_status_checks`, `required_linear_history` and `merge_queue` in a ruleset about tags: taken, and what do they hold? | refused by name |
| R152 | The answer to a bypass actor with `pull_request` in a ruleset about tags | refused by name |
| R153 | Is an annotated tag moved to one whose commit is ahead, or to another on the same commit, a force push to `non_fast_forward`? | refused by name where it holds them; named as not implemented to one who bypasses it |
| R154 | Is a new tag asked for the signatures of the commits that no branch has, or that no ref has? | that no branch has |
| R155 | Does `required_signatures` ask an annotated tag for a signature of its own? | no, of its commits only |
| R160 | Does auto-merge enabled by someone exempt wait for the ruleset, and can they enable it where nothing else holds the merge? | refused by name; enabled before, it waits |
| R161 | `reviewDecision` to someone exempt from the ruleset that asks for the reviews: everyone's, or what the other layers ask? | refused by name where they differ |
| R162 | The `mergeable_state` in a webhook to an App that is exempt | as for anyone |
| R163 | Is a check that only a ruleset requires `isRequired` to someone exempt from it? | it is |

**Which matter most to an App that reviews and merges**: R10 and R3 (the words it matches on), R13 (whether it can read what holds it), R6 (whether its bypass works), and R18.

## Sources

GitHub's docs. The ruleset pages are in `repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/`.

| Name here | Page |
| --- | --- |
| _about_ | [About rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets) |
| _available_ | [Available rules for rulesets](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets) |
| _creating_ | [Creating rulesets for a repository](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository) |
| _organisation_ | [Creating rulesets for repositories in your organization](https://docs.github.com/en/organizations/managing-organization-settings/creating-rulesets-for-repositories-in-your-organization) |
| _permissions_ | [Permissions required for GitHub Apps](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps) |
| _webhooks_ | [Webhook events and payloads](https://docs.github.com/en/webhooks/webhook-events-and-payloads#repository_ruleset) |
| _user bypass_ | [User bypass and branch renaming](https://github.blog/changelog/2026-05-07-repository-rulesets-user-bypass-and-branch-renaming) (GitHub, 2026) |
| _bypass messages_ | [Info messages for bypassing branch protections in git](https://github.blog/changelog/2023-03-29-info-messages-for-bypassing-branch-protections-in-git/) (GitHub, 2023) |
| spec, schema | [REST rules](https://docs.github.com/en/rest/repos/rules) and `specs/github/`: the same rule schemas in both API versions |

Third parties, each one party's report and not GitHub's word:

- _spike_: [claude-workflow 169](https://github.com/askrzypczak/claude-workflow/issues/169), a controlled test of two rulesets on a throwaway repository, `pull_request` against `exempt`: merges, pushes, the merge state and the rule log.
- _devctl_: [giantswarm/devctl 2463](https://github.com/giantswarm/devctl/issues/2463), two rulesets, a bypass on one, held by the other.
- _bypass by API_: community discussions [113172](https://github.com/orgs/community/discussions/113172) and [136531](https://github.com/orgs/community/discussions/136531), an App as a bypass actor in both modes, merging and with auto-merge.
- _contrary_: [community discussion 168259](https://github.com/orgs/community/discussions/168259), and a comment in 113172.
- _atrium_: [jeiang/atrium 85](https://github.com/jeiang/atrium/issues/85), an App that bypasses nothing, at each door.
- _bench-coach_: [pull 3](https://github.com/losched16/bench-coach/pull/3); _hanzo_: [cloud 127](https://github.com/hanzoai/cloud/issues/127); _sw-books_: [113](https://github.com/ghanbak/sw-books/issues/113); _factoryctl_: [117](https://github.com/Consultologist/factoryctl/issues/117).
- _GH013_: community discussions [102825](https://github.com/orgs/community/discussions/102825) and [183879](https://github.com/orgs/community/discussions/183879), whole push refusals, a tag's among them.
- _bypassed pushes_: _agaric_ [4082](https://github.com/jfolcini/agaric/issues/4082), _animichi_ [1843](https://github.com/lifeodyssey/animichi/issues/1843), [forgedb 410](https://github.com/hoodiecollin/forgedb/issues/410) and [statamic 15524](https://github.com/statamic/cms/issues/15524).
- _librarian_: [1456](https://github.com/joshjhall/librarian/issues/1456); _picard_: [71](https://github.com/sbroenne/picard-code/issues/71); _revert_: [cli 14281](https://github.com/cli/cli/issues/14281). Merge and revert refusals over GraphQL.
- _methods_: [diskguardian 31](https://github.com/madeinoz67/diskguardian/pull/31) and [mergeloop 173](https://github.com/agent-labs-dev/mergeloop/issues/173) for the words; _staff_: [community discussion 146284](https://github.com/orgs/community/discussions/146284); against it, [kroxylicious 5361](https://github.com/kroxylicious/kroxylicious/issues/5361).
- _hidden actors_: [terraform-provider-github 3687](https://github.com/integrations/terraform-provider-github/issues/3687) and [github-settings-as-code 137](https://github.com/Vivswan/github-settings-as-code/pull/137).
- _role IDs_: [the Terraform provider's docs](https://registry.terraform.io/providers/integrations/github/6.3.1/docs/resources/repository_ruleset), "at the time of writing".
- _duplicate name_: [nickvigilante/infrastructure 44](https://github.com/nickvigilante/infrastructure/pull/44); _orbital_: [obsidian-orbital 42](https://github.com/MMoMM-org/obsidian-orbital/issues/42); _luna_: [gh-luna 74](https://github.com/jonesbusy/gh-luna/pull/74); _mergify_: [its docs on rulesets](https://docs.mergify.com/merge-queue/github-rulesets/).
