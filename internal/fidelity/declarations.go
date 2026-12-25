package fidelity

import (
	"slices"
	"strings"
)

// Root causes of declared divergences. Each names where the fix is tracked:
// a card in tasks/backlog/ or a decision in docs/.
const (
	causeBudgets      = "GitHub's rate-limit counters count traffic outside the capture"
	causeClientID     = "GitHub repeats X-OAuth-Client-Id on pull request reads, inconsistently"
	causeWeakETag     = "GitHub's ETag is weak or strong where no rule fits"
	causeLastMod      = "GitHub's Last-Modified lags updated_at"
	cause304Type      = "Go's net/http drops Content-Type from a 304"
	causeAsync        = "GitHub's asynchronous writes and bumps"
	causeMergeable    = "GitHub's mergeable window after a push varies"
	causeSortLag      = "GitHub's sort key lags updatedAt for a few seconds"
	causeLatestOrder  = "GitHub's latestReviews order sometimes follows no rule"
	causeCountTie     = "GitHub's order among issues with the same comment count follows no rule"
	causeWebFlow      = "GitHub signs the commits it makes with a key the twin doesn't have"
	causeFlagged      = "charlie's account is flagged by GitHub"
	causeGitHubRandom = "GitHub picks the answer at random"
	causeStorageSize  = "GitHub's repository size is its storage on disk"
)

// Declarations is every accepted divergence, grouped by root cause. Each one
// says why it's accepted and where the fix is tracked. Order matters: the
// first match explains a divergence. A declaration that explains nothing is
// stale and fails TestReplay.
func Declarations() []Declared {
	return slices.Concat(
		headerDeclarations(), repoDeclarations(), pullDeclarations(), webFlowDeclarations(), scopesDeclarations(),
		// The 2026-12-02 captures (card 029): one file per card that will fix
		// them, so cards 030 to 037 can each remove their own in parallel. A
		// card whose file is left empty deletes it and its line here.
		dec02Declarations(),
		// card 031: declarations_031_merges.go
		mergeDeclarations(),
		// card 032: declarations_032_push_lag.go
		pushLagDeclarations(),
		// card 033: declarations_033_repos.go
		repoLifecycleDeclarations(),
		// card 034: declarations_034_reviews.go
		reviewExtrasDeclarations(),
		// card 042: declarations_042_media.go
		mediaTypesDeclarations(),
		// card 044: declarations_044_root.go
		rootDeclarations(),
		// card 049: declarations_049_milestone1.go
		milestone1Declarations(),
		// card 049: declarations_049_org_writes.go
		orgWritesDeclarations(),
		// card 090: declarations_090_issue_types.go, before card 050's
		// scenario-wide cause
		issueTypeDeclarations(),
		// card 091: declarations_091_issues.go, before card 050's
		// scenario-wide cause
		issueWriteDeclarations(),
		// card 092: declarations_092_issues.go, before card 050's
		// scenario-wide cause
		issueGraphQLDeclarations(),
		// card 093: declarations_093_issue_lists.go, before card 050's
		// scenario-wide cause
		issueListDeclarations(),
		// card 094: declarations_094_comments.go, before card 050's
		// scenario-wide cause
		issueCommentDeclarations(),
		// card 095: declarations_095_labels.go, before card 050's
		// scenario-wide cause
		labelDeclarations(),
		peopleDeclarations(),
		// card 097: declarations_097_links.go, before card 050's
		// scenario-wide cause
		linkDeclarations(),
		// card 098: declarations_098_search.go, before card 050's
		// scenario-wide cause
		issueSearchDeclarations(),
		// card 100: declarations_100_timeline.go, before card 050's
		// scenario-wide cause
		timelineDeclarations(),
		// card 099: declarations_099_events.go, before card 050's
		// scenario-wide cause
		eventDeclarations(),
		// card 101: declarations_101_fields.go
		fieldDeclarations(),
		// card 103: declarations_103_milestone2.go
		milestone2CheckDeclarations(),
		// card 109: declarations_109_commits.go
		commitDeclarations(),
		branchDeclarations(),
		contentsDeclarations(),
		// card 051: declarations_051_milestone3.go
		milestone3Declarations(),
		// card 071: declarations_071_search.go
		searchDeclarations(),
		// card 116: declarations_116_pr_metadata.go
		prMetadataDeclarations(),
		// pulls/update: declarations_pr_update.go
		pullUpdateDeclarations(),
		// pulls/create: declarations_pr_create.go
		pullCreateDeclarations(),
	)
}

