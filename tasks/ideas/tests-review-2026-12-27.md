# Tests that check less than they say, 2026-12-27

> A read-only review by breaking, on a detached copy of main at aaee481a: of the oracles, models, lists and end-to-end tests tried, most caught the fault they exist for or were counted alive; ten check less than their name or comment says, the worst being the test that is to find a wrong "no" in the event type table, which missed 28 of 48, and three faults were found that no test run here catches.

## Verdict

**No test was found empty as `TestTwoLayersAgree` was.** Every replay with a callback in `prproj` calls it for every event, and the random models, the saved-log property and Buildkite's and npm's tests count what they came upon and fail on too little.

What is weak is of three kinds:

- **A test that runs every system everywhere, on stories that can't show the difference** (finding 1). It is the only thing said to hold the `gate` and `size` columns of the event type table.
- **Lists that say "every" and hold a part, or hold what is declared and not what is done** (findings 2, 4, 6, 9, 10).
- **A reader nobody asks as** (finding 3), and a key nobody changes (finding 5).

## How it was looked at

- **By breaking.** A fault was put in the twin's code, or in a table, and the test that exists for it was run alone. Faults were built with `go test -overlay`, so the tree was never edited. A fault that passed was then run against the packages around it, to tell "this test misses it" from "no test has it".
- **By counting.** Where a comparison sits in a callback or behind a guard, a line was added to count how often it ran and on how many distinct values.
- **The event type table, row by row.** Each of its 48 `gate` and `size` cells was turned to `no` (one build, the row chosen by a variable) and the test that is said to find a wrong no was run. Each survivor was run against all of `internal/projection/prproj` and its `worlds` shard, and those that survived that against `internal/github/rest` and `internal/server` (four of them against all of both, the others against the tests their column can touch).
- **Not run**: the mutation gate, any full suite, the agreement suite on the faults (but its base world once, to count requests), the fidelity replay, `cmd/*`.

## Tests that check less than they say

Ranked by what rests on each.

### 1. `TestNarrowSystemsMissNothing` misses most wrong rows of the event type table

- **Where**: `internal/projection/prproj/scope_test.go:86`; the claim it carries is at `internal/eventlog/typetable/typetable.go:34` ("A test of prproj runs every system after every event, and finds a no that is wrong of any of the columns") and `internal/projection/prproj/scope.go:15`.
- **What rests on it**: every `no gate` and `no size` of the table, which every card with a new event type fills, and the narrow scopes of `scope.go`. So `mergeStateStatus`, the checks gate and `size` as every consumer reads them.
- **The fault that passes**: a row's `gate` or `size` written as `no`. Of the 48 cells turned (31 `gate`, 17 `size`):

  |                                                                              | Cells |
  | ---------------------------------------------------------------------------- | ----- |
  | Caught by this test, `TestNarrowGateUnderAPush` or `TestSizeOfWhatGitPushes` | 20    |
  | Missed by them, caught by another test of `prproj`                           | 11    |
  | Missed by all of `prproj` and its `worlds` shard                             | 17    |

- **Four of the 17 were shown to be real faults**, each by a story of about ten lines that passes on main and fails with the row turned, when given to the same comparison (`besideEverywhere`):
  - `pr_merged | no gate`: under a strict checks rule, a second pull request merges and the first is not behind. Only `TestConsumerMergesOnceChecksPass` of `internal/server` catches it.
  - `branch_committed | no gate` and `file_deleted | no gate`: a commit made on a pull request's head through the API leaves the verdict of the old head, so a required check that passed still reads as passed. Nothing run catches either.
  - `pr_opened | no size`: a pull request from a fork doesn't count the fork's files in the base's `size`. Nothing run catches it.
- **Why**: the stories have every type once, but not under the rule that makes it matter (a strict rule with two pull requests on one base, a check passed before the head moves, a fork with a file its base lacks). The random worlds (`random_world_test.go:167`) offer no thread event and no `branch_committed`, their forks hold the blobs their sources hold, and most of their merges are refused.
- **Smallest fix**: in the observer of `besideEverywhere` (`scope_test.go:48`), note for each type whose row says `gate` or `size` whether an event of it changed a gate column of `pulls`, or `repos.size`, in the database that skips nothing; fail for a type that never did, as the stories can't tell a wrong no for it. Then the stories it asks for.
- **Not tried**: the `rules` column (20 rows say `no rules`).

### 2. `TestEveryServedGraphQLFieldIsCompared` accounts for under a quarter of the served fields

- **Where**: `internal/github/agreement/coverage_test.go:146`, with `gqlChecked` at `:47`.
- **Counted**: `fields.txt` serves 2,179 coordinates. The test asks for a column or a reason for 495 of them, those on 34 types and four more coordinates. The other 1,684 are on 339 types: `Mutation` 106, `Issue` 74, `PullRequestReviewComment` 49, `PullRequestReview` 39, `IssueComment` 37, `Team` 36, `Commit` 34, `BranchProtectionRule` 32, and 605 on connections, edges, payloads and `PageInfo`.
- **The fault that passes**: a field served on `Issue`, `Team` or a comment (`Issue.bodyText`, `Issue.participants`, `IssueComment.viewerCanPin`) with no column and no line in `gqlUnmatched`. `docs/api-agreement.md` says the check is for `Query`, `Organization`, `User` and `Repository`, which is older than the list.
- **What still stands**: a REST key that no column maps fails the base world, and the `graphql` package's own tests caught the two fields broken here (`Issue.viewerDidAuthor`, `Issue.includesCreatedEdit`, by `TestIssueReadsGraphQL`). What is absent is the agreement, not every test.
- **Smallest fix**: turn the list over: name the types left out, each with its reason (connections, edges, payloads, `Mutation`), and check all others. `Issue` and the comments will then need their lines.

