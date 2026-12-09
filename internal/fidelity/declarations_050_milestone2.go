package fidelity

import "slices"

// Card 050's captures (milestone 2: issues). The twin serves an issue only as
// a pull request's issue facet, so every read of a plain issue, comment,
// label, milestone, event or timeline in these scenarios, and the state a
// write left behind, diverges until the cards implementing milestone 2 land.
// Declared per scenario as one cause, with the divergences of known other
// causes first (the first declaration that matches wins): the implementing
// cards narrow it by step as they go, and a stale line fails.

const causeM2 = "milestone 2 not implemented yet (card 050's captures; the implementing cards fix these)"

func milestone2Declarations() []Declared {
	const plain = "the twin has no plain issues, comments, labels or milestones of a repository created in the capture (card 089); the throwaway repository's reads and writes differ from GitHub's"
	return []Declared{
		{Cause: causeM2, Reason: plain, Scenario: scIssuesGraphQL, NotSteps: slices.Concat(issueTypeGraphQLSteps, issueGraphQLSteps(), issueListGraphQLSteps)},
		{Cause: causeM2, Reason: plain, Scenario: scIssuesREST, NotRequest: issueTypeRequests, NotSteps: slices.Concat(issueWriteSteps, issueListRESTSteps)},
	}
}
