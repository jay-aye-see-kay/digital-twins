package agreement

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Milestones and an issue's label list (card 095): REST's milestones (the
// list, and one by number) against GraphQL's Repository.milestones and
// Repository.milestone, and REST's list of an issue's labels against
// Issue.labels.

// missingMilestone is a milestone that doesn't exist: a number past the last.
const missingMilestone = world.RepoAPI + "#999"

func milestones(c cast) []string {
	return append(append([]string{}, c.milestones...), missingMilestone)
}

// milestoneCols are a milestone's fields in both APIs. GraphQL's has no
// database ID, and its state is upper case.
var milestoneCols = []column{
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "number", rest: "number", gql: "number"},
	{name: "title", rest: "title", gql: "title"},
	{name: "description", rest: "description", gql: "description"},
	{name: "state", rest: "state", gql: "state", restMap: upper},
	{name: "closed", rest: "state", gql: "closed", restMap: isClosed},
	{name: "creator", rest: "creator.login", gql: "creator.login"},
	{name: "open_issues", rest: "open_issues", gql: "openIssueCount"},
	{name: "closed_issues", rest: "closed_issues", gql: "closedIssueCount"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "closed_at", rest: "closed_at", gql: "closedAt"},
	{name: "due_on", rest: "due_on", gql: "dueOn"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
}

var milestoneOnlyREST = []reasoned{
	{"id", "GraphQL's Milestone has no databaseId"},
	{"url", "the API URL"},
	{"labels_url", "an API URL"},
}

// milestoneRoots is the GraphQL path to a milestone subject, "owner/name#n".
func milestoneRoots(s string) (root, inner string) {
	repo, number, _ := strings.Cut(s, "#")
	return gqlRepoRoot(repo), "milestone(number: " + number + ")"
}

// milestoneREST is the REST path of a milestone subject.
func milestoneREST(s, suffix string) string {
	repo, number, _ := strings.Cut(s, "#")
	return fmt.Sprintf("/repos/%s/milestones/%s%s", repo, number, suffix)
}

// issueLabelsListViewers leaves out the anonymous caller: GitHub answers an
// anonymous GET of an issue's labels 422, on a public repository too
// (captured: issues-rest 144), where GraphQL's stand-in, a non-member, reads
// them; rest's own tests have the 422.
func issueLabelsListViewers(v world.Viewer) bool { return v.Login != "" }

func milestoneEntities() []entity {
	return []entity{
		{
			name: "repository milestones", shard: shardIssues, ops: []string{"issues/list-milestones"}, nodeType: "Milestone", gqlCovers: []string{"Repository.milestones"},
			columns: milestoneCols, restOnly: milestoneOnlyREST, subjects: repos,
			variants: []variant{
				{name: "every state by due date", rest: "state=all", gql: "states: [OPEN, CLOSED], orderBy: {field: DUE_DATE, direction: ASC}"},
				{name: "open (REST's default)", rest: "", gql: "states: [OPEN], orderBy: {field: DUE_DATE, direction: ASC}"},
				{name: "closed, latest due first", rest: "state=closed&direction=desc", gql: "states: [CLOSED], orderBy: {field: DUE_DATE, direction: DESC}"},
			},
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restMany(c, v, "/repos/"+s+"/milestones?"+vr.rest, milestoneCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "milestones", args: vr.gql}, milestoneCols)
			},
		},
		{
			name: "milestone", shard: shardIssues, ops: []string{"issues/get-milestone"}, nodeType: "Milestone", gqlCovers: []string{"Repository.milestone"},
			columns: milestoneCols, restOnly: milestoneOnlyREST, subjects: milestones,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, milestoneREST(s, ""), milestoneCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				root, inner := milestoneRoots(s)
				return gqlIn(c, v, root, inner, milestoneCols)
			},
		},
		{
			name: "labels of an issue, listed", shard: shardIssues, ops: []string{"issues/list-labels-on-issue"}, nodeType: "Label",
			columns: labelCols, subjects: issues, viewers: issueLabelsListViewers,
			restOnly: []reasoned{
				{"id", "GraphQL's Label has no databaseId"}, {"url", "the API URL"},
				{"archived_at", "documented constant: nothing archives a label"},
				{"archived_by", "documented constant: nothing archives a label"},
			},
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, issueREST(s, "/labels"), labelCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				root, inner := issueRoots(s)
				return gqlManyIn(c, v, connection{root: root, field: "labels"}, inner, labelCols)
			},
		},
	}
}
