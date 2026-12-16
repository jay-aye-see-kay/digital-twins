package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// TestConsumerOpensPullRequest is an ordinary client workflow over the real
// HTTP server (not a fidelity recording), as gh pr create and octokit do it
// over REST: alice reads acme/api's default branch, makes a branch at its
// tip, commits a file to it, opens a pull request from it, and follows the
// 201's Location. A syncing consumer then finds it in REST's open list, its
// commits and files, its diff, and GraphQL's open pull requests, with the
// same head commit everywhere; opening it again is refused, appending
// nothing.
func TestConsumerOpensPullRequest(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	repo := c.object(c.do(http.MethodGet, "/repos/acme/api", ""), http.StatusOK)
	base := fmt.Sprint(repo["default_branch"])
	tip := c.object(c.do(http.MethodGet, "/repos/acme/api/git/ref/heads/"+base, ""), http.StatusOK)
	sha := fmt.Sprint(field(t, tip, "object")["sha"])
	c.object(c.do(http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/workflow-open","sha":"`+sha+`"}`), http.StatusCreated)
	content := base64.StdEncoding.EncodeToString([]byte("opened by a workflow\n"))
	put := c.object(c.do(http.MethodPut, "/repos/acme/api/contents/workflow.txt", `{"message":"Add workflow.txt","content":"`+content+`","branch":"workflow-open"}`), http.StatusCreated)
	commit := fmt.Sprint(field(t, put, "commit")["sha"])

	body := `{"title":"Add workflow.txt","head":"workflow-open","base":"` + base + `","body":"From the workflow."}`
	res := c.do(http.MethodPost, "/repos/acme/api/pulls", body)
	opened := c.object(res, http.StatusCreated)
	loc := res.header.Get("Location")
	if loc == "" || loc != opened["url"] || !strings.HasPrefix(loc, c.srv.URL+"/") {
		t.Fatalf("Location %q, url %v: not a link into the twin", loc, opened["url"])
	}
	number := opened["number"]
	head := field(t, opened, "head")
	if head["sha"] != commit || head["ref"] != "workflow-open" || opened["state"] != "open" {
		t.Errorf("the 201's head %v %v, state %v; committed %s", head["ref"], head["sha"], opened["state"], commit)
	}

	c.openedEverywhere(strings.TrimPrefix(loc, c.srv.URL), number, commit, body)
}

// openedEverywhere checks the pull request at path, just opened with body
// from a branch at commit, through REST and GraphQL, and that opening it
// again is refused.
func (c lifecycleClient) openedEverywhere(path string, number any, commit, body string) {
	t := c.t
	t.Helper()
	followed := c.object(c.do(http.MethodGet, path, ""), http.StatusOK)
	if followed["number"] != number || followed["title"] != "Add workflow.txt" || followed["body"] != "From the workflow." {
		t.Errorf("Location's pull request: %v %v %v", followed["number"], followed["title"], followed["body"])
	}
	if !slices.Contains(numbers(c.list(c.do(http.MethodGet, "/repos/acme/api/pulls?per_page=100", ""))), number) {
		t.Error("the open list lacks the new pull request")
	}
	commits := c.list(c.do(http.MethodGet, path+"/commits", ""))
	if len(commits) != 1 || commits[0]["sha"] != commit {
		t.Errorf("its commits: %v", commits)
	}
	files := c.list(c.do(http.MethodGet, path+"/files", ""))
	if len(files) != 1 || files[0]["filename"] != "workflow.txt" || files[0]["status"] != "added" {
		t.Errorf("its files: %v", files)
	}
	if d := c.do(http.MethodGet, path, "", "Accept", "application/vnd.github.diff"); d.status != http.StatusOK || !strings.Contains(d.body, "+opened by a workflow") {
		t.Errorf("its diff: %d %s", d.status, d.body)
	}

	var data struct {
		Repository struct {
			PullRequests struct{ Nodes []openNode }
		}
	}
	c.graphql(`{ repository(owner: "acme", name: "api") { pullRequests(states: OPEN, first: 100) { nodes { number headRefName headRefOid title } } } }`, &data)
	found := slices.IndexFunc(data.Repository.PullRequests.Nodes, func(n openNode) bool { return n.Number == number })
	if found < 0 {
		t.Fatal("GraphQL's open pull requests lack the new one")
	}
	if n := data.Repository.PullRequests.Nodes[found]; n.HeadRefName != "workflow-open" || n.HeadRefOid != commit || n.Title != "Add workflow.txt" {
		t.Errorf("GraphQL's view: %+v", n)
	}

	// The same again: an open pull request already joins the branches,
	// which the twin answers not implemented (GitHub's 422 isn't captured).
	if r := c.do(http.MethodPost, "/repos/acme/api/pulls", body); r.status != http.StatusNotImplemented {
		t.Errorf("a second opening: %d %s", r.status, r.body)
	}
	if got := len(c.list(c.do(http.MethodGet, path+"/commits", ""))); got != 1 {
		t.Errorf("after the refusal: %d commits", got)
	}
}

// openNode is a pull request in GraphQL's list, as the workflow reads it.
type openNode struct {
	Number      float64
	HeadRefName string
	HeadRefOid  string
	Title       string
}

// field is the object at a key of an object.
func field(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("%q is not an object in %v", key, m)
	}
	return v
}