func headerDeclarations() []Declared {
	const (
		client  = "on pulls/get and pulls/list (and once issues/get) GitHub usually sends X-OAuth-Client-Id twice, and keeps it on a 304 when it does, but not every time for the same persona and operation (alpha's pulls/get: 158 of 186 twice); no rule fits, so the twin sends it once, and never on a 304 (docs/server.md)"
		budgets = "the lab's personas and the capture machine's address spend GitHub's budgets outside the capture (gh, earlier captures), and GitHub keeps two sharded counters per resource with their own windows; the twin's budgets start full when the replay starts and count only its requests, so used, remaining and reset differ while the headers' presence, limits and resources match (docs/rate-limits.md)"
		weak    = "a token's ETag is strong on GitHub but for a non-empty pulls/list (docs/rate-limits.md#conditional-requests-observed: 2,916 of 2,918 strong), and these two issues/get reads were weak, streamed without a Content-Length, where 317 others of the same operation, of the same size, were strong; no rule tells them apart, so the twin's is strong (nothing to fix: GitHub's servers)"
		lastMod = "on GitHub a pull request's Last-Modified sometimes stays at an earlier updated_at for a while after a bump the body already shows; the twin's is the body's updated_at (docs/rate-limits.md)"
		ct304   = "GitHub's cache keeps Content-Type on an anonymous 304; Go's net/http server deletes it from every 304, so the twin can't send it (docs/rate-limits.md)"
	)
	const etag = "header etag"
	return []Declared{
		{Cause: causeClientID, Reason: client, Where: whereClientID, Kind: DivValue, AnyStep: anyPullRead},
		{Cause: causeClientID, Reason: client, Scenario: scLimits, Where: whereClientID, Kind: DivMissing, AnyStep: anyPullRead},
		{Cause: causeBudgets, Reason: budgets, Scenario: scReads, Steps: []int{48, 49, 50}, Where: "body.rate.*|body.resources.*|body.data.rateLimit.*", Kind: DivValue},
		{Cause: causeBudgets, Reason: budgets, Scenario: scLimits, Where: whereBudgets, Kind: DivValue, AnyStep: anyBudget},
		{Cause: causeBudgets, Reason: budgets, Scenario: scLimits, Where: "body.data.rateLimit.used|body.data.rateLimit.remaining", Kind: DivValue, AnyStep: anyBudget},
		{Cause: causeBudgets, Reason: budgets, Scenario: scLimits, Steps: []int{38}, Where: "body.data.rateLimit.resetAt", Kind: DivOrder},
		{Cause: causeWeakETag, Reason: weak, Scenario: scReviewDecision, Steps: []int{74}, Where: etag, Kind: DivFormat},
		{Cause: causeLastMod, Reason: lastMod, Scenario: scPRBumps, Steps: []int{22, 30, 38, 46, 86, 94, 134, 167, 184, 360, 405}, Where: "header last-modified", Kind: DivOrder},
		{Cause: cause304Type, Reason: ct304, Scenario: scLimits, Steps: []int{33}, Where: "header content-type", Kind: DivMissing},
	}
}

// repoDeclarations are a repository's values GitHub derives from what the
// twin can't see (card 066), in every scenario: they are compared by type,
// not value.
func repoDeclarations() []Declared {
	const (
		size  = "a repository's size (REST's size, GraphQL's diskUsage) and an organisation's disk_usage (the sum of its repositories') are GitHub's storage on disk in KB, packed and compressed and recomputed some time after a push (a repository with one README read 0, then 4); the twin derives them from the bytes of the repository's file versions (prproj's repo_size), so the value can't match but its type is compared (docs/rest-organisation.md)"
		token = "a private repository's temp_clone_token is a fresh random credential on every read (admin's two reads of cap-init a second apart differ); the twin's has the same shape, derived from the viewer and the repository, so the value can't match but its type is compared. Only where GitHub sent one: a public repository's is \"\", which the twin must match (docs/rest-organisation.md)"
	)
	// A body's size is a repository's only on the repository itself (its
	// read, create, fork and update) and in the repository lists:
	// elsewhere (a file's contents, its README, a blob, a directory) it is
	// the size in bytes, which the twin must match. A pull request's head
	// and base repo, and an organisation's disk_usage, are never anything
	// else.
	const (
		repoLists  = "GET /orgs/*/repos*|GET /user/repos*|GET /users/*/repos*|GET /repos/*/forks*|GET /user/subscriptions*|GET /user/starred*|GET /users/*/subscriptions*|GET /users/*/starred*"
		repoItself = "GET /repos/*|PATCH /repos/*|POST /orgs/*/repos*|POST /user/repos*|POST /repos/*/forks*"
		repoBelow  = "GET /repos/*/*/*|PATCH /repos/*/*/*"
		// installationRepos are the App's lists of repositories.
		installationRepos = "GET /installation/repositories*|POST /app/installations/*/access_tokens"
	)
	return []Declared{
		{Cause: causeStorageSize, Reason: size, Where: "body*repo.size|body.disk_usage", Kind: DivValue, AnyStep: anyRepository},
		{Cause: causeStorageSize, Reason: size, Request: repoItself, NotRequest: repoBelow, Where: "body.size|body.parent.size|body.source.size", Kind: DivValue, AnyStep: anyRepository},
		{Cause: causeStorageSize, Reason: size, Request: repoLists, Where: "body[*].size", Kind: DivValue, AnyStep: anyRepository},
		// An installation's repositories, and an access token's (org-apps).
		{Cause: causeStorageSize, Reason: size, Request: installationRepos, Where: "body.repositories[*].size", Kind: DivValue, AnyStep: anyRepository},
		{Cause: causeGitHubRandom, Reason: token, Where: "body.temp_clone_token", Kind: DivValue, GitHubSent: true, AnyStep: anyPrivateRepository},
	}
}

