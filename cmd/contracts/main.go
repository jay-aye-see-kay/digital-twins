// Command contracts runs registered offline workflow examples, not an API coverage survey.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
)

type contract struct {
	name, test, source, limitations string
}

// location defaults to server tests; a package-qualified test uses dir:TestName.
func (c contract) location() (dir, test string) {
	if dir, test, ok := strings.Cut(c.test, ":"); ok {
		return dir, test
	}
	return "internal/server", c.test
}

// Each entry is an independently required example. Subtests are registered by
// name so deleting or skipping one cannot silently improve the report.
func registry() []contract { //nolint:funlen // a list, one line each
	const pagination = "https://docs.github.com/en/graphql/guides/using-pagination-in-the-graphql-api"
	return append([]contract{
		{"Ingestion as a user", "TestReadOnlyIngestionWorkflow/user", pagination, "Offline seeded world; pagination under change is believed, not captured."},
		{"Ingestion as an installation", "TestReadOnlyIngestionWorkflow/installation", pagination, "Offline seeded world; pagination under change is believed, not captured."},
		{"Open a pull request", "TestConsumerOpensPullRequest", "https://docs.github.com/en/rest/pulls/pulls#create-a-pull-request", "Same-repository branch, read back through REST and GraphQL; not issue conversion or App writes."},
		{"Pull request lifecycle", "TestConsumerPullRequestLifecycle", "https://docs.github.com/en/rest/pulls/pulls#update-a-pull-request", "One authorized actor and PR; REST/GraphQL agreement is not independent live evidence."},
		{"App reader startup", "TestAppReaderStartup", "https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app", "Installation discovery, scoped repository and file reads; no token renewal."},
		{"Rerequest a review", "TestConsumerRerequestsReview", "https://docs.github.com/en/rest/pulls/review-requests", "A user who reviewed and isn't asked; not teams, a non-writer or a user already asked."},
		{"Find pull requests by commit status", "TestConsumerSearchesPullRequestsByStatus", "https://docs.github.com/en/search-github/searching-on-github/searching-issues-and-pull-requests#search-by-commit-status", "Both APIs follow the rollup across status reports, check run retries and a head move. Rollup-based matching and timing are believed, not captured."},
		{"Read a pull request's check rollup", "TestConsumerReadsRollup", "https://docs.github.com/en/graphql/reference/objects#statuscheckrollup", "REST reports from a user and one App, read on the pull request and its head commit; state, counts and superseded attempts are believed, no capture. No required checks or Actions."},
		{"Use gh to check a pull request and find requested reviews", "cmd/github-twin:TestConsumerRunsGhPrChecks", "https://cli.github.com/manual/gh_pr_checks", "Pinned gh required. Direct review request, ordinary App check run and commit statuses on #3; an App-bound required Actions job on #11. No merge gate. Populated output is an offline contract, not captured."},
		{"Gate on a commit's statuses", "TestConsumerGatesOnCommitStatus", "https://docs.github.com/en/rest/commits/statuses", "Statuses posted by a writer on two contexts, read as REST's combined state and newest-first history and GraphQL's Commit.status; believed, no capture; not an App's token, required contexts or check runs."},
		{"Gate a pull request merge on required checks", "TestConsumerGatesMergeOnChecks", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-status-checks-before-merging", "A writer polls REST on the current head; required status and App check failures and pending reports refuse merges over both APIs. Missing checks, optional failure and strict freshness are exercised; believed, not captured (C7). Not auto-merge, a merge queue or admin bypass."},
		{"Read a wildcard protection rule", "TestConsumerReadsAWildcardRule", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/managing-a-branch-protection-rule", "One seeded rule on release/*, made before the branch: which branches it protects and the review it holds a merge for, over both APIs. Believed, not captured. Not writing the rule over an API, or its other settings."},
		{"Protect a branch over REST", "TestConsumerProtectsABranch", "https://docs.github.com/en/rest/branches/branch-protection#update-branch-protection", "An admin's PUT of one approval and one check on main, held against a writer's merge until both pass, then DELETE and a 404. The PUT and DELETE of a review rule are captured; the check, the refusals' order and the 404's words are believed. Not a private repository, an App's token, or a setting the twin refuses by name (code owners, last push, dismissal restrictions)."},
		{"Seed a ruleset", "TestHarnessSeedsARuleset", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets", "A harness's ruleset without rules, bypass actor included, is taken by the control plane and saved with the log; one with a rule is refused whole, by name, and changes nothing. Believed, not captured. No API reads or writes a ruleset yet, and no rule has an effect (docs/rulesets.md)."},
		{"Audit protection rules over GraphQL", "TestConsumerAuditsProtection", "https://docs.github.com/en/graphql/reference/objects#branchprotectionrule", "An owner pages through a repository's rules by one, with who may bypass each, the branches it protects and the rules it overlaps; two writers read refUpdateRule, and a commit lands or not as viewerCanPush said. Believed, not captured. Not the push list, or the dismissal list, which no rule can have yet, nor an App's token."},
		{"Require an App's own check", "TestConsumerRequiresItsOwnCheck", "https://docs.github.com/en/rest/branches/branch-protection#add-status-check-contexts", "An admin adds a check one App reports to a protected branch's contexts, which pins it to that App; another App's check of the name doesn't unblock the merge, and the first App's does. One required before any run takes any App's. Believed, not captured. Not a name two Apps report, one last run over 7 days ago or one only a bot's status has, which are refused by name."},
		{"Include admins in a branch's rule", "TestConsumerCannotBypassWithAdminsIncluded", "https://docs.github.com/en/rest/branches/branch-protection#set-admin-branch-protection", "An owner merges past a missing approval, turns enforce_admins on and is refused with a writer's 405; a user and a team's member on another branch's bypass_pull_request_allowances merge without approval. The admin's merge and the 405 are captured; the rest is believed. Not an App on the list (TestWhoMergesPastARule has one), a direct push, or a bypasser under enforce_admins, refused by name."},
		{"Keep a bot account off a protected branch", "TestConsumerIsKeptOffMain", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches", "A bot account with write is refused a contents write to main, createCommitOnBranch, a ref update over both APIs and the deletion of a protected branch, then lands the same change through an approved pull request. REST's statuses and words are captured; GraphQL's answers are believed. Not git push, an App's installation token (its contents and ref writes are unsupported), or deleting the default branch, refused by name."},
		{"Read an App's check runs", "TestConsumerReadsAppCheckRuns", "https://docs.github.com/en/rest/checks/runs", "Two runs on a PR head, their status transitions, appended annotations, ref filters and a user's refused write; believed, no capture."},
		{"Upsert an App check run", "TestConsumerUpsertsAppCheckRun", "https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference", "Sequential client-side lookup, create, update and no-op on one head; a new head leaves the old run intact. Not concurrent writers; no capture."},
		{"See a check suite on push", "TestConsumerSeesSuiteOnPush", "https://docs.github.com/en/rest/checks/suites", "A contents push to a same-repository PR head, CI conclusions, suite rerequest and disabling automatic suites for the next push; believed, no capture. Not Actions or webhook delivery."},
		{"Report checks over GraphQL", "TestConsumerReportsChecksOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#createcheckrun", "An App's createCheckRun and updateCheckRun on a PR head, read over REST by ref, name and App, its annotations and suite, and gh's rollup; a user's refused create and a user's rerequestCheckSuite. Believed, no capture; not createCheckSuite or preferences (unit tests), requested actions or Actions."},
		{"See GitHub Actions' checks over REST", "TestConsumerSeesActionsChecks/rest", "https://docs.github.com/en/rest/checks/runs", actionsLimits},
		{"See GitHub Actions' checks as gh pr view", "TestConsumerSeesActionsChecks/gh-pr-view", "https://docs.github.com/en/graphql/reference/objects#workflowrun", actionsLimits},
		{"See GitHub Actions' checks as gh pr checks", "TestConsumerSeesActionsChecks/gh-pr-checks", "https://docs.github.com/en/graphql/reference/objects#workflowrun", actionsLimits},
		{"Find a commit's pull requests", "TestConsumerFindsPullRequestsOfCommits", "https://docs.github.com/en/rest/commits/commits#list-pull-requests-associated-with-a-commit", "Default-branch history after merge, squash and rebase, and an open head; believed, no capture; not forks."},
		{"Push an image to the container registry", "internal/github/registry/container:TestGoContainerRegistryPushes", "https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry#pushing-container-images", "go-containerregistry pushes a multi-platform index and an image to a new package as an organisation's member, mounts its layers into another, and pulls the same bytes, from a reloaded world too. Not docker itself; believed, no capture."},
		{"Request and remove reviewers", "TestConsumerRequestsAndRemovesReviewers", "https://docs.github.com/en/rest/pulls/review-requests", "Seeded reviewers and authorized requester; not all refusal cases."},
		{"Threads, comments and viewed files over GraphQL", "TestConsumerTendsThreadsOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#resolvereviewthread", "Edit a comment, delete a reply, resolve and unresolve, mark and unmark a file viewed; not resolution reasons, an admin's edit, deleting a thread's first comment while it has replies, or archiving."},
		{"Review over GraphQL", "TestConsumerReviewsOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#addpullrequestreview", "Pending review with a thread, a second thread added to it, submit, reply, edit and dismiss read back over REST; not editing or deleting a pending comment."},
		{"Pull request lifecycle over GraphQL", "TestConsumerPullRequestLifecycleOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#createpullrequest", "Same-repository head; create, ask, edit with a label, close, reopen and rerequest read back over REST; not forks, teams or replacing reviewers."},
		{"Retarget a stacked pull request", "TestConsumerRetargetsStackedPullRequest", "https://docs.github.com/en/rest/pulls/pulls#update-a-pull-request", "An open same-repository pull request without approvals moved between bases over GraphQL and REST; believed, not captured; an approval under a stale-approval rule refuses the change."},
		{"Toggle draft status", "TestConsumerTogglesDraft", "https://docs.github.com/en/graphql/reference/mutations#convertpullrequesttodraft", "Open pull request; GraphQL transitions read back through both APIs."},
		{"Discard a pending review", "TestConsumerDiscardsPendingReview", "https://docs.github.com/en/rest/pulls/reviews#delete-a-pending-review-for-a-pull-request", "Author deletes a draft and its comments; not deletion of a submitted review."},
		{"Dismiss an approval", "TestConsumerDismissesApproval", "https://docs.github.com/en/rest/pulls/reviews#dismiss-a-review-for-a-pull-request", "Authorized dismissal and its effect on the review decision; not all branch policies."},
		{"Submit a pending review", "TestConsumerSubmitsPendingReview", "https://docs.github.com/en/rest/pulls/reviews#submit-a-review-for-a-pull-request", "Author-only pending review becomes visible with stable IDs; no intervening push."},
		{"Submit a review", "TestConsumerCreatesReview", "https://docs.github.com/en/rest/pulls/reviews#create-a-review-for-a-pull-request", "Current diff and individual reviewer; not team request clearing or pending review submission."},
		{"Post a review comment", "TestConsumerPostsReviewComment", createReviewComment, "Current diff (legacy positions: TestConsumerCommentsByPosition; an earlier commit: TestConsumerReviewsAnEarlierCommit)."},
		{"Comment by diff position and across the sides", "TestConsumerCommentsByPosition", createReviewComment, "One-hunk diff of the head, read back over GraphQL; placing by position and ranges across the sides are believed, not captured; not a later hunk's header or a renamed file."},
		{"Comment on an earlier commit of the pull request", "TestConsumerReviewsAnEarlierCommit", createReviewComment, "A commit_id read before a push: a line the push kept follows to the head, a changed one is outdated, read back over GraphQL; believed, not captured (card 134b). A commit not in the pull request is refused (501, believed 422); a reply or a pending review's submission on an earlier commit isn't modelled."},
		{"Reply to a review comment", "TestConsumerRepliesToReviewComment", "https://docs.github.com/en/rest/pulls/comments#create-a-reply-for-a-review-comment", "Reply to a published root comment, not another reply."},
		{"Edit and delete review comments", "TestConsumerEditsAndDeletesReviewComments", "https://docs.github.com/en/rest/pulls/comments#update-a-review-comment-for-a-pull-request", "Authors edit a comment and a submitted review and delete a reply; not an admin's edit, a pending review's comments, or a thread's first comment while it has replies."},
		{"Merge, update and revert over GraphQL", "TestConsumerMergesOverGraphQL", "https://docs.github.com/en/graphql/reference/mutations#mergepullrequest", "Squash at the head after the review rule, a merge update of a second branch, a revert opened as a pull request; not conflicts, rebase updates or auto-merge."},
		{"Merge automatically once the rule allows it", "TestConsumerAutoMerges", "https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/automatically-merging-a-pull-request", "Enabled over GraphQL with a squash, merged by whoever enabled it once an approval and a status arrive, read over both APIs and git; a push from a fork without write disables another; the saved log loads to the same world. Believed, from public pages; not by an App, nor under a merge queue."},
		{"Merge a pull request", "TestConsumerMergesPullRequest", "https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request", "Merge commit at the head SHA after the review rule; not squash or rebase, async merges, a non-writer or a closed or draft pull request."},
		{"Follow a squash-only policy", "TestConsumerFollowsSquashOnlyPolicy", "https://docs.github.com/en/rest/repos/repos#update-a-repository", "Merge methods and squash text set over REST, read and obeyed over both APIs; the 405's words and the text are believed, not captured; not rebase."},
		{"Merge, deleting the head branch", "TestConsumerMergesDeletingHeadBranch", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-the-automatic-deletion-of-branches", "A same-repository head nothing else uses, deleted by the merger after a REST merge, read over both APIs; believed, not captured; not a head another open pull request shares."},
		{"Merge the base of a stacked pull request", "TestConsumerMergesStackedPullRequestBase", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/configuring-pull-request-merges/managing-the-automatic-deletion-of-branches", "The bottom of a two-pull-request stack merged over GraphQL, its head deleted and the top retargeted onto main, read over both APIs; the event's actor, time and bump are believed, not captured; not a retarget that fails (refused by name) or a head another open pull request shares."},
		{"Rename the default branch", "TestConsumerRenamesDefaultBranch", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-branches-in-your-repository/renaming-a-branch", "The default branch renamed by an admin and an open pull request's head by a writer, read over both APIs: the default branch, the pull request's base and head and its BaseRefChangedEvent; the event, its actor and the bump are believed, not captured; not a fork's head or a writer renaming the default branch (refused by name)."},
		{"Choose a merge method", "TestConsumerChoosesMergeMethod", "https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request", "REST's rebaseable and GraphQL's canBeRebased agreeing on a two-author pull request, squashed with a Co-authored-by trailer for the other author, read over both APIs; the test rebase and the trailer format are believed, rebaseable for clean and conflicting pull requests captured; not a rebase GitHub refuses for another reason."},
		{"Check out a pull request's test merge", "TestConsumerChecksOutTestMerge", "https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request", "A clean pull request's refs/pull/N/merge fetched and checked out with git, agreeing with merge_commit_sha and potentialMergeCommit, gone after a close; the ref's lifetime is believed, not captured, and the SHA is the twin's own; not a fork's pull request or SSH."},
		{"Update a pull request branch", "TestConsumerUpdatesPullRequestBranch", "https://docs.github.com/en/rest/pulls/pulls#update-a-pull-request-branch", "Base merged into a same-repository head at once; not a fork's head, conflicts, a non-writer or a closed pull request."},
		{"Merge a pull request asynchronously", "TestConsumerMergesPullRequestAsync", "https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request-asynchronously", "Merged in the request's tick, so the result reads merged at once; not a merge queue, failed results or a draft."},
		{"Pull request timeline sync", "TestConsumerSyncsPullRequestTimeline", "https://docs.github.com/en/graphql/reference/objects#pullrequest", "A pull request without review threads, read with itemTypes and cursors and over REST by Link header, resumed after a review; item placement is believed, not captured."},
		{"Threaded pull request timeline sync", "TestConsumerSyncsThreadedPullRequestTimeline", "https://docs.github.com/en/rest/issues/timeline", "Reviews, review threads (line-commented) and a stale approval's dismissal, read with itemTypes and cursors and over REST by Link header, resumed after a review and a push; placement is believed, not captured."},
		{"Review thread sync (100)", "TestReviewThreadIngestionWorkflow/pull-1-100-items", pagination, "Seeded threads and replies, no concurrent changes."},
		{"Review thread sync (101)", "TestReviewThreadIngestionWorkflow/pull-2-101-items", pagination, "Independent thread and reply cursors in a static world."},
		{"Pull request sync", "TestConsumerPullRequestSync", pagination, "Seeded 100/101 page boundary and selected nested review fields only."},
		{"Local downloads using request origin", "TestLocalDownloads/request-origin", "https://docs.github.com/en/rest/repos/contents#download-a-repository-archive-zip", "Local redirect routing is a twin guarantee, not a claim about GitHub's redirect host."},
		{"Local downloads using configured origin", "TestLocalDownloads/api-url", "https://docs.github.com/en/rest/repos/contents#download-a-repository-archive-zip", "Local redirect routing is a twin guarantee, not a claim about GitHub's redirect host."},
		{"App webhook configuration", "TestAppWebhookConfiguration", "https://docs.github.com/en/rest/apps/webhooks#update-a-webhook-configuration-for-an-app", "An App with its JWT reads its webhook, changes its URL and secret and reads them back in both versions; a token, a user and another App are refused. Believed, no capture: GitHub documents only the 200."},
	}, slices.Concat(webhookDeliveries(), resolvedConversations(), reviewGate(), protectedPushes(), reviewerApp(), wildcardRules(), restrictedBranches(), codeOwners(), strictReviews(), packageReads())...)
}

// webhookDeliveries are an App's webhook as it is called (docs/webhooks.md).
func webhookDeliveries() []contract {
	return []contract{
		{"App called back by its webhook", "TestAppCalledBack", "https://docs.github.com/en/webhooks/using-webhooks/handling-webhook-deliveries", "An App checks each delivery's signature, and inside its handler makes an installation token and reads with it; a replay calls nobody. Believed, no capture. `installation` events only, on a step clock, through the control plane's deliver."},
		{"Webhook deliveries that cause more", "TestDeliveriesCauseDeliveries", "https://docs.github.com/en/webhooks/webhook-events-and-payloads#installation_repositories", "What a handler causes is delivered next, by the same deliver, and an App that never ends is stopped. Believed, no capture. `installation` events only, on a step clock, through the control plane's deliver."},
		{"Webhook to an App that answers 500 or a redirect", "TestDeliveriesThatFail/answers", "https://docs.github.com/en/webhooks/using-webhooks/handling-failed-webhook-deliveries", "One attempt each, never retried or redirected; the redirect's status is not known (W4). Believed, no capture. `installation` events only, on a step clock, through the control plane's deliver."},
		{"Webhook to an App that is down", "TestDeliveriesThatFail/refused", "https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/troubleshooting-webhooks", "The status is that page's; the 502 is only the schema's example. Believed, no capture. `installation` events only, on a step clock, through the control plane's deliver."},
		{"Webhook to a target that isn't allowed", "TestDeliveriesThatFail/blocked", "https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/troubleshooting-webhooks", "A twin guarantee, not GitHub's: loopback only unless the harness allows more, and nothing recorded."},
		{"Webhook to an App that hangs", "TestAHungDelivery", "https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks", "The harness gives up and the delivery is owed again; GitHub's 10 second timeout is not simulated here. Believed, no capture. `installation` events only, on a step clock, through the control plane's deliver."},
		{"App told of a pull request's life", "TestPullRequestWebhooks", pullRequestDeliveries, "Opened, pushed to by git, REST and GraphQL, edited, reviewers asked, labelled, closed, reopened and merged: each delivery's pull request is what the installation's token reads then. Believed, no capture. On a step clock, through the control plane's deliver; an automatic retarget, assignees, milestones and locks are withheld."},
		{"App answers a review it is told of", "TestAppAnswersAReview", "https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request_review_comment", "A person asks for changes with two inline comments; the App, inside its handler, replies to each and comments, over REST and then GraphQL, and hears of its own as its bot; a thread is resolved. Exact deliveries, in the twin's order. Believed, no capture. On a step clock, through the control plane's deliver."},
		{"App told of a conversation", "TestConversationWebhooks", "https://docs.github.com/en/webhooks/webhook-events-and-payloads#issue_comment", "Reviews submitted, edited and dismissed, inline and conversation comments made, edited and deleted, threads resolved and reopened, on a pull request and an issue: each delivery's objects are what the installation's token reads then, but for a review's state and empty body (W29). Believed, no capture. Pins, and an approval dismissed by a push, are withheld."},
		{"App told of a head's checks", "TestCheckWebhooks", "https://docs.github.com/en/webhooks/webhook-events-and-payloads#check_run", "A push's suite, a run started, completed, rerequested and its button pressed, another App's run, and an App that only reads checks: each run and suite is what the installation's token reads then, but for the run's whole suite, an absent external_id (W37) and a rerequest, told of the moment before (W34). Believed, no capture. The button is pressed through /_twin/events."},
		{"App checks each head it is told of", "TestAppChecksAHead", "https://docs.github.com/en/apps/creating-github-apps/writing-code-for-a-github-app/building-ci-checks-with-a-github-app", "GitHub's tutorial, driven by the webhook alone: a run made for each suite asked for, started and completed as it is created, and run again on a rerequest and on its button. Believed, no capture. The tutorial's fix, a push by the App, isn't modelled."},
		{"App beside a twin on a wall clock", "cmd/github-twin:TestConsumerReviewsOnAWallClock", "https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks#respond-within-10-seconds", "The real command calls an App by itself; the App answers 202 and reviews a pushed head in the background, and the test waits for its check run, then for quiet, over the control plane's wait. Believed, no capture. How soon and in what order GitHub sends is not known (W11)."},
		{"Webhook to an App that never answers, on a wall clock", "TestWebhookTimesOut", "https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks#respond-within-10-seconds", "Hung up on after GitHub's 10 seconds, which the test passes at once, and the next is sent. The status_code GitHub shows is not known (W3). Believed, no capture. `installation` events only."},
		{"App that was down redelivers what it missed", "TestAppRedeliversWhatItMissed", "https://docs.github.com/en/webhooks/using-webhooks/automatically-redelivering-failed-deliveries-for-a-github-app-webhook", "GitHub's example script, in Go: three deliveries refused, listed by pages, grouped by GUID and asked for again, one of them twice, until each has an OK and a run asks for nothing. Believed, no capture: the cursor (W38), and the response of a delivery nobody answered (W40). On a step clock, through the control plane's deliver. Not an App that timed out, redirected or hung up, which the list refuses by name."},
		{"App told of auto-merge", "TestAutoMergeWebhooks", pullRequestDeliveries, "Enabled, disabled by someone, and the merge it makes; the disabled `reason` is inferred, and a disabling GitHub does itself is withheld by name. Payloads checked against GitHub's schemas."},
		{"App told of pushes and statuses", "TestPushWebhooks", "https://docs.github.com/en/webhooks/webhook-events-and-payloads#push", "Commits, a force push, branches, a lightweight tag and deletions by git push, a contents write, a GraphQL commit, the refs API and a merge, then a status by the App and one by a person: exact deliveries, in the twin's order. Each push's commits and files are what REST's compare and a clone have. Believed, no capture: the shapes REST doesn't have are the published samples' (W57). On a step clock, through the control plane's deliver. An annotated tag (W52), a renamed branch (W54) and a branch made from another branch's commits (W51) are withheld."},
		{"App that survives a duplicate and a reversed pair", "TestAppSurvivesDisorder", "https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks", "One synchronize delivered twice, and the next two the wrong way round, by fault rules: the App handles each GUID once, reads the head from the API, and leaves one check run on each head it found and none on the stale one. Believed, no capture: GitHub documents late and disordered deliveries, not one sent twice unasked. On a step clock, through the control plane's deliver."},
		{"App told of a branch's protection", "TestProtectionRuleWebhooks", "https://docs.github.com/en/webhooks/webhook-events-and-payloads#branch_protection_rule", "An owner protects main over REST, includes admins, changes an approval count and a check, replaces the rule and removes it; then a wildcard rule from the control plane, as no API writes one yet: each delivery's rule is what the installation's token reads then over REST and GraphQL, and its changes the old values. Believed, no capture: changes has only the settings GitHub's schema names (W61), and the levels (W64) and fields no API sets (W65) are partly the published samples'. On a step clock, through the control plane's deliver."},
	}
}

// resolvedConversations are a branch rule that requires conversations resolved
// (docs/domain-branch-protection.md#what-a-rule-does-to-a-merge).
func resolvedConversations() []contract {
	const source = "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-conversation-resolution-before-merging"
	return []contract{
		{"Resolve conversations to merge", "TestConsumerResolvesToMerge", source, "An admin's PUT of one approval and required_conversation_resolution on main; an approved pull request is BLOCKED and its merge refused over both APIs while either of two threads is unresolved, and merges once both are resolved over GraphQL. Believed, not captured, and the refusal's words are a guess. Not a minimized comment."},
		{"Hold a merge with an App's thread", "TestConsumerAppHoldsMerge", source, "An App's inline comment alone holds a person's merge under required_conversation_resolution, also once a push outdates it, until the App resolves it. Believed, not captured: whether an outdated thread counts isn't documented (B10). A person merges, not the App."},
	}
}

// protectedPushes are git pushes a branch's rule refuses
// (docs/domain-branch-protection.md#what-a-rule-does-to-a-branch).
func protectedPushes() []contract {
	return []contract{
		{"Push to a protected branch", "TestConsumerPushIsProtected", "https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks", "A person's and an App's real git push to a main that needs a pull request is refused with GH006; the same commit lands by a branch, a pull request, an approval and a merge, and is pulled. Offline: no capture has a refused push. The GH006 line is documented, the violation's words are captured for the refs API, and the reason beside the ref is a guess."},
	}
}

// wildcardRules are branch rules written by pattern, over GraphQL
// (docs/domain-branch-protection.md#reading-and-writing-rules).
func wildcardRules() []contract {
	return []contract{
		{"Protect release branches over GraphQL", "TestConsumerProtectsReleases", "https://docs.github.com/en/graphql/reference/mutations#createbranchprotectionrule", "An owner makes a rule on release/* with an approval and a check, which holds a release branch made afterwards from its first moment; narrows the pattern, reads the conflict with a rule for one name, and deletes the wildcard. An App with administration:read is told of each. Believed, not captured. Not push restrictions (TestConsumerReleaseBranchesAreRestricted), the settings the twin refuses by name (code owners, last push, dismissers), nor an App that writes the rule."},
	}
}

// restrictedBranches are branches only some may push to or make
// (docs/domain-branch-protection.md#who-gets-past).
func restrictedBranches() []contract {
	return []contract{
		{"Let only a release App cut releases", "TestConsumerReleaseBranchesAreRestricted", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#restrict-who-can-push-to-matching-branches", "One wildcard made over GraphQL restricts pushes and creations to an App, which makes a release branch and adds to it by git push; a writer's push of a new one and of an existing one, contents commit and merge are refused. The owner then gives a release its own rule and edits its users over REST, lets a second person in over GraphQL, and each push follows. Believed, not captured: the violation's words are a third party's. A creation refused over REST or GraphQL is refused by name; so is naming someone without write. Not an admin, whom a restriction never holds (TestDoorsUnderARestriction), or a team's lists."},
	}
}

// reviewGate is the App writers' example (docs/app-writers.md#a-review-gate):
// the workflow's steps in order, then what it is refused.
func reviewGate() []contract {
	const (
		docs     = "https://docs.github.com/en/"
		believed = " Offline and believed: no recording has an App writing this."
		refused  = " Refused, appending nothing."
	)
	return []contract{
		{"Review gate: read the pull request", "TestAppReviewGate/reads-the-pull-request", docs + "rest/apps/apps#create-an-installation-access-token-for-an-app", "A JWT exchanged for an installation token; the pull request, its files and its diff. Then the owner protects main over REST (one approval that a push dismisses, the check pinned to its App, conversations resolved) and reads it back; GraphQL doesn't show the conversations setting yet. No capture has such a rule." + believed},
		{"Review gate: start a check run", "TestAppReviewGate/starts-a-check", docs + "rest/checks/runs#create-a-check-run", "In progress on the head, with checks:write." + believed},
		{"Review gate: keep one marker comment", "TestAppReviewGate/posts-one-marker", docs + "rest/issues/comments#create-an-issue-comment", "Found by author and body, then edited: GitHub has no upsert. One writer, no races." + believed},
		{"Review gate: review with an inline comment", "TestAppReviewGate/reviews-with-a-comment", docs + "rest/pulls/reviews#create-a-review-for-a-pull-request", "A COMMENT review with pull_requests:write; it decides nothing." + believed},
		{"Review gate: approve and complete the check", "TestAppReviewGate/approves-and-completes-the-check", docs + "repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-pull-request-reviews-before-merging", "An approval counts by its installation's contents:write: GitHub's docs don't mention Apps, so this is inferred. The rule holds a person's merge and an App's alike, for the approval, then two open threads, then the check: that order and the threads' words are guesses. A person resolves the threads." + believed},
		{"Review gate: return after a push", "TestAppReviewGate/sees-a-push", docs + "repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-pull-request-reviews-before-merging", "A real git push after the tokens expire: the check stays on the old commit, the thread is outdated, and a stale-approval rule dismisses both approvals. The twin dismisses on any push, GitHub's docs say on one that changes the diff." + believed},
		{"Review gate: block the new head", "TestAppReviewGate/blocks-the-new-head", docs + "repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-conversation-resolution-before-merging", "An App's thread alone holds the merge, approved and with its check green; then its check fails too. A person dismisses the App's approval: an App with contents:write may too, unless the rule names who." + believed},
		{"Review gate: follow a new base", "TestAppReviewGate/sees-a-new-base", docs + "pull-requests/collaborating-with-pull-requests/proposing-changes-to-your-work-with-pull-requests/changing-the-base-branch-of-a-pull-request", "A person changes the base while no approval stands: the head, checks and threads stay, the diff changes." + believed},
		{"Review gate: resolve, approve and merge", "TestAppReviewGate/resolves-and-approves", docs + "graphql/reference/mutations#resolvereviewthread", "An App resolves only a thread it started, with contents:write (inferred, GraphQL only). The approval, the thread and the failed check each hold the merge until settled; then the App with contents:write merges, over REST, and the one without is refused." + believed},
		{"Review gate: read the same to everyone", "TestAppReviewGate/reads-the-same-to-everyone", docs + "rest/pulls/pulls#get-a-pull-request", "Both REST versions and GraphQL, to two Apps and a member, and after a replay; an outsider gets a 404. Agreement is not independent evidence." + believed},
		{"Review gate, refused: a new base under a standing approval", "TestAppReviewGateRefusals/a-new-base-under-a-standing-approval", docs + "pull-requests/collaborating-with-pull-requests/proposing-changes-to-your-work-with-pull-requests/changing-the-base-branch-of-a-pull-request", "A person's change, where a rule dismisses stale approvals." + refused},
		{"Review gate, refused: a new base by an App", "TestAppReviewGateRefusals/a-new-base-by-an-app", docs + "rest/pulls/pulls#update-a-pull-request", "GitHub documents it for pull_requests:write; not modelled." + refused},
		{"Review gate, refused: auto-merge by an App", "TestAppReviewGateRefusals/auto-merge-by-an-app", docs + "graphql/reference/mutations#enablepullrequestautomerge", "Not modelled." + refused},
		{"Review gate, refused: a request for changes without contents:write", "TestAppReviewGateRefusals/a-request-for-changes-without-contents", docs + "rest/pulls/reviews#create-a-review-for-a-pull-request", "Whether it would block a merge is unknown." + refused},
		{"Review gate, refused: a dismissal without contents:write", "TestAppReviewGateRefusals/a-dismissal-without-contents", docs + "rest/pulls/reviews#dismiss-a-review-for-a-pull-request", "Whether GitHub allows it is unknown." + refused},
		{"Review gate, refused: a dismissal the rule doesn't let it make", "TestAppReviewGateRefusals/a-dismissal-the-rule-doesnt-let", docs + "rest/pulls/reviews#dismiss-a-review-for-a-pull-request", "Under dismissal_restrictions that don't name the App: GitHub's words aren't documented (B24)." + refused},
		{"Review gate, refused: a resolution without contents:write", "TestAppReviewGateRefusals/a-resolution-without-contents", docs + "graphql/reference/mutations#resolvereviewthread", "GitHub's refusal of the grant, inferred from public reports." + refused},
		{"Review gate, refused: a resolution of another's thread", "TestAppReviewGateRefusals/a-resolution-of-anothers-thread", docs + "graphql/reference/mutations#resolvereviewthread", "Whether GitHub allows it with contents:write is unknown." + refused},
		{"Review gate, refused: another App's check run", "TestAppReviewGateRefusals/anothers-check-run", docs + "rest/checks/runs#update-a-check-run", "The 404 is believed." + refused},
		{"Review gate, refused: the rollup without statuses:read", "TestAppReviewGateRefusals/the-rollup-without-statuses", docs + "graphql/reference/objects#statuscheckrollup", "A read: what GitHub shows with one of the two permissions is unknown." + refused},
		{"Review gate, refused: a merge or an update without contents:write", "TestAppReviewGateRefusals/a-merge-without-contents", docs + "rest/authentication/permissions-required-for-github-apps", "GitHub's refusal of the grant." + refused},
		{"Review gate, refused: the branch's rule without administration", "TestAppReviewGateRefusals/the-rule-without-administration", docs + "rest/branches/branch-protection", "Reading, setting, changing and removing it, over REST and GraphQL. The grant is documented, the refusal's words inferred." + refused},
		{"App merges a pull request", "TestAppMergesPull", docs + "rest/pulls/pulls#merge-a-pull-request", "An App with contents:write updates a branch, approves, reports the required check and merges, over both REST versions and GraphQL, held by the branch's rule until then; its bot is who merged, in both APIs and a clone. One without the grant does neither." + believed + " Not auto-merge, a head in a fork, or a rule an App with administration:write would get past, refused by name."},
	}
}

type event struct {
	Action  string `json:"Action"`
	Test    string `json:"Test"`
	Output  string `json:"Output"`
	Package string `json:"Package"`
}

// actionsLimits are the limits of the GitHub Actions examples.
const actionsLimits = "A harness plays GitHub Actions through /_twin/events on a pull request's new head (one workflow run, a running and a failed job, with steps), read as gh's pinned queries and REST read it; the built-in App, job pages and workflow run fields are believed, no capture. Not re-runs, waiting jobs or the Actions API."

// pullRequestDeliveries is the source of the pull_request webhook examples.
const pullRequestDeliveries = "https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request"

// createReviewComment is the source of the review comment examples.
const createReviewComment = "https://docs.github.com/en/rest/pulls/comments#create-a-review-comment-for-a-pull-request"

const (
	pass = "pass"
	fail = "fail"
)

type result struct {
	status string
}

// evaluate requires a terminal pass for the exact registered name and rejects
// skipped or failed descendants even if a malformed stream reports a pass.
func evaluate(cases []contract, events []event) []result {
	results := make([]result, len(cases))
	for i, c := range cases {
		dir, test := c.location()
		status := "missing"
		for _, e := range events {
			if !strings.HasSuffix(e.Package, "/"+dir) {
				continue
			}
			// A skipped parent prevents its registered children from running.
			if e.Action == "skip" && e.Test != "" && strings.HasPrefix(test, e.Test+"/") && status != fail {
				status = "skipped"
			}
			if e.Test != test && !strings.HasPrefix(e.Test, test+"/") {
				continue
			}
			switch e.Action {
			case fail:
				status = fail
			case "skip":
				if status != fail {
					status = "skipped"
				}
			case pass:
				if e.Test == test && status == "missing" {
					status = pass
				}
			}
		}
		results[i] = result{status: status}
	}
	return results
}

func parse(r io.Reader) ([]event, error) {
	dec := json.NewDecoder(r)
	var events []event
	for {
		var e event
		if err := dec.Decode(&e); err != nil {
			if errors.Is(err, io.EOF) {
				return events, nil
			}
			return events, fmt.Errorf("decode go test JSON: %w", err)
		}
		events = append(events, e)
	}
}

func selection(cases []contract) string {
	parents := map[string]bool{}
	for _, c := range cases {
		_, test := c.location()
		parent, _, _ := strings.Cut(test, "/")
		parents[regexp.QuoteMeta(parent)] = true
	}
	names := make([]string, 0, len(parents))
	for name := range parents {
		names = append(names, name)
	}
	sort.Strings(names)
	return "^(" + strings.Join(names, "|") + ")$"
}

// reviewerApp is examples/reviewer, a whole App driven by its webhook
// (docs/webhooks.md#a-worked-example). Its steps share a world.
func reviewerApp() []contract {
	const (
		best     = "https://docs.github.com/en/webhooks/using-webhooks/best-practices-for-using-webhooks"
		trouble  = "https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/troubleshooting-webhooks"
		payloads = "https://docs.github.com/en/webhooks/webhook-events-and-payloads"
		rules    = "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches"
		believed = " Believed, no capture: no recording has a delivery or an installation token writing. On a step clock, through the control plane's deliver."
	)
	return []contract{
		{"Reviewer App: finds what is open as it starts", "TestReviewerApp/finds-what-is-open", best, "An owner's PUT of a check pinned to the App, an approval, resolved conversations and admins included; a pull request opened before the App ran is reviewed without a delivery." + believed},
		{"Reviewer App: blocks a pull request", "TestReviewerApp/opens-and-is-blocked", payloads + "#pull_request", "A thread on the diff, a failed check and one comment hold a person's merge and the App's own, which a comment asks for. The rule's words are captured for a missing approval alone." + believed},
		{"Reviewer App: lets a fix through", "TestReviewerApp/a-fix-unblocks", payloads + "#pull_request", "A git push is a new head and a new run; the App resolves its thread and approves. What a push that dismisses an approval sends is withheld (W5), here and in each later push." + believed},
		{"Reviewer App: runs again when asked", "TestReviewerApp/runs-again", payloads + "#check_run", "The check rerequested, its button pressed (through /_twin/events, as GitHub has no API for it) and the suite rerequested: a run each, and one approval." + believed},
		{"Reviewer App: a person settles its thread", "TestReviewerApp/a-person-settles-a-thread", payloads + "#pull_request_review_thread", "The pull request's author answers and resolves the App's thread, and the App passes the same head." + believed},
		{"Reviewer App: ignores an old head", "TestReviewerApp/ignores-an-old-head", trouble, "A synchronize a minute late, after the next push's: nothing on the old head, and nothing twice on the new." + believed},
		{"Reviewer App: takes a duplicate once", "TestReviewerApp/takes-a-duplicate-once", best, "A synchronize and a rerequest, each delivered twice with one GUID. That GitHub repeats one unasked isn't documented (W41)." + believed},
		{"Reviewer App: takes a pair reversed", "TestReviewerApp/takes-a-pair-reversed", trouble, "Two pushes told of in the wrong order: the last head alone is reviewed, and the thread that it brings back is reopened." + believed},
		{"Reviewer App: refuses a forgery", "TestReviewerApp/refuses-a-forgery", "https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries", "A delivery's body signed with another secret is a 401 and does nothing. Sent by the test, not the twin."},
		{"Reviewer App: catches up after it was down", "TestReviewerApp/was-down-for-a-push", "https://docs.github.com/en/webhooks/using-webhooks/automatically-redelivering-failed-deliveries-for-a-github-app-webhook", "Refused connections while a fix is pushed and another pull request's check rerequested; the merge stays held. A new App with no memory reviews the head and has the failures redelivered. Not an App that timed out or hung up, whose list the twin refuses by name (W3, W20)." + believed},
		{"Reviewer App: nobody gets past the rule", "TestReviewerApp/nobody-gets-past", rules, "With the check alone missing, an owner's merge under enforce_admins is a 405, and an owner's and a writer's git push to main are refused with GH006. Not a push of the pull request's own head, refused by name (B14)." + believed},
		{"Reviewer App: merges, and hears of it", "TestReviewerApp/merges", payloads + "#push", "Asked by a comment of someone with write, and not of someone who can only read; its bot is the sender of the push and of closed, with merged." + believed},
		{"Reviewer App: read back over both APIs", "TestReviewerApp/reads-the-same-everywhere", "https://docs.github.com/en/rest/pulls/pulls#get-a-pull-request", "The pull request, its comments, reviews and check runs on every head, in both REST versions and GraphQL. Their agreement isn't independent evidence."},
		{"Reviewer App: its run replays", "TestReviewerApp/replays-silently", "https://docs.github.com/en/rest/apps/webhooks", "A twin guarantee: the saved log has the same world, deliveries and faults, and calls nobody."},
		{"Reviewer App: run twice, one log", "TestReviewerApp/the-same-again", "https://docs.github.com/en/rest/apps/webhooks", "A twin guarantee, on a step clock, for an App that works before it answers."},
		{"Reviewer App: needs each of its checks", "TestReviewerAppNeedsItsChecks", best, "Without its signature check, its memory of GUIDs or its look at the head there is, the step about it fails, and none before."},
		{"Reviewer App: finishes what failed", "TestReviewerFinishesWhatFailed", "https://docs.github.com/en/webhooks/using-webhooks/handling-failed-webhook-deliveries", "GitHub's API answers 502 in the middle of a review: the App answers 500, the unfinished check holds the merge, and the redelivery finds the same run finished." + believed},
		{"Reviewer App: looks again at a new base", "TestReviewerLooksAgainAtANewBase", payloads + "#pull_request", "The same head passes against main and is blocked against a branch without its TODO. No rule: a base change that might dismiss an approval is refused by name." + believed},
		{"Reviewer App: a push while it reads", "TestReviewerHeadMoves", best, "The head moves between the App's look at it and its reading of the diff: no verdict on the old head, and the new one is reviewed." + believed},
		{"Reviewer App: beside the twin on a wall clock", "cmd/github-twin:TestReviewerAppOnAWallClock", best + "#respond-within-10-seconds", "The example built and run as a process of its own, answering 202 and working afterwards: blocked, fixed and merged, waited for with the control plane's wait. Believed, no capture. The main path alone."},
	}
}

// codeOwners are the reviews a CODEOWNERS file asks for
// (docs/domain-branch-protection.md#codeowners).
func codeOwners() []contract {
	const about = "https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners"
	return []contract{
		{"Reviews routed by CODEOWNERS", "TestConsumerRoutesReviewsToOwners", about, "An owner mends the file by its codeowners/errors; a pull request asks a user and a team of the files it changes, over both APIs, and a draft none until it is ready. Believed, no capture: the words of an unknown owner's error are from answers people have quoted. A later push asks an owner it brings in."},
		{"Owners asked by a later push", "TestCodeOwnersAskedByAPush", "https://github.com/python/cpython/pull/120971", "A git push by someone else, a new base and a reopening each ask the owners they bring in, by whoever did it, over both APIs, and the App hears of each; an owner who reviewed isn't asked again. Believed, no capture: from the timelines of others' pull requests."},
		{"Owners of a file that moved", "TestOwnersOfAMovedFile", "https://github.com/apache/airflow/pull/60994", "A renamed file asks its old name's owner, a line with an App's bot on it is an error and counts for nothing, and someone who has reviewed isn't asked when a push touches their file, over both APIs. Believed, no capture: from the timelines of others' pull requests."},
		{"App without Members: read on a team's request", "TestAppWithoutMembersReadsATeamsRequest", "https://github.com/pingdotgg/t3code/issues/19549", "GraphQL lists the request and its event with a null reviewer and a FORBIDDEN error for each; REST lists no team, and its events are refused by name (W27). Believed, no capture: from answers people have quoted."},
		{"App told of the code owners asked", "TestCodeOwnerWebhooks", pullRequestDeliveries, "One review_requested for each owner, after opened or ready_for_review; a team the App can't see is withheld. Believed, no capture (W70)."},
		{"Reviewer App: reviews a team's files", "TestReviewerAppReviewsATeamsFiles", "https://docs.github.com/en/rest/pulls/reviews#create-a-review-for-a-pull-request", "CODEOWNERS asks a team; an App's review with an inline comment, its reply and its approval over REST are served, and the team is still asked over both APIs. Believed, no capture. A member's review ends the request, with no event. Believed (P24)."},
		{"A team owns the code", "TestTeamOwnsTheCode", about, "CODEOWNERS asks a team under \"require review from code owners\": a member's approval over REST ends its request and satisfies the rule, the team is asked again, another's comment over GraphQL ends that, and it merges. Believed, no capture (P24)."},
		{"Code owners in every state", "internal/world:TestCodeOwnersStory", about, "The code-owners story over both APIs: owners asked and waiting, a member's approval that lets it merge, a push that brings in a second owner, a draft, and an author who is the only owner. Believed, no capture. Merging the draft is refused by name."},
		{"A team's files change after its review", "internal/world:TestTeamReviewedThenItsFilesChange", about, "A push that touches more of the team's files, and a draft made ready, don't ask it again; a team never asked is, though a member reviewed the draft. Believed, no capture and no report of a team's case (B19, B40)."},
	}
}

// strictReviews are what a rule asks of a review beyond how many
// (docs/domain-branch-protection.md#what-a-rule-does-to-a-merge).
func strictReviews() []contract {
	return []contract{
		{"Reviewer App where a code owner and the last push need approving", "TestConsumerNeedsAnOwner", "https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-pull-request-reviews-before-merging", "Set over REST: an App's approval counts but isn't the code owner's; the owner pushes a fix, and only somebody else's later approval is of it. A change request is dismissed by the App the rule names; another writer's try is refused by name (B24). Believed, no capture has either setting on; the merge's words are a third party's or inferred."},
	}
}

// packageReads are GitHub Packages over REST (docs/packages.md#over-rest), and an
// App told of them.
func packageReads() []contract {
	return []contract{
		{"Find the digest a container's tag is on", "TestConsumerFindsATagsDigest", "https://docs.github.com/en/rest/packages/packages#list-package-versions-for-a-package-owned-by-an-organization", "A member's classic token with read:packages lists an organisation's private packages, gets one, pages through its versions by Link and finds each tag's digest, which the twin's container registry serves for that tag. Believed, no capture. An unfiltered list that has an internal package is refused by name (K2), and so are types other than container and npm."},
		{"Delete an image by mistake and restore it", "TestConsumerRestoresAVersion", "https://docs.github.com/en/packages/learn-github-packages/deleting-and-restoring-a-package", "A package's administrator deletes a tagged version over REST, finds it under state=deleted and restores it with its tag within 30 days of the twin's clock, and the container registry serves it, stops and serves it again. Believed, no capture. What GitHub answers after the 30 days isn't documented, so the twin refuses by name (K19); so are the last version and the last tagged one (K3)."},
		{"App told of an image pushed", "TestAppToldOfAPush", "https://docs.github.com/en/webhooks/webhook-events-and-payloads#registry_package", "go-containerregistry pushes an image, then a multi-platform index, and an App with packages: read gets registry_package published for each version, by digest and tag, whose package and version agree with REST. Believed, no capture. The fields nothing documents, package_type and ecosystem among them, are left out (K34); the same push again (K6) and a tag moved (K17) are withheld by name."},
		{"Restore an npm version", "TestConsumerRestoresAnNPMVersion", "https://docs.github.com/en/packages/learn-github-packages/deleting-and-restoring-a-package", "A package's administrator deletes a version over REST, and it is gone from the npm registry's packument and its tarball's address, and back with its dist-tag after a restore; then the same of the whole package. Believed, no capture. The version latest is on is refused by name (K36), and so is the only one (K3)."},
		{"App told of an npm publish", "TestAppToldOfAnNPMPublish", "https://docs.github.com/en/webhooks/webhook-events-and-payloads#registry_package", "A publish through the npm registry sends an App with packages: read registry_package published, with what the version's manifest says in npm_metadata. Believed, no capture. What nothing documents is left out (K34), and a dist-tag sends nothing (K17)."},
		{"Install from the npm registry", "internal/github/registry/npm:TestConsumerInstallsFromNPM", "https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-npm-registry#installing-a-package", "A client of the test's reads a private package's abbreviated packument with a classic token, resolves its dependency's range, follows each tarball's redirect without the token and checks its integrity. TestNPMInstalls has npm itself, where there is one. Believed, no capture: GitHub's packument, tarball path and redirect are K13. A public package without a token is refused by name (K16)."},
		{"Publish to the npm registry", "internal/github/registry/npm:TestConsumerPublishesToNPM", "https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-npm-registry#publishing-a-package", "The body npm 11.19.1 sends for npm publish, kept as a fixture, sent by a member who was given write: a reader finds the version by latest, with the same manifest and tarball. Refused to a member who may only read, and a second time. TestNPMPublishes has npm itself, where there is one. Believed, no capture: the words of refusals are K14, and of success K40."},
	}
}

// packages lists the package arguments to go test, once each, in registry order.
func packages(cases []contract) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range cases {
		dir, _ := c.location()
		if !seen[dir] {
			out = append(out, "./"+dir)
			seen[dir] = true
		}
	}
	return out
}

func report(w io.Writer, cases []contract, events []event, runErr, parseErr error, stderr string) bool {
	results := evaluate(cases, events)
	ok := len(cases) > 0 && runErr == nil && parseErr == nil
	counts := map[string]int{}
	lines := []string{"Offline contract examples (registered examples only; NOT API coverage)\n"}
	for i, c := range cases {
		status := results[i].status
		counts[status]++
		if status != pass {
			ok = false
		}
		dir, test := c.location()
		lines = append(lines, fmt.Sprintf("[%s] %s — %s/%s\n  Source: %s\n  Limits: %s\n", status, c.name, dir, test, c.source, c.limitations))
	}
	lines = append(lines, fmt.Sprintf("Registered examples: %d; pass %d, fail %d, skipped %d, missing %d\n", len(cases), counts[pass], counts[fail], counts["skipped"], counts["missing"]))
	if !ok {
		lines = append(lines, fmt.Sprintf("Diagnostics: go test error: %v; JSON error: %v\n", runErr, parseErr))
		for _, e := range events {
			lines = append(lines, e.Output)
		}
		lines = append(lines, stderr)
	}
	_, err := io.WriteString(w, strings.Join(lines, ""))
	return ok && err == nil
}

func main() {
	cases := registry()
	args := append([]string{"test", "-json", "-count=1", "-run", selection(cases)}, packages(cases)...)
	cmd := exec.Command("go", args...) //nolint:gosec,noctx // Arguments come from the offline registry; the runner inherits the caller's lifetime.
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	events, parseErr := parse(bytes.NewReader(stdout.Bytes()))
	diagnostics := stderr.String()
	if parseErr != nil {
		diagnostics += "\nRaw go test output:\n" + stdout.String()
	}
	if !report(os.Stdout, cases, events, runErr, parseErr, diagnostics) {
		os.Exit(1)
	}
}
