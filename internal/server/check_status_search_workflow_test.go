package server

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerSearchesPullRequestsByStatus follows the documented GitHub
// commit-status qualifiers while CI reports through REST. The rollup and
// immediately searchable updates are believed, not live recordings.
func TestConsumerSearchesPullRequestsByStatus(t *testing.T) {
	t.Parallel()
	reader := newLifecycleClient(t)
	head := advanceStatusSearchHead(reader, "start")
	const scope = "repo:" + world.RepoAPI + " is:open "

	assertStatusSearch(reader, scope+"status:pending") // no reports is not pending
	postSearchStatus(reader, world.RepoAPI, head, "pending")
	assertStatusSearch(reader, scope+"status:pending", 3)

	postSearchRun(reader, head, "failure")
	assertStatusSearch(reader, scope+"status:failure", 3)
	assertStatusSearch(reader, scope+"status:pending") // the check failure wins

	postSearchRun(reader, head, "success")
	assertStatusSearch(reader, scope+"status:pending", 3) // retry replaces the failed run
	postSearchStatus(reader, world.RepoAPI, head, "success")
	assertStatusSearch(reader, scope+"STATUS:Success -status:pending", 11, 3)
	assertStatusSearch(reader, scope+"status:success is:issue")
	assertStatusSearch(reader, scope+"status:success -status:success")

	head = advanceStatusSearchHead(reader, "reset")
	assertStatusSearch(reader, scope+"status:success", 11) // only #11's Actions jobs pass; the old head's green rollup doesn't carry over
	assertStatusSearch(reader, scope+"status:pending")

	postSearchRun(reader, head, "success") // no commit statuses on this head
	assertStatusSearch(reader, scope+"status:success", 11, 3)
	assertStatusSearch(reader, scope+"is:pr -status:success", 7, 4) // PRs with no reports still match the negation
}

func TestSearchStatusVisibility(t *testing.T) {
	t.Parallel()
	reader := newLifecycleClient(t)
	var pr struct{ Head struct{ SHA string } }
	readerDecode(t, reader.do(http.MethodGet, "/repos/"+world.RepoOps+"/pulls/1", ""), http.StatusOK, &pr)
	postSearchStatus(reader, world.RepoOps, pr.Head.SHA, "success")
	const query = "org:acme status:success"
	assertStatusSearch(reader, query, 11, 1)
	reader.token = world.Token(world.Frank)
	assertStatusSearch(reader, query, 11) // public Actions jobs, but not the private status
}

func TestSearchStatusUnmodelledRollup(t *testing.T) {
	t.Parallel()
	reader := newLifecycleClient(t)
	head := advanceStatusSearchHead(reader, "ambiguous")
	postSearchStatus(reader, world.RepoAPI, head, "error")
	const scope = "repo:" + world.RepoAPI + " "
	assertStatusSearch(reader, scope+"status:failure") // ERROR isn't FAILURE in the rollup
	postSearchRun(reader, head, "failure")
	assertStatusSearch(reader, scope+"status:failure is:issue") // don't read an excluded rollup

	for _, c := range []struct{ query, why string }{
		{scope + "status:failure", "rollup state"},
		{scope + "status:unknown", "status:"},
	} {
		r := reader.object(reader.do(http.MethodGet, statusSearchPath(c.query), ""), http.StatusNotImplemented)
		if msg, _ := r["message"].(string); !strings.Contains(msg, c.why) {
			t.Errorf("REST %q: %v", c.query, r)
		}
		var gql struct {
			Errors []struct{ Type, Message string }
		}
		body := fmt.Sprintf(`{"query":%q}`, statusSearchQuery(c.query))
		readerDecode(t, reader.do(http.MethodPost, "/graphql", body), http.StatusOK, &gql)
		if len(gql.Errors) != 1 || gql.Errors[0].Type != "NOT_IMPLEMENTED" || !strings.Contains(gql.Errors[0].Message, c.why) {
			t.Errorf("GraphQL %q: %+v", c.query, gql.Errors)
		}
	}
}

func advanceStatusSearchHead(reader lifecycleClient, file string) string {
	reader.t.Helper()
	_, branch := checkRunPRHead(reader)
	reader.object(reader.do(http.MethodPut, "/repos/"+world.RepoAPI+"/contents/status-search-"+file+".txt",
		fmt.Sprintf(`{"branch":%q,"message":"Advance the PR head","content":"Y2kK"}`, branch)), http.StatusCreated)
	head, _ := checkRunPRHead(reader)
	return head
}

func postSearchStatus(reader lifecycleClient, repo, sha, state string) {
	reader.t.Helper()
	reader.object(reader.do(http.MethodPost, "/repos/"+repo+"/statuses/"+sha,
		fmt.Sprintf(`{"state":%q,"context":"ci/deploy"}`, state)), http.StatusCreated)
}

func postSearchRun(reader lifecycleClient, head, conclusion string) {
	reader.t.Helper()
	ci := checkRunWriter(reader)
	ci.object(ci.do(http.MethodPost, checkRunsPath, fmt.Sprintf(
		`{"name":"build","head_sha":%q,"status":"completed","conclusion":%q}`, head, conclusion)), http.StatusCreated)
}

func statusSearchPath(query string) string { return "/search/issues?q=" + url.QueryEscape(query) }

func statusSearchQuery(query string) string {
	return fmt.Sprintf(`{ search(type: ISSUE, first: 10, query: %q) { issueCount nodes { __typename ... on PullRequest { number } } } }`, query)
}

func assertStatusSearch(reader lifecycleClient, query string, want ...int) {
	t := reader.t
	t.Helper()
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		var res struct {
			TotalCount int `json:"total_count"`
			Items      []struct {
				Number int
				Pull   *struct{} `json:"pull_request"`
			}
		}
		readerDecode(t, reader.do(http.MethodGet, statusSearchPath(query), "", "X-GitHub-Api-Version", version), http.StatusOK, &res)
		got := make([]int, 0, len(res.Items))
		for _, item := range res.Items {
			if item.Pull == nil {
				t.Errorf("REST %s %q found plain issue #%d", version, query, item.Number)
			}
			got = append(got, item.Number)
		}
		if res.TotalCount != len(want) || !slices.Equal(got, want) {
			t.Errorf("REST %s %q: total %d, items %v, want %v", version, query, res.TotalCount, got, want)
		}
	}
	var gql struct {
		Search struct {
			IssueCount int
			Nodes      []struct {
				Type   string `json:"__typename"`
				Number int
			}
		}
	}
	reader.graphql(statusSearchQuery(query), &gql)
	got := make([]int, 0, len(gql.Search.Nodes))
	for _, node := range gql.Search.Nodes {
		if node.Type != "PullRequest" {
			t.Errorf("GraphQL %q found %s", query, node.Type)
		}
		got = append(got, node.Number)
	}
	if gql.Search.IssueCount != len(want) || !slices.Equal(got, want) {
		t.Errorf("GraphQL %q: issueCount %d, nodes %v, want %v", query, gql.Search.IssueCount, got, want)
	}
}
