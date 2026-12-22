package agreement

import (
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Sub-issues and dependencies on plain issues (card 097): an issue's
// sub-issues, and the issues that block it and that it blocks, REST's lists
// against Issue.subIssues, blockedBy and blocking. The summaries of both are
// columns of the plain issue entities (plainIssueCols), and the writes test
// (writes_issue_links_test.go) reads the parent and the pins both ways.

// issueNumberOfURL reads REST's parent_issue_url as the parent's number,
// GraphQL's parent.number.
func issueNumberOfURL(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !present || !ok {
		return nil, present
	}
	_, n, found := strings.Cut(s, "/issues/")
	if !found {
		return v, true
	}
	return toNumber(n), true
}

// linkCols are a sub-issue's: the plain issue's, and its parent (REST's list
// sends it as a URL, only for a sub-issues list).
var linkCols = append(slices.Clone(plainIssueCols), column{name: "parent", rest: "parent_issue_url", gql: "parent.number", restMap: issueNumberOfURL, absentIsNull: true})

// linkOnlyREST are the keys a linked issue has that GraphQL doesn't.
var linkOnlyREST = slices.Concat(plainIssueOnlyREST, []reasoned{
	{"repository", "the issue's repository, which every link answer carries; GraphQL's repository is the issue's own column"},
})

// optionalDifference is d where the base world needn't show it: the lists
// of linked issues are empty there, and the writes test links some.
func optionalDifference(d difference) difference {
	d.optional = true
	return d
}

// anonymousListsEmpty is the declared difference for the anonymous caller:
// REST's lists of an issue's sub-issues and dependencies are empty for it
// (captured: issues-rest 227 and 239) where GraphQL's stand-in, a non-member,
// reads them.
var anonymousListsEmpty = difference{
	optional: true, // the base world links no issues: the writes test shows it
	reason:   "REST's lists of an issue's sub-issues and dependencies are empty for an anonymous caller, whatever the issue has (captured: issues-rest 227 and 239); GraphQL's stand-in for it, a non-member, lists what it can read.",
	reconcile: func(x situation, rest, gql *result) bool {
		if x.viewer.Login != "" || rest.outcome != answered || gql.outcome != answered || len(rest.rows) != 0 || len(gql.rows) == 0 {
			return false
		}
		gql.rows = gql.rows[:0]
		return true
	},
}

func linkEntity(name, op, field, covers string, cols []column) entity {
	return entity{
		name: name, shard: shardIssues, ops: []string{op}, nodeType: "Issue", gqlCovers: []string{covers},
		columns: cols, subjects: issues, restOnly: linkOnlyREST,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, issueREST(s, "/"+field), cols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := issueRoots(s)
			return gqlManyIn(c, v, connection{root: root, field: gqlLinkField[field]}, inner, cols)
		},
		differences: []difference{optionalDifference(bodyNullIsEmptyIssue), anonymousListsEmpty},
	}
}

// gqlLinkField is the connection each REST list is.
var gqlLinkField = map[string]string{
	"sub_issues":              "subIssues",
	"dependencies/blocked_by": "blockedBy",
	"dependencies/blocking":   "blocking",
}

func linkEntities() []entity {
	return []entity{
		linkEntity("issue sub-issues", "issues/list-sub-issues", "sub_issues", "Issue.subIssues", linkCols),
		// A dependency list's items have no parent_issue_url, whatever they are.
		linkEntity("issue blocked by", "issues/list-dependencies-blocked-by", "dependencies/blocked_by", "Issue.blockedBy", plainIssueCols),
		linkEntity("issue blocking", "issues/list-dependencies-blocking", "dependencies/blocking", "Issue.blocking", plainIssueCols),
	}
}
