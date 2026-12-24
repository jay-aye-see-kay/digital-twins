package fidelity

import (
	"path/filepath"
	"strings"
)

// A Scenario is one capture in captures/ and whether it's replayed. One not
// replayed says why, so the report can list it rather than drop it.
type Scenario struct {
	Name    string // short, as the capture scripts name it: "reads", "ties"
	Capture string // the capture's directory under captures/
	Skip    string // why it isn't replayed; empty if it is

	// Milestone is the milestone (tasks/milestones.md) whose values this
	// scenario scores, or 0 for the foundations' captures, which
	// predate the plan. Recordings count towards any milestone's operation
	// coverage whatever their scenario's milestone.
	Milestone int

	// Packages replays against the lab world with packages told on top of it
	// (lab.NewPackagesPlan), and the personas' tokens with their scopes.
	Packages bool

	// SkipPaths are request path prefixes whose reads aren't replayed, for a
	// scenario that also reads outside the lab world; SkipWhy says why.
	SkipPaths []string
	SkipWhy   string
}

// skips says whether a step's read is one the scenario doesn't replay.
func (s Scenario) skips(st Step) bool {
	for _, p := range s.SkipPaths {
		if strings.HasPrefix(st.Request.Path, p) {
			return true
		}
	}
	return false
}

// Names of the replayed scenarios.
const (
	scReads          = "reads"
	scTies           = "ties"
	scPRBumps        = "pr-bumps"
	scReviewDecision = "review-decision"
	scEdges          = "edges"
	scDiffs          = "diffs"
	scDiffLines      = "diff-lines"
	scLimits         = "limits"
	scIssues         = "issues"
	scScopes         = "scopes"

	// The 2026-12-02 captures (card 029).
	scMergeGate    = "merge-gate"
	scPushLag      = "push-lag"
	scNewRepos     = "new-repos"
	scMergeOK      = "merge-ok"
	scPROrders     = "pr-orders"
	scReviewExtras = "review-extras"
	scOrgReads     = "org-reads"
	scForks        = "forks"
	scValidation   = "validation"
	scMediaTypes   = "media-types"
	scGraphQLShape = "graphql-shape"
	scRoot         = "root"

	// Card 049 (milestone 1 captures).
	scOrgUsers     = "org-users"
	scOrgWrites    = "org-writes"
	scOrgApps      = "org-apps"
	scOrgLifecycle = "org-lifecycle"
	scSearch       = "search"

	// Card 050 (milestone 2 captures).
	scIssuesGraphQL = "issues-graphql"
	scIssuesREST    = "issues-rest"

	// Card 051 (milestone 3 captures).
	scGitREST = "git-rest"

	// Card 116 (milestone 4): one read of review-extras' pull request.
	scPRMetadata = "pr-metadata"
)

