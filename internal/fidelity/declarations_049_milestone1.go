package fidelity

import "strings"

// Card 049's captures (milestone 1: organisations and users). The twin serves
// most of what org-users reads; what is left is a known cause from another
// scenario, or one of the causes below. Declared by step, so a new bug
// elsewhere in the scenario still fails.

const (
	// The lab tells GitHub's first users as fixed records (card 067), not
	// their years of repositories, gists and followers.
	causeFirstUsers = "the lab tells GitHub's first users' profiles, not their histories"
	// The capture redacts every credential it records (docs/raw-captures.md).
	causeRedacted = "the capture redacts the credentials GitHub sent"
)

func milestone1Declarations() []Declared {
	const (
		first   = "mojombo (GitHub's user 1) has 66 public repositories, 62 gists, 25155 followers and 11 followings; the lab tells his profile as GET /user/1 shows it (card 067) but not those histories, which are GitHub's world outside the test org, so the twin counts 0"
		flagged = "GitHub flagged ghtwin-charlie (docs/test-org.md): its profile 404s to everyone and its updated_at is later than the lab's; pendingMembers hides its invitation; its rate limits are lower"
		hidden  = "GitHub hides the flagged ghtwin-charlie's stars and watches from its own lists too: sandbox-a's stargazers and subscribers 404 to charlie, though it is public and its star count and history answer (captured in both versions, card 069); the twin doesn't model a flagged account"
		budgets = "the lab's personas spend GitHub's budgets outside the capture, so used, remaining and reset differ (docs/rate-limits.md)"
		random  = "GET /zen's phrase, and GET /octocat's without s, is GitHub's random choice from its list; the twin draws from the same phrases with its seeded source, so the value can't match but the format is compared (docs/rest-codegen.md)"
	)
	const o = scOrgUsers
	lowered := []string{
		"actions_runner_registration", "audit_log", "audit_log_streaming", "code_scanning_autofix", "code_search",
		"copilot_usage_records", "dependency_sbom", "dependency_snapshots", "enterprise_token_inventory", "scim", "search", "source_import",
	}
	limits := make([]string, 0, 2*len(lowered))
	for _, r := range lowered {
		limits = append(limits, "body.resources."+r+".limit", "body.resources."+r+".remaining")
	}
	// GET /user/1: GitHub's first user (card 067).
	userOne := []int{137, 193, 249, 305, 738, 794, 850, 906}
	counts := "body.public_repos|body.public_gists|body.followers|body.following"
	const minted = "an installation access token GitHub mints is a credential, so the capture keeps \"<redacted token>\" in its place (scripts/capture/redact.jq); the twin draws its own from the seeded source, and the replay calls on with that, as the capture did with GitHub's (internal/fidelity/replay.go)"
	return []Declared{
		{Cause: causeRedacted, Reason: minted, Scenario: scOrgApps, Request: "POST /app/installations/*/access_tokens", Where: "body.token", Kind: DivValue},
		{Cause: causeFirstUsers, Reason: first, Scenario: o, Steps: userOne, Where: counts, Kind: DivValue},
		{Cause: causeFlagged, Reason: flagged, Scenario: o, Steps: []int{163, 219, 275, 331, 764, 820, 876, 932}},
		// The hovercard of the flagged account, to the others (card 067).
		{Cause: causeFlagged, Reason: flagged, Scenario: o, Steps: []int{165, 221, 277, 766, 822, 878}},
		{Cause: causeFlagged, Reason: flagged, Scenario: o, Steps: []int{429, 1030}, Where: whereUpdated, Kind: DivOrder},
		{Cause: causeFlagged, Reason: flagged, Scenario: o, Steps: []int{1205}, Where: wherePendingMembers},
		{Cause: causeFlagged, Reason: flagged, Scenario: o, Steps: []int{355, 956}, Where: strings.Join(limits, "|"), Kind: DivValue},
		{Cause: causeFlagged, Reason: hidden, Scenario: o, Steps: []int{553, 555, 1154, 1156}},
		{Cause: causeBudgets, Reason: budgets, Scenario: o, Steps: []int{187, 243, 299, 355, 788, 844, 900, 956}, Where: whereBudgets},
		{Cause: causeBudgets, Reason: budgets, Scenario: o, Steps: []int{1212, 1240, 1254}, Where: "body.data.rateLimit.*"},
		{Cause: causeGitHubRandom, Reason: random, Scenario: o, Steps: []int{184, 186, 240, 242, 296, 298, 352, 354, 599, 785, 787, 841, 843, 897, 899, 953, 955, 1200}, Where: "body", Kind: DivValue},
	}
}
