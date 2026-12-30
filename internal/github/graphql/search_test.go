package graphql

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// search(type: ISSUE) (card 098) on the base world: acme/api has plain issues
// #13 (closed) and #14 (open) and pull requests #1 to #12; acme/ops is
// private.

func (f *fixture) search(login, query string, args string) reply {
	f.t.Helper()
	return f.ask(login, fmt.Sprintf(`{ search(type: ISSUE, query: %q%s) { issueCount issueSearchType pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
		nodes { __typename ... on Issue { number state } ... on PullRequest { number state } } edges { cursor node { __typename } } } }`, query, args))
}

// searched is "Type#number" of each node a search found, in order.
func searched(t *testing.T, r reply) string {
	t.Helper()
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %s", r.Raw)
	}
	nodes := items(obj(obj(r.Data)["search"])["nodes"])
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, fmt.Sprintf("%s#%v", obj(n)["__typename"], obj(n)["number"]))
	}
	return "[" + strings.Join(out, " ") + "]"
}

func TestSearchIssues(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, c := range []struct{ q, want string }{
		{"repo:acme/api is:issue", "[Issue#14 Issue#13]"},
		{"repo:acme/api is:issue is:open", "[Issue#14]"},
		{"repo:acme/api is:issue sort:created-asc", "[Issue#13 Issue#14]"},
		{"repo:acme/api is:pr is:open sort:created-asc", "[PullRequest#3 PullRequest#4 PullRequest#7 PullRequest#11]"},
		{"repo:acme/api is:open label:docs", "[Issue#14]"},
		{"repo:acme/api is:open is:pr author:@ME", "[PullRequest#11 PullRequest#7 PullRequest#3]"},
		{"repo:acme/api is:open is:pr -author:@me", "[PullRequest#4]"},
		{"repo:acme/api is:issue assignee:bob", "[Issue#13]"},
		{"repo:acme/api is:pr label:docs is:merged", "[PullRequest#10 PullRequest#8 PullRequest#6]"},
	} {
		if got := searched(t, f.search(world.Alice, c.q, ", first: 100")); got != c.want {
			t.Errorf("%s: %s, want %s", c.q, got, c.want)
		}
	}
	r := f.search(world.Alice, "repo:acme/api is:issue", ", first: 1")
	if got := searched(t, r); got != "[Issue#14]" {
		t.Fatalf("first: 1: %s", got)
	}
	s := obj(obj(r.Data)["search"])
	if s["issueCount"] != 2.0 || s["issueSearchType"] != "LEXICAL" || obj(s["pageInfo"])["hasNextPage"] != true {
		t.Errorf("counts and page info: %v", s)
	}
}

// TestSearchStatusInstallationPermissions treats a search count like a
// rollup read: a token cannot infer a kind of report it cannot read.
func TestSearchStatusInstallationPermissions(t *testing.T) {
	t.Parallel()
	f := rollupPermissionsFixture(t)
	const query = `{ search(type: ISSUE, first: 10, query: "repo:acme/api status:failure") { issueCount } }`
	f.ask(bothCheckReads, query).want(t, `{"search":{"issueCount":1}}`)
	f.ask(neitherCheckRead, query).wantError(t, "FORBIDDEN", `["search"]`, integrationError)
	for _, viewer := range []string{checksOnly, statusesOnly} {
		f.ask(viewer, query).wantError(t, "NOT_IMPLEMENTED", `["search"]`,
			"not implemented: search(query:) with status: qualifier"+partialRollupError)
	}
}

// TestSearchReviewRequested exercises gh pr status's exact search qualifier.
func TestSearchReviewRequested(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 3, Reviewer: "bob"}))
	const q = "repo:acme/api state:open review-requested:@me"
	for _, c := range []struct{ viewer, query, want string }{
		{world.Bob, q, "[PullRequest#3]"},
		{world.Alice, q, "[]"},
		{"", q, "[]"},
		{world.Alice, "repo:acme/api state:open review-requested:BOB", "[PullRequest#3]"},
		{world.Bob, "repo:acme/api is:issue review-requested:@me", "[]"},
	} {
		if got := searched(t, f.search(c.viewer, c.query, ", first: 10")); got != c.want {
			t.Errorf("%q as %q: %s, want %s", c.query, c.viewer, got, c.want)
		}
	}
	f.append(eventlog.By("alice", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: 3, Reviewer: "bob"}))
	if got := searched(t, f.search(world.Bob, q, ", first: 10")); got != "[]" {
		t.Errorf("removed request still found: %s", got)
	}
}

