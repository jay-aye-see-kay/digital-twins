package fidelity

// Card 049's org-writes captures (milestone 1's writes: 2026-12-10's partial
// run and 2026-12-13's pieces). Declared by step, so a new bug elsewhere in
// the scenarios still fails.

// causeSharedCache is GitHub's shared cache answering an anonymous read
// with an earlier response (backlog: anonymous-read-cache).
const causeSharedCache = "GitHub's shared cache answers an anonymous read with an earlier response"

func orgWritesDeclarations() []Declared {
	const (
		flagged  = "GitHub flagged ghtwin-charlie (docs/test-org.md): GraphQL's pendingMembers hides its pending invitation, which REST's invitations list shows; the twin doesn't model a flagged account"
		blocked  = "GitHub hides the flagged ghtwin-charlie from bravo's own blocks: bravo's block of charlie was a 204, and a second a 422 \"already been blocked\", but GET /user/blocks is [] and GET /user/blocks/ghtwin-charlie a 404 (captured in both versions); the twin doesn't model a flagged account"
		projects = "GitHub's has_projects read true a second after admin's PATCH set it false and answered false, in both runs (repo-1 and repo-2 004), and false from the next read on (009); the twin applies the write in its tick"
		watch    = "alpha's watch bumped the repository's updated_at on GitHub a second late (repo-2: stamped 13:28:58 for a watch at 13:28:57, read 3 s on), and repo-1's read 2 s after an identical watch still had the old updated_at: an asynchronous bump that hadn't landed; the twin bumps in the tick"
		cached   = "an anonymous read 7 s after admin made the repository private got the public answer of the read before it, Date and weak ETag included (repo-1 013 and 016, cache-control public, max-age=60); the twin answers from the projection"
		charlie  = "GitHub flagged ghtwin-charlie (docs/test-org.md): GraphQL's user(login:) is NOT_FOUND for it; the twin doesn't model a flagged account"
		stale    = "updateRepository's payload had the repository's updatedAt from before the write (13:30:09), and the next read 23 s on had the write's (17:01:52): GitHub's payload read the repository before the update landed; the twin answers from the projection after the tick"
		teamGone = "GitHub deletes a team after it answers the DELETE: admin's read of the team in the same second as its 204 (teams-1 and teams-2 044) was a 200 with the team, and the list a second later (046) no longer had it; the twin deletes it in the tick"
	)
	return []Declared{
		{Cause: causeFlagged, Reason: flagged, Scenario: scOrgWrites, Steps: []int{50}, Where: wherePendingMembers},
		{Cause: causeFlagged, Reason: flagged, Scenario: scOrgWrites + "-members-2", Steps: []int{48}, Where: wherePendingMembers},
		{Cause: causeFlagged, Reason: blocked, Scenario: scOrgWrites + "-blocks-1", Steps: []int{8, 9}},
		{Cause: causeFlagged, Reason: blocked, Scenario: scOrgWrites + "-blocks-2", Steps: []int{8, 9}},
		{Cause: causeAsync, Reason: projects, Scenario: scOrgWrites + "-repo-1", Steps: []int{4}, Where: "body.has_projects", Kind: DivValue},
		{Cause: causeAsync, Reason: projects, Scenario: scOrgWrites + "-repo-2", Steps: []int{4}, Where: "body.has_projects", Kind: DivValue},
		{Cause: causeAsync, Reason: watch, Scenario: scOrgWrites + "-repo-1", Steps: []int{78}, Where: "body[0].updated_at", Kind: DivOrder},
		{Cause: causeAsync, Reason: watch, Scenario: scOrgWrites + "-repo-2", Steps: []int{76}, Where: "body[0].updated_at", Kind: DivOrder},
		{Cause: causeAsync, Reason: teamGone, Scenario: scOrgWrites + "-teams-1", Steps: []int{45}},
		{Cause: causeAsync, Reason: teamGone, Scenario: scOrgWrites + "-teams-2", Steps: []int{45}},
		{Cause: causeFlagged, Reason: charlie, Scenario: scOrgWrites + "-graphql", Steps: []int{1}, Where: "body.data.charlie|body.errors"},
		{Cause: causeAsync, Reason: stale, Scenario: scOrgWrites + "-graphql", Steps: []int{10}, Where: "body.data.updateRepository.repository.updatedAt", Kind: DivOrder},
		{Cause: causeSharedCache, Reason: cached, Scenario: scOrgWrites + "-repo-1", Steps: []int{16}},
	}
}
