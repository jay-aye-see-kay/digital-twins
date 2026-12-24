package agreement

// issueRESTUnmatched are the issue domain's lines of restUnmatched
// (coverage_test.go).
var issueRESTUnmatched = []reasoned{
	// card 099
	{"issues/list-events", "an issue's events as REST's event objects; GraphQL serves them as timeline items, which the issue timeline entity compares as the timeline's (REST's timeline holds the same events); tested by TestIssueEvents in internal/github/rest"},
	{"issues/get-event", "one event with its issue: no GraphQL field reads one event by its REST ID (the issue timeline entity compares the events of an issue)"},
	{"issues/list-events-for-repo", "a repository's events across issues: GraphQL has no such connection (tested by TestIssueEvents in internal/github/rest)"},
	// card 097
	{"issues/get-parent", "one issue, 404 \"No parent issue found\" without a parent, where GraphQL's Issue.parent is null; the sub-issues entity compares the parent of every sub-issue (parent_issue_url against parent.number) and TestSubIssueWritesReadBackAcrossAPIs reads it both ways"},
	// card 096
	{"issues/check-user-can-be-assigned", "a status with no body (204 or 404); it reads the assignable users the assignable users entity compares, by login (TestAssigneeChecks in internal/github/rest)"},
	{"issues/check-user-can-be-assigned-to-issue", "a status with no body (204, or 404 with its own message); the same users for an issue that exists (TestAssigneeChecks in internal/github/rest)"},
	// card 095
	{"issues/list-labels-for-milestone", "GraphQL has no list of the labels of a milestone's issues: tested by TestMilestoneLabels in internal/github/rest"},
	// card 093
	{"issues/list", "GraphQL has no list across the repositories of an organisation or of a viewer's: its User.issues is the issues the user wrote in every repository the viewer can read, where REST's covers the repositories the viewer owns or belongs to and lists pull requests too, so the repository list entity compares the rows and the filters, and the scope is tested by TestIssueListsFilters and TestIssueListsHavePullRequestsAndRepositories in internal/github/rest"},
	{"issues/list-for-authenticated-user", "as issues/list, for the repositories the viewer owns or has a direct grant on; tested by TestUserIssuesAreOwnedAndDirectRepositories in internal/github/rest"},
	{"issues/list-for-org", "GraphQL has no list of an organisation's issues; its rows are the repository list entity's and its members-only 404, page links and type filter are tested by TestOrgIssuesAreForMembers and TestIssueListsByType in internal/github/rest"},
	// card 098
	{"search/issues-and-pull-requests", "the rows are the issue and pull request entities' (REST's issue list body, less closed_by, with score) and the query, the qualifiers, the sorts, the pages, who finds what and the search delay are tested by TestSearchIssues* in internal/github/rest; GraphQL's Query.search reads the same query, and TestSearchIssues* in internal/github/graphql test it"},
	{"search/labels", "GraphQL has no label search (a repository's labels are the label entities'); the label rows are the repository labels entity's with score, and the query, the sorts, the pages and the 422 and 404 are tested by TestSearchLabels in internal/github/rest"},
	// card 090
	{"users/list-issue-types-for-authenticated-user", "403 to every user (captured); GraphQL's User.issueTypes is not implemented, its answer not recorded; tested by TestIssueTypesREST in internal/github/rest"},
}

// issueGQLUnmatched are the issue domain's lines of gqlUnmatched
// (coverage_test.go).
var issueGQLUnmatched = []reasoned{
	// card 098
	{"Query.search", "search(type: REPOSITORY) and (type: USER) are the search repositories and search users entities'; search(type: ISSUE) is over issues and pull requests: the nodes are the issue and pull request entities' (Repository.issues and pullRequests read the same rows), and the query, the sorts, the position cursors, the counts and the search delay are tested by TestSearchIssues* in internal/github/graphql; REST's GET /search/issues reads the same query"},
	{"SearchResultItemConnection.issueCount", "search's own connection; tested by TestSearchIssues in internal/github/graphql"},
	{"SearchResultItemConnection.issueSearchType", "search's own connection; tested by TestSearchIssues in internal/github/graphql"},
	{"SearchResultItemConnection.lexicalFallbackReason", "search's own connection; null for a lexical search (TestSearchIssuesRefusals in internal/github/graphql)"},
	{"SearchResultItemConnection.codeCount", "0 for a search of issues (believed); TestSearchIssuesRefusals in internal/github/graphql"},
	{"SearchResultItemConnection.discussionCount", "0 for a search of issues (believed); TestSearchIssuesRefusals in internal/github/graphql"},
	{"SearchResultItemConnection.repositoryCount", "0 for a search of issues (believed; TestSearchIssuesRefusals in internal/github/graphql); the search repositories entity checks it against the rows"},
	{"SearchResultItemConnection.userCount", "0 for a search of issues (believed; TestSearchIssuesRefusals in internal/github/graphql); the search users entity checks it against the rows"},
	{"SearchResultItemConnection.wikiCount", "0 for a search of issues (believed); TestSearchIssuesRefusals in internal/github/graphql"},
	{"SearchResultItemConnection.nodes", "search's own connection; tested by TestSearchIssues in internal/github/graphql"},
	{"SearchResultItemConnection.edges", "search's own connection; tested by TestSearchIssuesPages in internal/github/graphql"},
	{"SearchResultItemConnection.pageInfo", "search's own connection; tested by TestSearchIssuesPages in internal/github/graphql"},
	{"SearchResultItemEdge.cursor", "search's position cursors; tested by TestSearchIssuesPages in internal/github/graphql"},
	{"SearchResultItemEdge.node", "the node of the same row; tested by TestSearchIssues in internal/github/graphql"},
	// card 097
	{"Repository.pinnedIssues", "GraphQL only: REST has no pinned issues (GitHub's REST has no pin operation); TestSubIssueWritesReadBackAcrossAPIs reads it after each pin, and it is tested in internal/github/graphql"},
	{"Issue.isPinned", "GraphQL only: REST has no pinned issues; compared with Repository.pinnedIssues by TestSubIssueWritesReadBackAcrossAPIs"},
	// card 095
	{"Repository.label", "the by-name read of one row of the labels the repository labels entities compare: tested by TestRepositoryLabelByName in internal/github/graphql"},
	// card 094
	{"User.issueComments", "the comments a user wrote in the repositories the viewer can read: REST has no list of a user's comments, so the rows are the issue comments entities' and the connection is tested by TestIssueCommentReads in internal/github/graphql"},
	// card 093
	{"User.issues", "the issues a user wrote in the repositories the viewer can read: REST's lists across repositories cover only the viewer's own repositories, and pull requests too, so the rows are the repository issues entity's and the connection is tested by TestUserIssues in internal/github/graphql"},
	// card 092
	{"Repository.issueOrPullRequest", "GraphQL only: Repository.issue or pullRequest through a union, whose members the issue and pull request entities compare; tested in internal/github/graphql"},
	// card 090
	{"Repository.issueType", "GraphQL only: one of the repository's issue types by name (any case), which the repository issue types entity compares; tested by TestIssueTypesGraphQL in internal/github/graphql"},
}