// TestSearchIssuesPages: cursors are positions, "cursor:N" in base64.
func TestSearchIssuesPages(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.search(world.Alice, "repo:acme/api is:pr sort:created-asc", ", first: 2")
	edges := items(obj(obj(r.Data)["search"])["edges"])
	if len(edges) != 2 {
		t.Fatalf("%s", r.Raw)
	}
	if c := obj(edges[1])["cursor"]; c != base64.StdEncoding.EncodeToString([]byte("cursor:2")) {
		t.Errorf("cursor %v", c)
	}
	end := obj(obj(obj(r.Data)["search"])["pageInfo"])["endCursor"].(string) //nolint:forcetypeassert // a test
	next := f.search(world.Alice, "repo:acme/api is:pr sort:created-asc", fmt.Sprintf(", first: 2, after: %q", end))
	if got := searched(t, next); got != "[PullRequest#3 PullRequest#4]" {
		t.Errorf("after: %s", got)
	}
	back := f.search(world.Alice, "repo:acme/api is:pr sort:created-asc", ", last: 2")
	if got := searched(t, back); got != "[PullRequest#11 PullRequest#12]" {
		t.Errorf("last: %s", got)
	}
}

// TestSearchIssuesVisibility: a private repository's issues are found only
// by those who can read them, and a scope of a repository they can't read is
// an empty result.
func TestSearchIssuesVisibility(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	if got := searched(t, f.search(world.Alice, "repo:acme/ops is:pr", ", first: 10")); got == "[]" {
		t.Errorf("alice found nothing in acme/ops")
	}
	for _, who := range []string{world.Erin, ""} {
		if got := searched(t, f.search(who, "repo:acme/ops is:pr", ", first: 10")); got != "[]" {
			t.Errorf("%q found %s in a private repository", who, got)
		}
	}
	if got := searched(t, f.search("", "repo:acme/api is:pr author:@me", ", first: 10")); got != "[]" {
		t.Errorf("anonymous author:@me found %s", got)
	}
	if n := obj(obj(f.search(world.Erin, "repo:acme/ops is:pr", ", first: 10").Data)["search"])["issueCount"]; n != 0.0 {
		t.Errorf("issueCount %v", n)
	}
}

// TestSearchIssuesRefusals: what the twin doesn't search is named, not
// answered with an empty list.
func TestSearchIssuesRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask(world.Alice, `{ search(type: DISCUSSION, query: "acme", first: 1) { issueCount } }`).
		wantError(t, "NOT_IMPLEMENTED", `["search"]`, "not implemented: search(type: DISCUSSION)")
	f.search(world.Alice, "involves:alice", ", first: 1").
		wantError(t, "NOT_IMPLEMENTED", `["search"]`, "not implemented: search(query:) with the involves: qualifier")
	f.search(world.Alice, "", ", first: 1").
		wantError(t, "NOT_IMPLEMENTED", `["search"]`, "not implemented: search(query:) that is empty")
	f.search(world.Alice, "is:open sort:reactions-desc", ", first: 1").
		wantError(t, "NOT_IMPLEMENTED", `["search"]`, "not implemented: search(query:) with sort:reactions-desc")
	r := f.ask(world.Alice, `{ search(type: ISSUE, query: "is:open", first: 1) { repositoryCount userCount codeCount discussionCount wikiCount lexicalFallbackReason } }`)
	r.want(t, `{"search":{"repositoryCount":0,"userCount":0,"codeCount":0,"discussionCount":0,"wikiCount":0,"lexicalFallbackReason":null}}`)
	r = f.ask(world.Alice, `{ search(type: ISSUE, query: "is:open", first: 1) { edges { textMatches { fragment } } } }`)
	if len(r.Errors) == 0 {
		t.Errorf("textMatches answered: %s", r.Raw)
	}
}