### 3. `TestEventsFeeds` reads the public feed of a repository made private only as nobody

- **Where**: `internal/server/events_feed_workflow_test.go:250`, under the comment "A feed follows access as it is now".
- **The fault that passes**: `f.public && r.Private()` taken out of `internal/github/rest/service_events.go:79`. Whoever can still read the repository, its owner, then has its old events in `GET /events`, `/orgs/{org}/events` and `/users/{username}/events/public`. The feed tests of `internal/server`, `internal/github/rest`, `internal/twin` and `internal/world` pass.
- **Smallest fix**: one line after `:250`, the same read as `world.Frank`. Tried: it passes on main and fails with the fault.

### 4. `TestRegistry` holds a contract's test, not its subtest

- **Where**: `cmd/contracts/registry_test.go:118`, `checkTestsExist` at `:70`. Its own case at `:104` takes `TestOne/sub` where there is no `sub`.
- **Counted**: 72 of the registry's 271 rows name a subtest. All resolve today (70 as literals, two made with `Sprintf`).
- **The fault that passes**: a subtest renamed or removed. `mise run contracts` would report it missing, but neither `check` nor `verify` runs that (`mise.toml:194`), so the row stays green.
- **Smallest fix**: look for the subtest's name as a literal in the package's tests, with the computed names listed.

### 5. `TestReuse` changes neither `go.mod` nor an executable bit

- **Where**: `scripts/suite/suite_test.go:212` ("a change to anything that a test is made of or reads has it run again").
- **The faults that pass**: `go.mod` and `go.sum` left out of the key (`scripts/suite/run.go:127`), and the executable bit of a file left out of what it is (`scripts/suite/testkey/inputs.go:141`). All of `scripts/suite`'s tests pass with either.
- **Smallest fix**: two rows in `TestReuse`'s table: a comment added to `go.mod`, and `scripts/ask.sh` without its bit.

### 6. `TestEveryServedOperationIsCompared` holds what an entity says it compares

- **Where**: `internal/github/agreement/coverage_test.go:88`; `ops` is a field of the entity (`runner.go:177`). A write is held by what was sent (`everyWriteSent`, `main_test.go:29`); a read is not.
- **Counted**: over the base world in the twelve shards, the entities name 109 operations and 109 were sent. It is true today.
- **The fault that passes**: an entity that keeps an operation in `ops` and no longer asks it.
- **Smallest fix**: note each GET's `rest.OperationID` where `noteWrite` notes writes (`writes.go:27`), and have each shard's after-run check compare it with the `ops` of its entities.

### 7. `prtest.Twin.Replay` doesn't know whether its callback ran

- **Where**: `internal/projection/prproj/prtest/prtest.go:131`. This is the shape of what card 347 found, and nothing holds it: `after` is called from a watcher domain, and a twin made without one compares nothing and passes.
- **Counted**: 162 replays with a callback in `prproj` and `shards/worlds`, each called once for every event (`TestTwoLayersAgree` 195 of 195, with 171 verdicts compared, 22 of them distinct).
- **Smallest fix**: count the calls in `Replay` and fail if they aren't `len(events)`: three lines.
- **Beside it**: `checkLayers` returns without a word when there is no pull request (`layers_test.go:79`): 12 of its 30 calls in `TestRulesetLayersAgree`, where it compares two verdicts in all, one of them empty. Those tests promise layers, which they do compare.

### 8. `TestEventsFeedOfALoadedLog` compares one event's ID and time

- **Where**: `internal/server/events_feed_workflow_test.go:339` ("the events of its last 30 days, as they were").
- **The fault that passes**: a loaded twin whose item differs in actor, repository, `public` or payload. One `WatchEvent` is read, and its ID and `created_at` compared.
- **How much it matters**: little today, as an item is rendered in the tick on both sides.
- **Smallest fix**: compare the two feeds' JSON, in a world with a comment and a push.

### 9. `TestChildren` finds a process by one spelling of an import

- **Where**: `rules_test.go:94`: the line `"os/exec"` alone in an import block.
- **The fault that passes**: a package that imports it under a name, or starts a process with `os.StartProcess`. Neither exists today.
- **Smallest fix**: read the imports with `go/parser`, as `errors_test.go` reads declarations.

### 10. `TestPermissionsAgreeWithOrgdomain` has fixed lists

