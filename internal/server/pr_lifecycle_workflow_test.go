package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestConsumerPullRequestLifecycle is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): an agent retitles, closes and
// reopens alice's acme/api#3 with PATCH /pulls/{n}, as gh and octokit do,
// and a syncing consumer sees each change through both APIs: the pull
// request's ETag moves, REST's closed list and GraphQL's CLOSED states hold
// it, and the issue's events record the rename, the close and the reopen.
func TestConsumerPullRequestLifecycle(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	const pull = "/repos/acme/api/pulls/3"

	before := c.do(http.MethodGet, pull, "")
	etag := before.header.Get("ETag")
	if before.status != http.StatusOK || etag == "" {
		t.Fatalf("read: %d %q", before.status, etag)
	}
	if r := c.do(http.MethodGet, pull, "", "If-None-Match", etag); r.status != http.StatusNotModified {
		t.Fatalf("unchanged: %d", r.status)
	}

	edited := c.object(c.do(http.MethodPatch, pull, `{"title":"Rework config loading"}`), http.StatusOK)
	if edited["title"] != "Rework config loading" {
		t.Errorf("retitled: %v", edited["title"])
	}
	if r := c.do(http.MethodGet, pull, "", "If-None-Match", etag); r.status != http.StatusOK {
		t.Errorf("the old ETag after an edit: %d", r.status)
	}

	closed := c.object(c.do(http.MethodPatch, pull, `{"state":"closed"}`), http.StatusOK)
	if closed["state"] != "closed" || closed["closed_at"] == nil {
		t.Fatalf("closed: %v %v", closed["state"], closed["closed_at"])
	}
	c.closedEverywhere(closed)

	reopened := c.object(c.do(http.MethodPatch, pull, `{"state":"open"}`), http.StatusOK)
	if reopened["state"] != "open" || reopened["closed_at"] != nil {
		t.Errorf("reopened: %v %v", reopened["state"], reopened["closed_at"])
	}
	events := c.list(c.do(http.MethodGet, "/repos/acme/api/issues/3/events?per_page=100", ""))
	kinds := make([]string, 0, len(events))
	for _, e := range events {
		kinds = append(kinds, fmt.Sprint(e["event"]))
	}
	if n := len(kinds); n < 3 || !slices.Equal(kinds[n-3:], []string{"renamed", "closed", "reopened"}) {
		t.Errorf("the issue's last writes: %v", kinds)
	}
}

// newLifecycleClient is alice's client of the base world over HTTP.
func newLifecycleClient(t *testing.T) lifecycleClient {
	t.Helper()
	c, _ := newLifecycleTwin(t)
	return c
}

// newLifecycleTwin is newLifecycleClient with the twin behind it, for a test
// that asks what its writes written.
func newLifecycleTwin(t *testing.T, opts ...Option) (lifecycleClient, *twintest.Twin) {
	t.Helper()
	return lifecycleFrom(t, twintest.Base(t), opts...)
}

// lifecycleFrom is newLifecycleTwin in the world of an image.
func lifecycleFrom(t *testing.T, img *twin.Image, opts ...Option) (lifecycleClient, *twintest.Twin) {
	t.Helper()
	clk, err := clock.NewStep(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), From: img})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	h, err := New(tw.Twin, opts...)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return lifecycleClient{t: t, srv: srv, token: world.Token(world.Alice), twin: tw}, tw
}

type lifecycleClient struct {
	t     *testing.T
	srv   *httptest.Server
	token string
	twin  *twintest.Twin
}

// written and wrote are fixture's.
func (c lifecycleClient) written() string { return c.twin.Written() }
func (c lifecycleClient) wrote(typed string) []write.Write {
	return (&fixture{twin: c.twin}).wrote(typed)
}

// refuses is fixture's.
func (c lifecycleClient) refuses(d write.Draft, words string) {
	c.t.Helper()
	(&fixture{t: c.t, twin: c.twin}).refuses(d, words)
}

// tell is fixture's.
func (c lifecycleClient) tell(drafts ...write.Draft) []write.Write {
	c.t.Helper()
	return c.twin.Tell(c.t, drafts...)
}

func (c lifecycleClient) do(method, path, body string, headers ...string) reply {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.srv.URL+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.srv.Client().Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer closeBody(c.t, res)
	data, err := io.ReadAll(res.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return reply{status: res.StatusCode, header: res.Header, body: string(data)}
}

func (c lifecycleClient) object(r reply, status int) map[string]any {
	c.t.Helper()
	if r.status != status {
		c.t.Fatalf("status %d, want %d: %s", r.status, status, r.body)
	}
	var o map[string]any
	if err := json.Unmarshal([]byte(r.body), &o); err != nil {
		c.t.Fatal(err)
	}
	return o
}

func (c lifecycleClient) list(r reply) []map[string]any {
	c.t.Helper()
	if r.status != http.StatusOK {
		c.t.Fatalf("status %d: %s", r.status, r.body)
	}
	var l []map[string]any
	if err := json.Unmarshal([]byte(r.body), &l); err != nil {
		c.t.Fatal(err)
	}
	return l
}

func (c lifecycleClient) graphql(query string, data any) {
	c.t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		c.t.Fatal(err)
	}
	var out struct {
		Data   json.RawMessage   `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	r := c.do(http.MethodPost, "/graphql", string(body))
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || r.status != http.StatusOK || len(out.Errors) > 0 {
		c.t.Fatalf("GraphQL %d: %s", r.status, r.body)
	}
	if err := json.Unmarshal(out.Data, data); err != nil {
		c.t.Fatal(err)
	}
}

// closedEverywhere checks that #3, just closed (closed is the close's
// answer), is in REST's closed list and not its open one, and is CLOSED in
// GraphQL with REST's times.
func (c lifecycleClient) closedEverywhere(closed map[string]any) {
	t := c.t
	t.Helper()
	if !slices.Contains(numbers(c.list(c.do(http.MethodGet, "/repos/acme/api/pulls?state=closed&sort=updated&per_page=100", ""))), 3.0) {
		t.Error("the closed list lacks #3")
	}
	if slices.Contains(numbers(c.list(c.do(http.MethodGet, "/repos/acme/api/pulls?per_page=100", ""))), 3.0) {
		t.Error("the open list still has #3")
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				State, Title, UpdatedAt string
				ClosedAt                *string
			}
			PullRequests struct{ Nodes []struct{ Number int } }
		}
	}
	c.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { state title updatedAt closedAt } pullRequests(states: CLOSED, first: 100) { nodes { number } } } }`, &data)
	if pr := data.Repository.PullRequest; pr.State != "CLOSED" || pr.Title != "Rework config loading" || pr.ClosedAt == nil || *pr.ClosedAt != closed["closed_at"] || pr.UpdatedAt != closed["updated_at"] {
		t.Errorf("GraphQL after the close: %+v, REST %v %v", pr, closed["closed_at"], closed["updated_at"])
	}
	if !slices.ContainsFunc(data.Repository.PullRequests.Nodes, func(n struct{ Number int }) bool { return n.Number == 3 }) {
		t.Error("GraphQL's CLOSED pull requests lack #3")
	}
}

func numbers(items []map[string]any) []any {
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it["number"]
	}
	return out
}
