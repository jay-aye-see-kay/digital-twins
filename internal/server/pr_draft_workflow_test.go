package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
)

// TestConsumerTogglesDraft is an ordinary client workflow over the real HTTP
// server (not a fidelity recording), as gh pr ready --undo and gh pr ready
// do it (cli/cli api/queries_pr.go, ConvertPRToDraft and PullRequestReady:
// the pull request's node ID, then the mutation with it as a variable;
// https://docs.github.com/en/graphql/reference/mutations#convertpullrequesttodraft
// and #markpullrequestreadyforreview): alice converts her acme/api#3 to a
// draft and marks it ready again. A syncing consumer sees each change over
// REST: draft in the pull request and the open list, a moved ETag and
// updated_at that GraphQL agrees with, and the issue's convert_to_draft and
// ready_for_review events. Marking a ready pull request ready, which no
// capture shows, is NOT_IMPLEMENTED and changes nothing a reader sees.
func TestConsumerTogglesDraft(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	const pull = "/repos/acme/api/pulls/3"
	var read struct {
		Repository struct{ PullRequest struct{ ID string } }
	}
	c.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { id } } }`, &read)
	id := read.Repository.PullRequest.ID
	etag := c.do(http.MethodGet, pull, "").header.Get("ETag")

	drafted := c.toggle(`mutation ($id: ID!) { convertPullRequestToDraft(input: {pullRequestId: $id}) { pullRequest { isDraft updatedAt } } }`, id)
	if !drafted.IsDraft {
		t.Fatalf("converted: %+v", drafted)
	}
	c.draftOverREST(true, drafted.UpdatedAt)
	if r := c.do(http.MethodGet, pull, "", "If-None-Match", etag); r.status != http.StatusOK {
		t.Errorf("the old ETag after the conversion: %d", r.status)
	}

	ready := c.toggle(`mutation ($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft updatedAt } } }`, id)
	if ready.IsDraft || ready.UpdatedAt < drafted.UpdatedAt {
		t.Fatalf("marked ready: %+v after %+v", ready, drafted)
	}
	c.draftOverREST(false, ready.UpdatedAt)
	events := c.list(c.do(http.MethodGet, "/repos/acme/api/issues/3/events?per_page=100", ""))
	kinds := make([]string, 0, len(events))
	for _, e := range events {
		kinds = append(kinds, fmt.Sprint(e["event"]))
	}
	if n := len(kinds); n < 2 || !slices.Equal(kinds[n-2:], []string{"convert_to_draft", "ready_for_review"}) {
		t.Errorf("the issue's last events: %v", kinds)
	}

	// Again, on a ready pull request: refused before anything changes.
	etag = c.do(http.MethodGet, pull, "").header.Get("ETag")
	r := c.ask(`mutation ($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { pullRequest { isDraft } } }`, id)
	if len(r.Errors) != 1 || r.Errors[0].Type != "NOT_IMPLEMENTED" {
		t.Errorf("ready again: %+v", r.Errors)
	}
	if res := c.do(http.MethodGet, pull, "", "If-None-Match", etag); res.status != http.StatusNotModified {
		t.Errorf("the ETag after a refused toggle: %d", res.status)
	}
}

// draftAnswer is the pull request a toggle's payload has.
type draftAnswer struct {
	IsDraft   bool   `json:"isDraft"`
	UpdatedAt string `json:"updatedAt"`
}

type gqlAnswer struct {
	Data map[string]struct {
		PullRequest *draftAnswer `json:"pullRequest"`
	} `json:"data"`
	Errors []struct {
		Type string `json:"type"`
	} `json:"errors"`
}

// ask posts a mutation with the pull request's ID as $id, as gh does.
func (c lifecycleClient) ask(query, id string) gqlAnswer {
	c.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": map[string]string{"id": id}})
	if err != nil {
		c.t.Fatal(err)
	}
	r := c.do(http.MethodPost, "/graphql", string(body))
	var out gqlAnswer
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || r.status != http.StatusOK {
		c.t.Fatalf("GraphQL %d: %s", r.status, r.body)
	}
	return out
}

// toggle is ask for a toggle that must work: the payload's pull request.
func (c lifecycleClient) toggle(query, id string) draftAnswer {
	c.t.Helper()
	out := c.ask(query, id)
	if len(out.Errors) > 0 || len(out.Data) != 1 {
		c.t.Fatalf("toggle: %+v", out)
	}
	for _, p := range out.Data {
		if p.PullRequest != nil {
			return *p.PullRequest
		}
	}
	c.t.Fatalf("toggle: no pull request in %+v", out)
	return draftAnswer{}
}

// draftOverREST checks REST's #3 and open list say draft, with the
// mutation's updatedAt.
func (c lifecycleClient) draftOverREST(draft bool, updatedAt string) {
	t := c.t
	t.Helper()
	pr := c.object(c.do(http.MethodGet, "/repos/acme/api/pulls/3", ""), http.StatusOK)
	if pr["draft"] != draft || pr["state"] != "open" || pr["updated_at"] != updatedAt {
		t.Errorf("REST #3: draft %v state %v updated_at %v, want draft %v at %s", pr["draft"], pr["state"], pr["updated_at"], draft, updatedAt)
	}
	open := c.list(c.do(http.MethodGet, "/repos/acme/api/pulls?per_page=100", ""))
	i := slices.IndexFunc(open, func(p map[string]any) bool { return p["number"] == 3.0 })
	if i < 0 || open[i]["draft"] != draft {
		t.Errorf("REST's open list: #3 at %d, want draft %v", i, draft)
	}
}