- **Where**: `internal/projection/orgproj/orgproj_test.go:426`; `docs/projection.md` says it checks "every actor against every repository after every event".
- **Counted**: 5 of the story's 8 repositories (not `acme/bobs`, `acme/scratch`, `bob/kit`) and 6 of its 9 actors.
- **No hole**: `checkPermissions` (`:824`), run after every step of `TestIncrementalAndRebuildAgree`, reads both lists from the projection. The doc names the weaker of the two.
- **Smallest fix**: the doc, or the two lists read as `checkPermissions` reads them.

## Broken, and caught

Each fault failed the test named.

- `TestTwoLayersAgree`: the strictest approvals of two layers taken as the least; the same of `dismiss_stale`.
- `TestWhatIsKeptIsWhatIsThere`: what is kept in memory not dropped when a tick is rolled back.
- `TestUpdatedAtFollowsTheDoc`, `TestBaseWorldAgreesWithItsOracles/updated_at`: `issue_labeled` bumping nothing; `review_thread_resolved` bumping.
- `TestPermissionsAgreeWithOrgdomain`: team grants ignored by the projection.
- `TestNarrowSystemsMissNothing` and the two beside it: 20 cells, among them `commits_pushed`, `pr_opened`, `pr_edited`, `review_submitted`, `status_posted`, both check run types, the protection rules' three and two of the rulesets' for `gate`; `repo_created`, `repo_forked`, `commits_pushed`, `ref_created`, `ref_updated`, `commit_created` and `file_committed` for `size`.
- Other tests of `prproj`, on cells that one missed: `TestMergeStateFromConversations`, `TestMergeStateConversationsUnderLag`, `TestMergeStateFromChecks`, `TestMergeStateLockSignaturesLinear`, `TestRulesetsSignAPullAlike`, `TestRulesetsCheckAPullAlike`, `TestRulesetsHoldAPullAlike`, `TestExemptReadsAPullAlone`, `TestEffectiveRules`, `TestDeletedRunUnreports`, `TestTokenCheckGate`, `TestNewestRunGate`, `TestRerunGate`, `TestPendingGate`, `TestWorkflowRunStates`, `TestRerunsAgree`.
- `TestConsumerMergesOnceChecksPass`, `TestConsumerGatesMergeOnChecks` (`internal/server`): `pr_merged` and `file_committed` with no gate.
- `TestRulesBesideAHand`: jobs told together ranked the other way; a start at the second it is due not the rule's; a start a second late.
- `TestMatches`, `TestRulesRunAPlan`: a rule's labels matched by case. The run by hand has no label that differs by case, and passed.
- `TestQueueIsFull`: the hundred that may wait in a group, off by one. The two models never fill a group, and passed.
- `TestAgainstTheModel` (Buildkite's jobs): a `soft_fail` that takes an exit of 0.
- `TestASavedLogLoads` (`internal/twin`): the `may_drop` mark not written.
- `TestALoadedRedelivery` and the webhook tests of `internal/server`: a call withheld as a log loads.
- `TestEventsFeeds`: a public feed with an event from when its repository was private.
- `TestIssueReadsGraphQL`: `viewerDidAuthor` true for everyone; `includesCreatedEdit` turned over.
- `TestReuse`, `TestShortThenLong` (`scripts/suite`): the environment out of the key; `-short` out of it.

Counted alive, and not broken: `TestTeamReviewsAgree` (9 of 9 expectations met); the rebuild stories of Buildkite's twin (46 of 47 event types, all but `webhook_delivery_attempted`) and npm's (19 of 19); `internal/gitmodel`, where no test skips in the dev shell.

## Faults no test run here catches

Each passed every test of the packages named. The agreement suite, the fidelity replay and `cmd/*` were not run on them; the first can't see a rule both APIs read from the projection.

1. **A commit on a pull request's head through the API leaves the old head's gate.** `branch_committed` with `no gate` passes all of `prproj`, `shards/worlds`, `internal/github/rest` and `internal/server`; `file_deleted` the same, with only the gate, check, merge, branch and contents tests of the last two run. Both were shown to be faults by a story (finding 1).
2. **A pull request from a fork doesn't count in its base's `size`.** `pr_opened` with `no size` passes all of the same four.
3. **A public feed shows a repository's events to whoever can still read it once it is private** (finding 3).
4. **Twelve more cells pass the same packages (of `rest` and `server`, all but `pr_merged | size` only by the tests their column can touch), and were not shown to be faults**: `head_ref_deleted`, `fork_synced` and `merge_group_merged` for `gate`; `repo_generated`, `pr_reopened`, `pr_merged`, `branches_merged`, `fork_synced`, `commit_reverted`, `file_deleted`, `branch_committed` and `merge_group_merged` for `size`. `pr_merged | size` changed nothing in a fork's merge, so some of these are a yes that costs time and no answer. Each is either that or a fourth fault.

## Not looked at

- The `rules` column of the table, and the narrow scopes of `scope.go` themselves (only which types run them).
- What the mutation gate covers: the agreement cells, the canary, the cross-check.
- The fidelity replay and its declarations, the contract runner's own run, `cmd/*` and the gh, bk and npm clients.
- `TestRandomWritesAreAnswered` (Buildkite) and `TestRandomChangesAreKeptRight` (npm) were read and not broken; both count what they met.