func pullDeclarations() []Declared {
	const (
		async = "GitHub applies some writes after it answers them, beyond the delays the lab sets (a review's bump readable 10 s late, mergeable null after a change: card 023; a push reaching its pull requests 2 s late: card 032): a force push's pushed_at, read a second later, hadn't moved, and some writes straddle a second; the twin applies each cause in its tick"
	)
	var d []Declared
	d = append(d, lagDeclarations(async)...)
	return append(d,
		// Read 3 s after the bump: GraphQL DESC put #5 last and REST asc put
		// it first, by its creation time (docs/domain-pull-requests.md).
		Declared{Cause: causeSortLag, Reason: "a list ordered by updated is ordered by a stale value for a few seconds after a bump; the twin orders by the true updatedAt by default, and the lag belongs to a toggle (backlog: delayed-updatedat-bumps)",
			Scenario: scTies, Steps: []int{18, 19}, Kind: DivTieOrder},
		// sort=comments: #4 and #5 (one comment each) came 5, 4 both ways,
		// while #1 and #3 (six each) came 3, 1 descending and 1, 3 ascending
		// (issues 012, 013). The twin breaks ties by ID in the direction.
		Declared{Cause: causeCountTie, Reason: "on GET /repos/{o}/{r}/issues?sort=comments, issues with the same count come back in an order that is by ID in one pair and not reversed by direction in another; the twin breaks ties by ID in the sort's direction, as its other keyset orders do",
			Scenario: scIssues, Steps: []int{13}, Where: "body*"},
		// review-decision 127 and 135: admin's approval (03:52:48) came before
		// bravo's (03:53:28), though every other latestReviews and every
		// latestOpinionatedReviews read was newest first.
		Declared{Cause: causeLatestOrder, Reason: "latestReviews twice put an older review first (review-decision 127 and 135), where its other reads and every latestOpinionatedReviews read were newest first by submission; the twin orders newest first (prproj.LatestReviews)",
			Scenario: scReviewDecision, Steps: []int{127, 135}, Where: "body.data.repository.pullRequest.latestReviews.nodes*"},
	)
}

// webFlowDeclarations are the commits GitHub made itself and signed with
// its own key: the diff captures read sandbox-a's main, a squash merge made
// in the web UI, whose committer is GitHub <noreply@github.com>. The twin
// makes the same commit (its merges have the same committer), but it has no
// key of GitHub's to sign it with, so it is unsigned. Only the verification
// fields of these reads.
func webFlowDeclarations() []Declared {
	const reason = "GitHub signs the commits it makes for a web merge with its web-flow key (verification valid, with the signature and the commit it signs as payload); the twin can't sign as GitHub, so its merge commit reads unsigned"
	const where = "body.verification*"
	return []Declared{
		{Cause: causeWebFlow, Reason: reason, Scenario: scDiffs, Steps: []int{17}, Where: where},
		{Cause: causeWebFlow, Reason: reason, Scenario: scDiffLines, Steps: []int{8}, Where: where},
	}
}

