package fidelity

// Card 097 implemented an issue's sub-issues, its parent and its
// dependencies over REST and GraphQL, the summaries of both on an issue, and
// pins over GraphQL: their steps in issues-rest and issues-graphql are left
// out of card 050's scenario-wide cause and compared. What is left of them
// is declared below.

// linkRESTSteps are issues-rest's sub-issue and dependency steps, in both
// versions: the adds, refusals, lists, parent reads, reprioritising and
// removals.
var linkRESTSteps = append(stepRange(222, 244), stepRange(558, 578)...) //nolint:gochecknoglobals // a constant list

// linkRequests are the requests of card 097's operations, wherever a
// scenario sends them.
const linkRequests = "* /repos/*/issues/*/sub_issue|* /repos/*/issues/*/sub_issues*|GET /repos/*/issues/*/parent|* /repos/*/issues/*/dependencies*"

// causeRepoUpdated is the one move of the lab repository's updated_at that no
// write explains.
const causeRepoUpdated = "GitHub moved the lab repository's updated_at once, with no write that bumps it (issues-rest 569)"

func linkDeclarations() []Declared {
	const (
		parent = "the sub-issue and dependency answers carry the issue they are about, whose assignee is the one the twin made at bravo's refused assignment of admin to issue #1 (040, and 380 in the second version): GitHub's still lists bravo alone, so each of these reads shows the twin's admin as well"
		count  = "these answers carry the issue's repository, whose open_issues counts the issues GitHub lists to a reader (the same hidden ones as the lists': admin's bare issues, 3 to 6 and 9 to 12, which this repository's lists left out), where the twin counts every open issue"
		size   = "a repository's size is GitHub's storage on disk (the lab repository reads 0, the twin's bytes round up to 1): declared for the repository an issue carries as for the repository itself"
		closed = "bravo's close of admin's issue was refused by GitHub, 404 (062, and 402 in the second version), where the twin closes it: the sub-issue that bravo's close left open (#6, #12) reads closed in the twin's lists and counts as completed in its parent's summary, with the state, close time, reason, planning status and update time that follow from it"
		count2 = "the answers carry issue #3's (and #9's) comments count, which GitHub reads 0 because it leaves admin's comments out of counts (card 094's cause), where the twin counts the two of them"
		react  = "the answers carry the issue bravo opened (#1, #7), whose reactions GitHub reads without the rocket of admin, whose reactions it hides (card 096's cause), where the twin counts it"
		stamp  = "the second version's remove-sub-issue answer (569) is the first to show the lab repository's updated_at moved, 3 s before its Date (15:25:15), and every later read shows it; no write of the capture bumps a repository's updated_at (the same writes in the first version, 222 to 236, left it), so the twin's stays at its creation"
	)
	return []Declared{
		{Cause: causeBravoRefused, Reason: parent, Scenario: scIssuesREST, Steps: linkRESTSteps, Where: "body*assignee*"},
		{Cause: causeBravoRefused, Reason: closed, Scenario: scIssuesREST, Steps: linkRESTSteps, Where: "body.sub_issues_summary.completed|body.sub_issues_summary.percent_completed|body[*].state|body[*].closed_at|body[*].state_reason|body[*].status*|body[*].updated_at"},
		{Cause: causeHiddenAccounts, Reason: count2, Scenario: scIssuesREST, Steps: linkRESTSteps, Where: "body.comments|body[*].comments", Kind: DivValue},
		{Cause: causeHiddenReactions, Reason: react, Scenario: scIssuesREST, Steps: linkRESTSteps, Where: "body*reactions*", Kind: DivValue},
		{Cause: causeListHidden, Reason: count, Scenario: scIssuesREST, Steps: linkRESTSteps, Where: "body*repository.open_issues*", Kind: DivValue},
		{Cause: causeStorageSize, Reason: size, Scenario: scIssuesREST, Steps: linkRESTSteps, Where: "body*repository.size", Kind: DivValue},
		{Cause: causeRepoUpdated, Reason: stamp, Scenario: scIssuesREST, Steps: []int{569}, Where: "body.repository.updated_at", Kind: DivOrder},
	}
}
