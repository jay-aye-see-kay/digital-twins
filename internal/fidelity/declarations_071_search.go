package fidelity

// Card 071's search: GET /search/users and GET /search/repositories in
// org-users, both versions, and the search run (search.sh).

const (
	// causeBestMatch is GitHub's order among results of equal score, which
	// the captures show no rule for.
	causeBestMatch = "GitHub's best-match order among equal scores follows no rule"
)

func searchDeclarations() []Declared {
	const (
		bestMatch = "every result scores 1.0 (the twin has no relevance model, and GitHub's score was 1.0 in every capture), and GitHub's order among them follows no rule the captures show: org:ghtwin-lab gives sandbox-b, private-collab, sandbox-a, private-sandbox (not by ID, name, created, pushed or size), and \"sandbox\" another order of the same three; the twin gives the ID, ascending. Nothing to fix: the items are the same and each is compared in GitHub's order (docs/rest-organisation.md#search)"
		starLag   = "the search index lags a star: a search a second after starring didn't find the repository and one 7 s later did, and one a second after unstarring still found it and one 31 s later didn't; the twin's index has every star at once (search_delay covers only a new issue or pull request; tasks/backlog/more-consistency-toggles.md)"
		size      = "GitHub's size is the repository's storage on disk, which the twin can't derive (as on the repository lists)"
	)
	const o = scOrgUsers
	// The repository searches with results: org:ghtwin-lab and
	// org:ghtwin-lab sandbox as each member, and org:ghtwin-lab anonymously.
	repoSearches := []int{180, 181, 236, 237, 292, 293, 597, 781, 782, 837, 838, 893, 894, 1198}
	return []Declared{
		{Cause: causeBestMatch, Reason: bestMatch, Scenario: o, Steps: repoSearches, Where: "body.items[*]", Kind: DivTieOrder},
		{Cause: causeStorageSize, Reason: size, Scenario: o, Steps: repoSearches, Where: "body.items[*].size", Kind: DivValue},
		// The search run (card 049): alpha stars sandbox-a at 18:12:05 and
		// unstars it at 18:12:43, searching stars:>=1 after each.
		{Cause: causeAsync, Reason: starLag, Scenario: scSearch, Steps: []int{83, 87}},
		{Cause: causeStorageSize, Reason: size, Scenario: scSearch, Steps: []int{84, 85}, Where: "body.items[*].size", Kind: DivValue},
	}
}
