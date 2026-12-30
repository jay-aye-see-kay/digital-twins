package agreement

import (
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Plain issues (card 092): REST's issues/get (card 089) against GraphQL's
// Repository.issue, for every plain issue the world has and a missing number, and an issue's labels
// the same way.

// missingIssue is a plain issue that doesn't exist: a number past the last.
const missingIssue = world.RepoAPI + "#999"

func issues(c cast) []string { return append(append([]string{}, c.issues...), missingIssue) }

// issueRoots is the GraphQL path to a plain issue subject, "owner/name#n".
func issueRoots(s string) (root, inner string) {
	repo, number, _ := strings.Cut(s, "#")
	return gqlRepoRoot(repo), "issue(number: " + number + ")"
}

// plainIssueCols are a plain issue's core fields, with REST's single GET
// names.
var plainIssueCols = append([]column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "full_id", rest: "id", gql: "fullDatabaseId", gqlMap: toNumber},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "number", rest: "number", gql: "number"},
	{name: "title", rest: "title", gql: "title"},
	{name: "body", rest: "body", gql: "body"},
	{name: "state", rest: "state", gql: "state", restMap: upper},
	{name: "state_reason", rest: "state_reason", gql: "stateReason", restMap: upper},
	{name: "closed", rest: "state", gql: "closed", restMap: isClosed},
	{name: "locked", rest: "locked", gql: "locked"},
	{name: "pinned comment", rest: "pinned_comment.id", gql: "pinnedIssueComment.issueComment.databaseId", absentIsNull: true},
	{name: "active_lock_reason", rest: "active_lock_reason", gql: "activeLockReason", restMap: lockReason},
	{name: "user", rest: "user.login", gql: "author.login"},
	{name: "author_association", rest: "author_association", gql: "authorAssociation"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "closed_at", rest: "closed_at", gql: "closedAt"},
	{name: "milestone", rest: "milestone.number", gql: "milestone.number"},
	{name: "milestone_title", rest: "milestone.title", gql: "milestone.title"},
	{name: "type", rest: "type.name", gql: "issueType.name"},
	{name: "type_id", rest: "type.node_id", gql: "issueType.id"},
	{name: "repo", rest: "repository_url", gql: "repository.nameWithOwner", restMap: repoOfURL},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "path", rest: "html_url", gql: "resourcePath", restMap: webPath},
	// Card 097: the summaries of its sub-issues and dependencies.
	{name: "sub_issues_total", rest: "sub_issues_summary.total", gql: "subIssuesSummary.total"},
	{name: "sub_issues_completed", rest: "sub_issues_summary.completed", gql: "subIssuesSummary.completed"},
	{name: "sub_issues_percent", rest: "sub_issues_summary.percent_completed", gql: "subIssuesSummary.percentCompleted"},
	{name: "blocked_by", rest: "issue_dependencies_summary.blocked_by", gql: "issueDependenciesSummary.blockedBy"},
	{name: "blocking", rest: "issue_dependencies_summary.blocking", gql: "issueDependenciesSummary.blocking"},
	{name: "total_blocked_by", rest: "issue_dependencies_summary.total_blocked_by", gql: "issueDependenciesSummary.totalBlockedBy"},
	{name: "total_blocking", rest: "issue_dependencies_summary.total_blocking", gql: "issueDependenciesSummary.totalBlocking"},
}, rollupCols...)

var plainIssueOnlyREST = []reasoned{
	{"url", "the API URL"},
	{"*_url", "API and web URLs GraphQL has no field for"},
	{"labels", "compared by the issue labels entity"},
	{"assignees", "compared by the issue assignees entity"},
	{"assignee", "the first assignee, 2022-11-28 only; compared through assignees"},
	{"comments", "the comments entity lists them, and the count is the list's length"},
	{"reactions", "compared as counts (rollupCols), and by the issue reactions entity"},
	{"closed_by", "GraphQL has no closer on an Issue (its ClosedEvent, compared by the issue timeline entity, does)"},
	{"timeline_url", "an API URL"},
	{"performed_via_github_app", "a documented constant: no App writes an issue (believed)"},
	{"pinned_comment", "compared by its ID; the issue comments entity compares each comment's pin"},
	{"issue_field_values", "issue fields are not modelled"},
	{"status", "the organisation's planning status, derived (docs/domain-issues.md); GraphQL has it through projects, not modelled"},
}

// repoOfURL reads REST's repository_url as GraphQL's nameWithOwner.
func repoOfURL(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !present || !ok {
		return v, present
	}
	_, repo, found := strings.Cut(s, "/repos/")
	if !found {
		return v, true
	}
	// The repository's own URL, or that of something in it.
	if parts := strings.SplitN(repo, "/", 3); len(parts) == 3 {
		repo = parts[0] + "/" + parts[1]
	}
	return repo, true
}

// pullRequestsRESTOnly drops the pull requests from REST's issue list, which
// has them as issues (the API's, with a PR_ node ID), where GraphQL's
// Repository.issues lists plain issues only.
var pullRequestsRESTOnly = difference{
	reason: "REST's issue list has pull requests too, as issues; GraphQL's Repository.issues lists plain issues only (card 093).",
	reconcile: func(_ situation, rest, _ *result) bool {
		kept := rest.rows[:0:0]
		for _, r := range rest.rows {
			if id, _ := r["node_id"].(string); strings.HasPrefix(id, "PR_") {
				continue
			}
			kept = append(kept, r)
		}
		dropped := len(kept) != len(rest.rows)
		rest.rows = kept
		return dropped
	},
}

