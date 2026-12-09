package fidelity

import "slices"

// Card 093 implemented the issue lists: their steps in issues-rest and
// issues-graphql are left out of card 050's scenario-wide cause and compared.

// issueListRESTSteps are issues-rest's list steps, in both versions: the
// repository's list (states, sorts, filters, paging) and the lists across
// repositories (GET /issues, /user/issues, /orgs/{org}/issues). The search
// steps after them are card 098's.
var issueListRESTSteps = slices.Concat( //nolint:gochecknoglobals // a constant list
	stepRange(285, 315), stepRange(317, 318), stepRange(328, 338),
	stepRange(615, 643), []int{645}, stepRange(654, 664),
)

// causeListHidden is GitHub's issue lists leaving out issues the twin lists,
// with no cause the captures show: the repository's REST list in
// issues-rest held only the issue bravo opened with labels, an assignee and
// a milestone (#1, and #7 in the second version) for every viewer, admin
// included, and not admin's bare issues (3 to 6 and 9 to 12) or charlie's;
// its open_issues count left them out; and bravo's lists across
// repositories (GET /issues, the organisation's) left out admin's issues,
// which admin's own showed. The twin lists every issue the viewer can read
// (as GitHub's issues/get and GraphQL do), so the lab repository's lists
// differ in which issues they hold, and every value after the first
// difference is another issue's.
const causeListHidden = "GitHub's issue lists left out issues the twin lists (admin's, and charlie's flagged ones), for no reason the captures show"

func issueListDeclarations() []Declared {
	const (
		hidden = "GitHub's REST lists of the lab repository held fewer issues than it has: GET /repos/{o}/{r}/issues listed only bravo's first issue (#1, #7), for every viewer admin included, though admin's bare issues (3 to 6, 9 to 12) are listed by GET /issues?filter=all as admin and read by issues/get; bravo's lists across repositories left admin's issues out as well. The twin lists every issue the viewer can read, so each item after the first difference is another issue's, and the repository's open_issues counts GitHub's visible issues only. The unknowns are in the backlog idea issue-write-unknowns"
	)
	return []Declared{
		{Cause: causeListHidden, Reason: hidden, Scenario: scIssuesREST, Steps: issueListRESTSteps, Where: WhereItems},
		// How many pages there are, and whether a weak ETag is sent for a
		// page of rows, follow from how many issues the list holds.
		{Cause: causeListHidden, Reason: hidden, Scenario: scIssuesREST, Steps: issueListRESTSteps, Where: "header link|header etag"},
	}
}
