package fidelity

// Card 043's divergences (the graphql-shape capture), by root cause. The
// capture requested a team as a reviewer beside a user; the twin's teams
// (card 070) can't be requested reviewers yet, so a pull request's review
// requests are the user alone.

const causeTeams = "the twin's teams can't be requested reviewers yet"

func graphqlShapeDeclarations() []Declared {
	const reason = "the captured pull request has bravo and a team requested; the twin requests users only, so the Team entry of reviewRequests (and requested_reviewers' teams) is missing. The rule under test, which shapes validate, is still checked by the User entry and by every refusal (backlog: teams-domain)"
	return []Declared{
		{Cause: causeTeams, Reason: reason, Scenario: scGraphQLShape, Steps: []int{10}, Where: "body.teams[*", Kind: DivMissing},
		{Cause: causeTeams, Reason: reason, Scenario: scGraphQLShape, Steps: []int{12, 14, 16, 18, 20}, Where: "body.data.*reviewRequests.nodes[*", Kind: DivMissing},
		// The teardown's close (pulls/update, now the twin's) answers with
		// the pull request, its requested_teams included.
		{Cause: causeTeams, Reason: reason, Scenario: scGraphQLShape, Steps: []int{68}, Where: "body.requested_teams[*", Kind: DivMissing},
	}
}
