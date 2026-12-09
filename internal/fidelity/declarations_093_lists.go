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

func issueListDeclarations() []Declared {
	return []Declared{}
}
