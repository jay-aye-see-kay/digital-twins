package hidden

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

// linksQuery is each link that a public issue or pull request has.
const linksQuery = `{ repository(owner: "acme", name: "front") {
	issue(number: 1) { subIssues(first: 5) { totalCount } blockedBy(first: 5) { totalCount } blocking(first: 5) { totalCount } closedByPullRequestsReferences(first: 5) { totalCount } }
	child: issue(number: 3) { parent { title } }
	closes: pullRequest(number: 14) { closingIssuesReferences(first: 5) { totalCount } }
	moved: issue(number: 9) { timelineItems(first: 5, itemTypes: [CLOSED_EVENT]) { nodes { ... on ClosedEvent { duplicateOf { __typename } } } } } } }`

// TestLinksByPermission: what links a public issue to private ones is shown to whom the
// permission shows those, and to the rest as if they weren't there: listed, counted and
// titled alike, over both APIs. The summaries count every link, whoever asks (believed:
// docs/domain-issues.md#sub-issues-dependencies-and-pins).
func TestLinksByPermission(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	list := func(token, path string) int {
		t.Helper()
		r := l.send(http.MethodGet, path, token, "")
		if r.status != http.StatusOK {
			t.Fatalf("%s as %s: %d %s", path, token, r.status, r.body)
		}
		return len(items(parsed(t, r.body)))
	}
	search := func(token, q string) string {
		t.Helper()
		return at(parsed(t, l.send(http.MethodGet, "/search/issues?q="+url.QueryEscape(q), token, "").body), "total_count")
	}
	for token, want := range map[string]string{
		// Three sub-issues, two that block it, one that it blocks, two pull requests that close
		// it; its parent; the two that the other's closes; the original of a duplicate; and what
		// a search of the private words finds, issues and pull requests, over each API.
		reaching(nothing): "REST 1 1 0 404, GraphQL 1 1 0 0 <nil> 1 <nil>, search 0 0 0 0",
		blind(issues):     "REST 1 1 0 404, GraphQL 1 1 0 0 <nil> 1 <nil>, search 0 0 0 0",
		reaching(checks):  "REST 1 1 0 404, GraphQL 1 1 0 0 <nil> 1 <nil>, search 0 0 0 0",
		reaching(issues):  "REST 3 2 1 200, GraphQL 3 2 1 0 zqissuetitle again 2 Issue, search 21 6 21 0",
		reaching(pulls):   "REST 1 1 0 404, GraphQL 1 1 0 2 <nil> 1 <nil>, search 0 6 0 6",
		owner:             "REST 3 2 1 200, GraphQL 3 2 1 2 zqissuetitle again 2 Issue, search 21 6 21 6",
	} {
		const one = "/repos/" + front + "/issues/1"
		got := fmt.Sprintf("REST %d %d %d %d", list(token, one+"/sub_issues"), list(token, one+"/dependencies/blocked_by"), list(token, one+"/dependencies/blocking"),
			l.send(http.MethodGet, "/repos/"+front+"/issues/3/parent", token, "").status)
		r := l.graph(token, linksQuery)
		is := func(path ...string) string { return at(r, append([]string{"data", "repository"}, path...)...) }
		got += fmt.Sprintf(", GraphQL %s %s %s %s %s %s %s", is("issue", "subIssues", "totalCount"), is("issue", "blockedBy", "totalCount"), is("issue", "blocking", "totalCount"),
			is("issue", "closedByPullRequestsReferences", "totalCount"), orNil(is("child", "parent", "title")), is("closes", "closingIssuesReferences", "totalCount"),
			orNil(is("moved", "timelineItems", "nodes", "0", "duplicateOf", "__typename")))
		found := func(q string) string {
			return at(l.graph(token, fmt.Sprintf(`{ search(type: ISSUE, first: 0, query: %q) { issueCount } }`, q)), "data", "search", "issueCount")
		}
		got += fmt.Sprintf(", search %s %s %s %s", search(token, "zqissuetitle"), search(token, "zqpulltitle"), found("zqissuetitle"), found("zqpulltitle"))
		if got != want {
			t.Errorf("as %s:\n%s\nwant\n%s", token, got, want)
		}
	}
}

// orNil is a null as itself.
func orNil(s string) string {
	if s == "" {
		return "<nil>"
	}
	return s
}

func parsed(t *testing.T, body string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return v
}

// graph is GraphQL's answer to a query.
func (l *lab) graph(token, query string) any {
	l.t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		l.t.Fatal(err)
	}
	r := l.send(http.MethodPost, "/graphql", token, string(body))
	if r.status != http.StatusOK {
		l.t.Fatalf("%s: %d %s", query, r.status, r.body)
	}
	return parsed(l.t, r.body)
}

// TestTypesIssuesByPermission: an issue type of a public repository lists the issues of any
// repository of the organisation that is named, and refuses a private one's, count and all,
// to a token without issues, as that repository does.
func TestTypesIssuesByPermission(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	ask := func(token, repo string) string {
		t.Helper()
		id := at(l.act(http.MethodGet, "/repos/"+repo, ""), "node_id")
		r := l.graph(token, fmt.Sprintf(`{ repository(owner: "acme", name: "front") { issueType(name: "Bug") { issues(first: 5, repositoryId: %q) { totalCount } } } }`, id))
		return at(r, "data", "repository", "issueType", "issues", "totalCount") + at(r, "errors", "0", "type")
	}
	for _, c := range []struct{ token, repo, want string }{
		{reaching(nothing), front, "0"},
		{reaching(nothing), vault, "FORBIDDEN"},
		{reaching(pulls), vault, "FORBIDDEN"},
		{reaching(issues), vault, "1"},
		{blind(issues), vault, "NOT_FOUND"},
	} {
		if got := ask(c.token, c.repo); got != c.want {
			t.Errorf("%s of %s: %s, want %s", c.token, c.repo, got, c.want)
		}
	}
}