// bodyNullIsEmptyIssue is bodyNullIsEmpty for a plain issue.
var bodyNullIsEmptyIssue = difference{
	reason: "A plain issue without a body has body null on REST and \"\" on GraphQL, whose body is non-null.",
	reconcile: func(_ situation, rest, gql *result) bool {
		return eachRow(rest, gql, func(r, g fact) bool {
			if v, ok := r["body"]; ok && v == nil && g["body"] == "" {
				r["body"] = ""
				return true
			}
			return false
		})
	},
}

func plainIssueEntities() []entity {
	labels := entity{
		name: "issue labels", shard: shardIssues, ops: []string{"issues/get"}, nodeType: "Label", gqlCovers: []string{"Issue.labels"},
		columns: labelCols, subjects: issues,
		restOnly: []reasoned{
			{"id", "GraphQL's Label has no databaseId"}, {"url", "the API URL"},
			{"archived_at", "documented constant: nothing archives a label"},
			{"archived_by", "documented constant: nothing archives a label"},
		},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restList(c, v, issueREST(s, ""), "labels", labelCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := issueRoots(s)
			return gqlManyIn(c, v, connection{root: root, field: "labels"}, inner, labelCols)
		},
	}
	// Card 093: REST's list holds pull requests too (it always has: the API
	// treats them as issues), where GraphQL's Repository.issues is plain
	// issues only.
	repoIssues := entity{
		name: "repository plain issues", shard: shardIssues, ops: []string{"issues/list-for-repo"}, nodeType: "Issue", gqlCovers: []string{"Repository.issues"},
		columns: plainIssueCols, subjects: repos,
		restOnly: slices.Concat(plainIssueOnlyREST, []reasoned{
			{"pull_request", "only a pull request's issue has it, and those rows are dropped (pullRequestsRESTOnly)"},
			{"draft", "only a pull request's issue has it, and those rows are dropped (pullRequestsRESTOnly)"},
		}),
		variants: []variant{
			{name: "REST's default (open, newest first)", rest: "", gql: "states: [OPEN], orderBy: {field: CREATED_AT, direction: DESC}"},
			{name: "every state, oldest first", rest: "state=all&direction=asc"},
			{name: "closed", rest: "state=closed&direction=asc", gql: "states: [CLOSED]"},
			{name: "updated asc", rest: "state=all&sort=updated&direction=asc", gql: "orderBy: {field: UPDATED_AT, direction: ASC}"},
			{name: "updated desc", rest: "state=all&sort=updated", gql: "orderBy: {field: UPDATED_AT, direction: DESC}"},
			{name: "comments desc", rest: "state=all&sort=comments", gql: "orderBy: {field: COMMENTS, direction: DESC}"},
			{name: "comments asc", rest: "state=all&sort=comments&direction=asc", gql: "orderBy: {field: COMMENTS, direction: ASC}"},
			{name: "created by dana", rest: "state=all&creator=dana", gql: "filterBy: {createdBy: \"dana\"}"},
			{name: "assigned to bob", rest: "state=all&assignee=bob", gql: "filterBy: {assignee: \"bob\"}"},
			{name: "labelled bug", rest: "state=all&labels=bug", gql: "filterBy: {labels: [\"bug\"]}"},
		},
		rest: func(c *client, v world.Viewer, s string, vr variant) result {
			return restMany(c, v, "/repos/"+s+"/issues?"+vr.rest, plainIssueCols)
		},
		graphql: func(c *client, v world.Viewer, s string, vr variant) result {
			return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "issues", args: vr.gql}, plainIssueCols)
		},
		differences: []difference{pullRequestsRESTOnly, bodyNullIsEmptyIssue},
	}
	return []entity{
		issueCommentsEntity(),
		{
			name: "issue", shard: shardIssues, ops: []string{"issues/get"}, nodeType: "Issue", gqlCovers: []string{"Repository.issue"},
			columns: plainIssueCols, restOnly: plainIssueOnlyREST, subjects: issues,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, issueREST(s, ""), plainIssueCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				root, inner := issueRoots(s)
				return gqlIn(c, v, root, inner, plainIssueCols)
			},
			differences: []difference{bodyNullIsEmptyIssue},
		},
		labels,
		repoIssues,
	}
}

// issueCommentsEntity is card 094's: a plain issue's comments, REST's list
// against Issue.comments.
func issueCommentsEntity() entity {
	return entity{
		name: "issue comments", shard: shardIssues, ops: []string{"issues/list-comments"}, nodeType: "IssueComment", gqlCovers: []string{"Issue.comments"},
		columns: plainIssueCommentCols, subjects: issues, restOnly: commentOnlyREST,
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			return restMany(c, v, issueREST(s, "/comments"), plainIssueCommentCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			root, inner := issueRoots(s)
			return gqlManyIn(c, v, connection{root: root, field: "comments"}, inner, plainIssueCommentCols)
		},
	}
}