// Scenarios lists every capture, in the order the report shows them.
func Scenarios() []Scenario {
	return []Scenario{
		{Name: scReads, Capture: "20261129T034940Z-reads"},
		{Name: scTies, Capture: "20261129T040123Z-ties"},
		{Name: scPRBumps, Capture: "20261129T034738Z-pr-bumps"},
		{Name: scReviewDecision, Capture: "20261129T035127Z-review-decision"},
		{Name: scEdges, Capture: "20261129T135213Z-edges"},
		{Name: scDiffs, Capture: "20261201T082010Z-diffs"},
		{Name: scDiffLines, Capture: "20261201T082222Z-diff-lines"},
		{Name: scLimits, Capture: "20261201T083900Z-limits"},
		{Name: scIssues, Capture: "20261201T093815Z-issues"},
		{Name: scScopes, Capture: "20261201T131250Z-scopes"},
		{Name: scMergeGate, Capture: "20261202T040121Z-merge-gate"},
		{Name: scPushLag, Capture: "20261202T040335Z-push-lag"},
		{Name: scNewRepos, Capture: "20261202T040356Z-new-repos"},
		{Name: scMergeOK, Capture: "20261202T040527Z-merge-ok"},
		//nolint:gosec // G101: a capture's name and a path, not a credential
		{Name: scPROrders, Capture: "20261202T040720Z-pr-orders", SkipPaths: []string{"/repos/cli/cli/"},
			SkipWhy: "reads cli/cli's issue comments and pulls for the deep-page cap, which aren't in the lab world (card 035 tests the rule directly)"},
		{Name: scReviewExtras, Capture: "20261202T040836Z-review-extras"},
		{Name: scOrgReads, Capture: "20261202T041114Z-org-reads"},
		{Name: scForks, Capture: "20261202T041227Z-forks"},
		{Name: scValidation, Capture: "20261202T041348Z-validation"},
		{Name: scMediaTypes, Capture: "20261203T115514Z-media-types"},
		{Name: scGraphQLShape, Capture: "20261203T121125Z-graphql-shape"},
		{Name: scRoot, Capture: "20261203T121724Z-root"},
		{Name: scOrgUsers, Capture: "20261203T131638Z-org-users", Milestone: 1},
		{Name: scOrgApps, Capture: "20261209T020328Z-org-apps", Milestone: 1},
		{Name: scOrgLifecycle, Capture: "20261209T020633Z-org-lifecycle", Milestone: 1, Skip: "to be recaptured: its cascade went wrong partway (card 049, 2026-12-09)"},
		// org-writes.sh: the partial run of 2026-12-10 (members-1 and the
		// creations), then the pieces of 2026-12-13, one capture each.
		{Name: scOrgWrites, Capture: "20261210T031502Z-org-writes", Milestone: 1},
		{Name: scOrgWrites + "-members-2", Capture: "20261213T131131Z-org-writes-members-2", Milestone: 1},
		{Name: scOrgWrites + "-create", Capture: "20261213T131526Z-org-writes-create", Milestone: 1},
		{Name: scOrgWrites + "-repo-1", Capture: "20261213T131646Z-org-writes-repo-1", Milestone: 1},
		{Name: scOrgWrites + "-repo-2", Capture: "20261213T132332Z-org-writes-repo-2", Milestone: 1},
		{Name: scOrgWrites + "-teams-1", Capture: "20261213T133020Z-org-writes-teams-1", Milestone: 1},
		{Name: scOrgWrites + "-blocks-1", Capture: "20261213T133258Z-org-writes-blocks-1", Milestone: 1},
		{Name: scOrgWrites + "-blocks-2", Capture: "20261213T133420Z-org-writes-blocks-2", Milestone: 1},
		{Name: scOrgWrites + "-profile-1", Capture: "20261213T133605Z-org-writes-profile-1", Milestone: 1},
		{Name: scOrgWrites + "-profile-2", Capture: "20261213T133841Z-org-writes-profile-2", Milestone: 1},
		{Name: scOrgWrites + "-teams-2", Capture: "20261213T134125Z-org-writes-teams-2", Milestone: 1},
		{Name: scOrgWrites + "-graphql", Capture: "20261213T170131Z-org-writes-graphql", Milestone: 1},
		{Name: scOrgWrites + "-delete", Capture: "20261213T170509Z-org-writes-delete", Milestone: 1},
		{Name: scSearch, Capture: "20261213T180723Z-search", Milestone: 1},
		{Name: scIssuesGraphQL, Capture: "20261203T150556Z-issues-graphql", Milestone: 2},
		{Name: scIssuesREST, Capture: "20261203T151350Z-issues-rest", Milestone: 2},
		{Name: scGitREST, Capture: "20261203T153415Z-git-rest", Milestone: 3},
		{Name: scPRMetadata, Capture: "20261216T141422Z-pr-metadata", Milestone: 4},
		{Name: "bump-timing", Capture: "20261129T035539Z-bump-timing",
			Skip: "out of scope: it measures how late GitHub's delayed updatedAt bumps land, which the twin doesn't model (backlog: delayed-updatedat-bumps); its causes are in the lab story"},
		{Name: "page-cap", Capture: "20261129T125854Z-page-cap",
			Skip: "reads cli/cli's tags, which aren't in the lab world or the twin's domains; the page-size cap it shows is replayed by edges"},
	}
}

// CaptureDir is the scenario's capture directory under root.
func (s Scenario) CaptureDir(root string) string { return filepath.Join(root, "captures", s.Capture) }

// RecordingPath is where the scenario's recording lives under root.
func (s Scenario) RecordingPath(root string) string {
	return filepath.Join(root, "recordings", s.Name+".jsonl")
}

// API is "GraphQL" or "REST", which API a step reads, or the name of the registry
// it was sent to.
func API(s Step) string {
	if s.Origin != OriginAPI {
		return originName(s.Origin)
	}
	if strings.HasPrefix(s.Request.Path, "/graphql") {
		return "GraphQL"
	}
	return "REST"
}

// Area is a step's area in the report: its API and the capture script's note
// for the cause it follows ("REST · title edited"). A "reads: …" note drops
// its prefix.
func Area(s Step) string {
	cause := strings.TrimPrefix(s.Cause, "reads: ")
	if cause == "" {
		cause = "(no note)"
	}
	return API(s) + " · " + cause
}
