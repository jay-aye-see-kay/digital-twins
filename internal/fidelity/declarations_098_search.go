package fidelity

// Card 098 implemented the issue and label search over REST and GraphQL's
// search(type: ISSUE): their steps in issues-rest and issues-graphql are left
// out of card 050's scenario-wide cause and compared. What is left of them is
// declared below.

// searchRESTSteps are issues-rest's search steps, in both versions: the issue
// search of a repository's issues, of its open issues with a label by
// comments, the label search, and their refusals.
var searchRESTSteps = append(stepRange(340, 344), stepRange(666, 670)...) //nolint:gochecknoglobals // a constant list

// The steps of each kind of search answer.
var (
	// searchHiddenSteps are the issue searches of the whole repository, which
	// GitHub answered with bravo's issue alone (340; 666 with the second
	// version's #7).
	searchHiddenSteps = []int{340, 666} //nolint:gochecknoglobals // a constant list
	// searchBravoSteps are the searches that found bravo's issues: the
	// open, labelled ones by comments, as charlie (341 and 667).
	searchBravoSteps = []int{341, 667} //nolint:gochecknoglobals // a constant list
	// searchLabelSteps are the label searches that found labels (343, 669).
	searchLabelSteps = []int{343, 669} //nolint:gochecknoglobals // a constant list
)

// causeSearchNodes is GitHub's search counting issues it then left out of the
// nodes.
const causeSearchNodes = "GitHub's GraphQL search counted issues and listed none of them"

func issueSearchDeclarations() []Declared {
	const (
		hidden   = "GitHub's search of the lab repository's issues found only bravo's first issue (#1, and #7 in the second version) for admin, though admin's bare issues (3 to 6 and 9 to 12) are read by issues/get and listed by GET /issues?filter=all as admin; the same issues its repository list left out (causeListHidden). It isn't search lag: the second version's search ran six minutes after the first's (15:26 against 15:20), after more issues were opened, and found bravo's new #7 besides #1. The twin finds every issue the viewer can read, so total_count is higher, the items begin with the newest of them, and each item after the first difference is another issue's. The unknowns are in the backlog idea issue-write-unknowns"
		assignee = "the issue bravo opened (#1, and #7 in the second version) carries the assignee the twin made at bravo's refused assignment of admin to #1 (040, and 380 in the second version): GitHub's still lists bravo alone (as in the sub-issue answers, card 097)"
		react    = "the issue bravo opened carries a reaction count that GitHub reads without the rocket of admin, whose reactions it hides (card 096's cause), where the twin counts it"
		labels   = "every label scores 1.0 and GitHub's order among them follows no rule the captures show: cap, which names cap-a-a, cap-b-a and cap-new-a, listed cap-new-a then cap-a-a (the third is on page two, not recorded; not by ID, creation or name), and the twin lists them by ID, ascending. The same three labels match, so total_count agrees; the page holds different ones"
		count    = "this repository's GraphQL issue count already leaves out charlie's issue #2 (Repository.issues' totalCount at 122 reads 6 where the twin reads 7), so the search's issueCount of 6 is the same count the twin makes 7 of"
		nodes    = "GitHub's search answered issueCount 6 with pageInfo.hasNextPage true and no nodes, so no endCursor, for a repository whose issues are all admin's, bravo's and charlie's: the same hidden-issue behaviour as the REST search, which left admin's out of its items and its total_count (340, 666), here left out of the nodes but kept in the count. The twin finds the issues the viewer can read, so it has five nodes and an endCursor; charlie's second search (156) found nothing too, as the twin does"
	)
	const rest, gql = scIssuesREST, scIssuesGraphQL
	return []Declared{
		{Cause: causeListHidden, Reason: hidden, Scenario: rest, Steps: searchHiddenSteps, Where: "body.items*|body.total_count|header link"},
		{Cause: causeBravoRefused, Reason: assignee, Scenario: rest, Steps: searchBravoSteps, Where: "body*assignee*"},
		{Cause: causeHiddenReactions, Reason: react, Scenario: rest, Steps: searchBravoSteps, Where: "body*reactions*", Kind: DivValue},
		{Cause: causeBestMatch, Reason: labels, Scenario: rest, Steps: searchLabelSteps, Where: "body.items*"},
		{Cause: causeFlagged, Reason: count, Scenario: gql, Steps: []int{155}, Where: "body.data.search.issueCount", Kind: DivValue},
		{Cause: causeSearchNodes, Reason: nodes, Scenario: gql, Steps: []int{155}, Where: "body.data.search.nodes*|body.data.search.pageInfo.endCursor"},
	}
}