// lagDeclarations are the timestamp orders GitHub's asynchronous writes
// change, each at the read steps where it first shows (a moment read again
// later is a repeat, explained with its first). Only timestamps, only
// these steps: a bump the twin makes where GitHub makes none, such as on a
// reaction, still fails.
func lagDeclarations(async string) []Declared {
	const times = "body*updatedAt|body*updated_at|body*pushed_at|body*submitted_at|body*createdAt|body*publishedAt|body*submittedAt"
	lag := func(reason, scenario string, steps ...int) []Declared {
		return []Declared{{Cause: causeAsync, Reason: reason, Scenario: scenario, Steps: steps, Where: times, Kind: DivOrder}}
	}
	return slices.Concat(
		// The issue comment edit (03:50:50), read a second later, unseen.
		lag(async, scPRBumps, 192),
		// Writes that straddle a second: the review whose updatedAt is a
		// second after its createdAt (251), the reply's bump a second after
		// the reply (253), the review body edit's (285). The reviews' 10 s
		// delay itself is modelled (the lab's updated_at_delay).
		lag(async, scPRBumps, 249, 251, 253, 285),
		// The head branch deleted 8 s after the merge, read before it showed.
		lag(async, scPRBumps, 397),
		// A review created a second before it was submitted.
		lag(async, scReviewDecision, 29),
		// The fast-forward through the Git Data API (03:50:30): the issue
		// read a second later (168) already had the push's bump, which the
		// pull request read in the push's second (167) didn't; the lab's
		// push_visibility_delay of 2 s is from contents pushes, which took
		// longer.
		lag(async, scPRBumps, 168),
		// The force push (03:50:37), read a second later: the repository's
		// pushed_at was still the fast-forward's.
		lag(async, scPRBumps, 176),
		// A review of three comments that straddled a second: the first's
		// updated_at and the third's created_at a second after the first's
		// created_at and the review's submitted_at.
		[]Declared{{Cause: causeAsync, Reason: async, Scenario: scDiffs, Steps: []int{62}, Where: "body[*].created_at|body[*].updated_at", Kind: DivOrder}},
		// The same review's comments, read again by the limits capture.
		[]Declared{{Cause: causeAsync, Reason: async, Scenario: scLimits, Steps: []int{21}, Where: "body[*].created_at|body[*].updated_at", Kind: DivOrder}},
	)
}

// scopesDeclarations are what the scopes capture (card 028) shows the twin
// can't know or doesn't model yet, beyond the causes other scenarios share.
func scopesDeclarations() []Declared {
	const (
		budgets = "the lab's personas spend GitHub's budgets outside the capture, so used, remaining and reset differ (docs/rate-limits.md)"
		weak    = "a token's non-empty pull request list has a weak ETag on GitHub (30 of 31 reads, as alpha and charlie: docs/rate-limits.md#conditional-requests-observed), but admin's one read of it here was strong, with a Content-Length, the same list alpha's read a weak tag for (026); no rule tells admin's apart, so the twin's is weak (nothing to fix: GitHub's servers)"
		flagged = "GitHub flagged ghtwin-charlie at sign-up (docs/test-org.md): its rate limits are lower than a normal account's on every resource but core and graphql, and its pending invitation, which REST's invitations list shows, is missing from GraphQL's pendingMembers for everyone; the twin has no flagged accounts, and charlie can't be replaced (no new accounts)"
	)
	return []Declared{
		{Cause: causeFlagged, Reason: flagged, Scenario: scScopes, Steps: []int{140}, Where: whereFlaggedLimits("limit", "remaining"), Kind: DivValue},
		{Cause: causeFlagged, Reason: flagged, Scenario: scScopes, Steps: []int{169, 174, 175, 182}, Where: "body.data.*.pendingMembers.totalCount", Kind: DivValue},
		{Cause: causeFlagged, Reason: flagged, Scenario: scScopes, Steps: []int{174}, Where: "body.data.organization.pendingMembers.nodes*", Kind: DivExtra},
		// alpha's pendingMembers behind a fragment: GitHub's 0 is the hidden
		// invitation too, but the twin's 1 shows as the whole organisation.
		{Cause: causeFlagged, Reason: flagged, Scenario: scScopes, Steps: []int{163}, Where: "body.data.repositoryOwner.pendingMembers.totalCount", Kind: DivValue},
		{Cause: causeBudgets, Reason: budgets, Scenario: scScopes, Steps: []int{48, 94, 140}, Where: "body.rate.*|body.resources.*.used|body.resources.*.remaining|body.resources.*.reset", Kind: DivValue},
		{Cause: causeWeakETag, Reason: weak, Scenario: scScopes, Steps: []int{72}, Where: whereETag, Kind: DivFormat},
	}
}

// whereFlaggedLimits is the given fields of the rate-limit resources whose
// limit is lower for a flagged account (charlie); core and graphql aren't.
func whereFlaggedLimits(fields ...string) string {
	resources := []string{
		"actions_runner_registration", "audit_log", "audit_log_streaming", "code_scanning_autofix", "code_search",
		"copilot_usage_records", "dependency_sbom", "dependency_snapshots", "enterprise_token_inventory", "scim", "search", "source_import",
	}
	where := make([]string, 0, len(resources)*len(fields))
	for _, r := range resources {
		for _, f := range fields {
			where = append(where, "body.resources."+r+"."+f)
		}
	}
	return strings.Join(where, "|")
}

// wherePendingMembers is GraphQL's pending members, which GitHub's flagging
// of an account changes.
const wherePendingMembers = "body.data.organization.pendingMembers.*"