// TestSearchIssuesDelay: search_delay hides a new issue from GraphQL's search
// too (rest's TestSearchIssuesDelay holds the details).
func TestSearchIssuesDelay(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("twin", consistdomain.ConsistencySet{SearchDelay: new(600)}))
	f.append(eventlog.By("alice", prdomain.IssueOpened{Repo: "acme/api", Title: "Later"}))
	if got := searched(t, f.search(world.Alice, "repo:acme/api is:issue later", ", first: 10")); got != "[]" {
		t.Errorf("found at once: %s", got)
	}
	if got := searched(t, f.search(world.Alice, "repo:acme/api is:issue", ", first: 10")); got != "[Issue#14 Issue#13]" {
		t.Errorf("the others: %s", got)
	}
}

// found asks a repository or user search (card 273) and gives the full names
// or logins, with the count in front.
func (f *fixture) found(login, typ, query, args string) string {
	f.t.Helper()
	r := f.ask(login, fmt.Sprintf(`{ search(type: %s, query: %q%s) { repositoryCount userCount issueCount issueSearchType
		nodes { __typename ... on Repository { name: nameWithOwner } ... on User { name: login } ... on Organization { name: login } } } }`, typ, query, args))
	if len(r.Errors) != 0 {
		f.t.Fatalf("%s: %s", query, r.Raw)
	}
	s := obj(obj(r.Data)["search"])
	own, other := s["repositoryCount"], s["userCount"]
	if typ == "USER" {
		own, other = other, own
	}
	if other != 0.0 || s["issueCount"] != 0.0 || s["issueSearchType"] != nil {
		f.t.Errorf("%s: the other types' answers: %v", query, s)
	}
	nodes := items(s["nodes"])
	out := make([]string, 0, len(nodes)+1)
	out = append(out, fmt.Sprint(own))
	for _, n := range nodes {
		out = append(out, fmt.Sprint(obj(n)["name"]))
	}
	return strings.Join(out, " ")
}

func TestSearchRepositories(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/billing", IsTemplate: new(true)}))
	for _, c := range []struct{ viewer, q, args, want string }{
		{world.Alice, "org:acme", ", first: 10", "3 acme/api acme/ops acme/billing"},
		{world.Erin, "org:acme", ", first: 10", "1 acme/api"},
		{world.Alice, "org:acme NOT api", ", first: 10", "2 acme/ops acme/billing"},
		{world.Alice, "org:acme template:true", ", first: 10", "1 acme/billing"},
		{world.Alice, "org:acme sort:stars-desc", ", first: 2", "3 acme/api acme/billing"},
		{world.Alice, "org:acme sort:stars-asc", ", last: 1", "3 acme/api"},
		{world.Alice, "user:nobody-here", ", first: 10", "0"},
	} {
		if got := f.found(c.viewer, "REPOSITORY", c.q, c.args); got != c.want {
			t.Errorf("%s as %s: %s, want %s", c.q, c.viewer, got, c.want)
		}
	}
	refused := func(query, want string) {
		t.Helper()
		f.ask(world.Alice, fmt.Sprintf(`{ search(type: REPOSITORY, query: %q, first: 1) { repositoryCount } }`, query)).
			wantError(t, "NOT_IMPLEMENTED", `["search"]`, "not implemented: "+want)
	}
	refused("language:go", "search(query:) with the language: qualifier")
	refused("api OR ops", "search(query:) with the OR operator")
	refused("org:frank", "search(query:) with org: naming a user")
	f.append(eventlog.By("twin", orgdomain.UserFlagged{Login: "alice"}))
	refused("api", "search(type: REPOSITORY) as a flagged user")
}

func TestSearchUsers(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, c := range []struct{ q, args, want string }{
		{"acme", ", first: 10", "2 acme alice"},
		{"acme NOT alice", ", first: 10", "1 acme"},
		{"repos:>=1 sort:joined-asc", ", first: 1", "2 frank"},
		{"type:org", ", first: 10", "1 acme"},
	} {
		if got := f.found(world.Erin, "USER", c.q, c.args); got != c.want {
			t.Errorf("%s: %s, want %s", c.q, got, c.want)
		}
	}
	f.ask(world.Alice, `{ search(type: USER, query: "is:sponsorable", first: 1) { userCount } }`).
		wantError(t, "NOT_IMPLEMENTED", `["search"]`, "not implemented: search(query:) with the is: qualifier")
}
