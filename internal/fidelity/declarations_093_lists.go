package fidelity

import "slices"

// Card 093 implemented the issue lists: a repository's over REST and
// GraphQL, those across repositories over REST, and GraphQL's User.issues,
// Label.issues, Milestone.issues and IssueType.issues. Their steps in
// issues-rest and issues-graphql are left out of card 050's scenario-wide
// cause and compared, and what is left of them is declared here.

// issueListRESTSteps are issues-rest's list steps, in both versions: the
// repository's list with its filters, sorts and pages, and the lists across
// repositories.
var issueListRESTSteps = slices.Concat( //nolint:gochecknoglobals // a constant list
	stepRange(285, 315), stepRange(317, 318), stepRange(328, 338),
	stepRange(615, 643), []int{645}, stepRange(654, 664),
)

// issueListGraphQLSteps are issues-graphql's: Repository.issues as each
// viewer and with each argument, and viewer.issues.
var issueListGraphQLSteps = slices.Concat(stepRange(122, 141), []int{157}) //nolint:gochecknoglobals // a constant list

// Causes only issue lists show.
const (
	causeHiddenIssues = "GitHub hides some authors' issues from its issue lists"
	causeLabLeftovers = "the lab's organisation holds pull requests other scenarios left open"
)

// The REST list steps whose items pair off wrongly, because GitHub's list
// leaves out an issue the twin's has, or the reverse: they're declared whole.
var (
	issueListMisaligned = []int{306, 317, 318, 328, 329, 336, 624, 635, 645, 654, 655, 662} //nolint:gochecknoglobals // a constant list
	issueListOrgOthers  = []int{337, 663}                                                   //nolint:gochecknoglobals // a constant list
)

func issueListDeclarations() []Declared {
	const (
		hidden = "in issues-rest GitHub's repository list leaves out every issue ghtwin-admin (#3 to #6, #9 to #12) and the flagged ghtwin-charlie (#2, #8) opened, for every viewer, admin and charlie included; the lists across repositories show admin's issues to admin only, and charlie's to no one, and the repository's open_issues counts neither. issues-graphql, 8 minutes earlier, listed admin's issues to everyone, so this is believed to be GitHub's spam filter acting on admin's run of creates mid-capture (charlie's: card 050's flagged account). The twin hides no one, so its lists hold these too: where GitHub's list then has an item the twin's page doesn't, or none (a page of 3 and its second page, whose ETag and Link follow, a filter, or the twin's own value from a write another card implements), the items pair off wrongly and the step is declared whole"
		others = "bravo's list of the organisation's issues (337, 663) holds #12 to #15 of sandbox-a, the pull requests graphql-shape opened and left open on GitHub; a scenario replays on its own twin, where they don't exist. Admin's issues are left out as in the rest (hidden)"
		later  = "#1's and #7's assignees, labels, comment count and updated_at come from writes earlier in issues-rest that other cards implement (assignees and labels card 095, comments card 094), which card 050's cause covers at those steps; section b's repository updated_at moved with one of them (believed)"
		tie    = "bravo's labels=bug list sorted by comments holds #1 and #7 with 3 comments each: GitHub gives #1 first here and #7 first in the repository's list of both directions (623, 624), so its order among equal counts follows no rule; the twin breaks the tie by number, descending"
		size   = "the repository object each item of a list across repositories carries: its size is GitHub's storage on disk, which the twin derives from its files' bytes (declarations.go's repository size)"
	)
	const (
		laterFields = "body[*].assignee|body[*].assignee.*|body[*].assignees*|body[*].labels*|body[*].comments|body[*].updated_at|body[*].repository.updated_at"
		openIssues  = "body[*].repository.open_issues|body[*].repository.open_issues_count"
		inList      = "body.data.repository.issues.*|body.data.viewer.issues.*"
	)
	const (
		milestone = "the milestone the issue steps start from isn't created (card 092's declaration): bravo's #1 is never created, so the twin's issues are numbered one lower and every list lacks #1, and charlie's #2 holds #1's place (state, title, updatedAt); the filters by bravo find nothing"
	)
	rest := scIssuesREST
	return []Declared{
		{Cause: causeLabLeftovers, Reason: others, Scenario: rest, Steps: issueListOrgOthers},
		{Cause: causeHiddenIssues, Reason: hidden, Scenario: rest, Steps: issueListMisaligned},
		{Cause: causeM2, Reason: later, Scenario: rest, Steps: issueListRESTSteps, Where: laterFields},
		{Cause: causeCountTie, Reason: tie, Scenario: rest, Steps: []int{658}},
		{Cause: causeHiddenIssues, Reason: hidden, Scenario: rest, Steps: issueListRESTSteps, Where: "body[*]", Kind: DivExtra},
		{Cause: causeHiddenIssues, Reason: hidden, Scenario: rest, Steps: issueListRESTSteps, Where: openIssues, Kind: DivValue},
		{Cause: causeStorageSize, Reason: size, Scenario: rest, Steps: issueListRESTSteps, Where: "body[*].repository.size", Kind: DivValue},
		{Cause: causeMilestoneBind, Reason: milestone, Scenario: scIssuesGraphQL, Steps: issueListGraphQLSteps, Where: inList},
	}
}
