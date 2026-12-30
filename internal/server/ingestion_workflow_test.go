package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

type ingestPage struct {
	HasNextPage bool
	EndCursor   *string
}
type ingestPull struct {
	ID                     string
	Number                 int
	Title, Body, UpdatedAt string
}
type ingestClient struct {
	t     *testing.T
	f     *fixture
	token string
}

func (c ingestClient) query(q string, vars any, out any) {
	c.t.Helper()
	syncQueryAs(c.t, c.f, c.token, q, vars, out)
}

func (c ingestClient) next(p ingestPage, seen map[string]bool) *string {
	c.t.Helper()
	if !p.HasNextPage {
		return nil
	}
	if p.EndCursor == nil || *p.EndCursor == "" || seen[*p.EndCursor] {
		c.t.Fatalf("invalid or repeated cursor: %+v", p)
	}
	seen[*p.EndCursor] = true
	return p.EndCursor
}

// discover uses only the API, rather than a list of repositories from the seed.
func (c ingestClient) discover() map[string]string {
	c.t.Helper()
	const q = `query($after: String) { organization(login: "acme") { repositories(first: 2, after: $after) { pageInfo { hasNextPage endCursor } nodes { id nameWithOwner } } } }`
	repos := map[string]string{}
	cursors := map[string]bool{}
	var after *string
	for {
		var r struct {
			Organization *struct {
				Repositories struct {
					PageInfo ingestPage
					Nodes    []struct{ ID, NameWithOwner string }
				}
			}
		}
		c.query(q, map[string]any{"after": after}, &r)
		if r.Organization == nil {
			c.t.Fatal("missing organization")
		}
		for _, repo := range r.Organization.Repositories.Nodes {
			if repo.ID == "" || repo.NameWithOwner == "" || repos[repo.NameWithOwner] != "" {
				c.t.Fatalf("invalid or duplicate repository: %+v", repo)
			}
			repos[repo.NameWithOwner] = repo.ID
		}
		after = c.next(r.Organization.Repositories.PageInfo, cursors)
		if after == nil {
			break
		}
	}
	return repos
}

// Pulls are ordered newest first. Resume inclusively at a timestamp, not
// strictly after it: multiple updates can share the checkpoint second.
func (c ingestClient) pulls(repoID, since string) []ingestPull {
	c.t.Helper()
	return c.pullsDuring(repoID, since, nil)
}

func (c ingestClient) pullsDuring(repoID, since string, afterFirstPage func()) []ingestPull {
	c.t.Helper()
	const q = `query($id: ID!, $after: String) { node(id: $id) { ... on Repository { pullRequests(first: 2, after: $after, orderBy: {field: UPDATED_AT, direction: DESC}) { pageInfo { hasNextPage endCursor } nodes { id number title body updatedAt } } } } }`
	var all []ingestPull
	cursors := map[string]bool{}
	ids := map[string]bool{}
	var after *string
	previous := ""
	for {
		var r struct {
			Node *struct {
				PullRequests struct {
					PageInfo ingestPage
					Nodes    []ingestPull
				}
			}
		}
		c.query(q, map[string]any{"id": repoID, "after": after}, &r)
		if r.Node == nil {
			c.t.Fatal("repository node missing")
		}
		for _, p := range r.Node.PullRequests.Nodes {
			if p.ID == "" || ids[p.ID] || p.UpdatedAt == "" || (previous != "" && p.UpdatedAt > previous) {
				c.t.Fatalf("bad pull ordering or identity: %+v after %s", p, previous)
			}
			ids[p.ID] = true
			previous = p.UpdatedAt
			if since != "" && p.UpdatedAt < since {
				return all
			}
			all = append(all, p)
		}
		after = c.next(r.Node.PullRequests.PageInfo, cursors)
		if after == nil {
			break
		}
		if afterFirstPage != nil {
			afterFirstPage()
			afterFirstPage = nil
		}
	}
	return all
}

func (c ingestClient) comments(id string) []string {
	c.t.Helper()
	const q = `query($id: ID!, $after: String) { node(id: $id) { ... on PullRequest { comments(first: 2, after: $after) { pageInfo { hasNextPage endCursor } nodes { id body author { login } } } } } }`
	var bodies []string
	ids := map[string]bool{}
	cursors := map[string]bool{}
	var after *string
	for {
		var r struct {
			Node *struct {
				Comments struct {
					PageInfo ingestPage
					Nodes    []struct {
						ID, Body string
						Author   *syncActor
					}
				}
			}
		}
		c.query(q, map[string]any{"id": id, "after": after}, &r)
		if r.Node == nil {
			c.t.Fatal("pull request node missing")
		}
		for _, comment := range r.Node.Comments.Nodes {
			if comment.ID == "" || ids[comment.ID] || comment.Author == nil || comment.Author.Login == "" {
				c.t.Fatalf("bad comment: %+v", comment)
			}
			ids[comment.ID] = true
			bodies = append(bodies, comment.Body)
		}
		after = c.next(r.Node.Comments.PageInfo, cursors)
		if after == nil {
			break
		}
	}
	return bodies
}

// reviews follows review IDs separately, as a client fetching nested data does.
func (c ingestClient) reviews(id string) map[int]string {
	c.t.Helper()
	const q = `query($id: ID!, $after: String) { node(id: $id) { ... on PullRequest { reviews(first: 2, after: $after) { pageInfo { hasNextPage endCursor } nodes { id databaseId body state author { login } } } } } }`
	result := map[int]string{}
	seen := map[string]bool{}
	cursors := map[string]bool{}
	var after *string
	for {
		var r struct {
			Node *struct {
				Reviews struct {
					PageInfo ingestPage
					Nodes    []struct {
						ID, Body, State string
						DatabaseID      int `json:"databaseId"`
						Author          *syncActor
					}
				}
			}
		}
		c.query(q, map[string]any{"id": id, "after": after}, &r)
		if r.Node == nil {
			c.t.Fatal("pull request node missing")
		}
		for _, review := range r.Node.Reviews.Nodes {
			if review.ID == "" || seen[review.ID] || review.DatabaseID == 0 || review.State == "" {
				c.t.Fatalf("bad review: %+v", review)
			}
			seen[review.ID] = true
			result[review.DatabaseID] = review.ID
		}
		after = c.next(r.Node.Reviews.PageInfo, cursors)
		if after == nil {
			return result
		}
	}
}

// This is an offline workflow, not a fidelity recording. GitHub documents
// connection pagination and ordering in its GraphQL guides:
// https://docs.github.com/en/graphql/guides/using-pagination-in-the-graphql-api
// https://docs.github.com/en/graphql/reference/input-objects#issueorder
func TestReadOnlyIngestionWorkflow(t *testing.T) {
	for _, viewer := range []struct{ name, token string }{{"user", world.Token(world.Alice)}, {"installation", world.AppToken}} {
		t.Run(viewer.name, func(t *testing.T) {
			c := newIngestClient(t, viewer.token)
			repos := c.discover()
			repoID := repos[world.RepoSync]
			if repoID == "" {
				t.Fatalf("discovery missed %s", world.RepoSync)
			}
			initial := c.pulls(repoID, "")
			if len(initial) != 8 {
				t.Fatalf("initial pull count %d", len(initial))
			}
			cache := map[int]ingestPull{}
			for _, p := range initial {
				if p.Number < 1 || p.Number > 8 || p.Title != fmt.Sprintf("Change %d", p.Number) {
					t.Fatalf("unexpected pull: %+v", p)
				}
				cache[p.Number] = p
			}
			if len(cache) != 8 || initial[0].UpdatedAt != world.SyncTie().Format(time.RFC3339) || initial[4].UpdatedAt != initial[0].UpdatedAt {
				t.Fatalf("missing tie: %+v", initial)
			}
			bodies := c.comments(cache[6].ID)
			if len(bodies) != 5 {
				t.Fatalf("nested comments: %v", bodies)
			}
			for i, who := range []string{world.Bob, world.Dana, world.Erin, world.Owner, world.Alice} {
				if bodies[i] != "Same second, same pull request, from "+who+"." {
					t.Fatalf("comment %d: %q", i, bodies[i])
				}
			}
			c.checkReviewRefresh(repos[world.RepoAPI])
			c.checkIncremental(repoID, initial[0].UpdatedAt, cache)
		})
	}
}

func newIngestClient(t *testing.T, token string) ingestClient {
	t.Helper()
	return newIngestStoryClient(t, token, "sync-window")
}

func newIngestStoryClient(t *testing.T, token, story string) ingestClient {
	t.Helper()
	seed, err := world.StoryJSONL(story)
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewStep(start(), 0)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.SeededOn(twin.Config{Clock: clk, Rand: rng.New(1)}, world.BaseJSONL(), seed)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	h, err := New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	f := &fixture{t: t, twin: tw, srv: srv}
	return ingestClient{t: t, f: f, token: token}
}

func (c ingestClient) thirdPull(repoID string) ingestPull {
	t := c.t
	if repoID == "" {
		t.Fatalf("discovery missed %s", world.RepoAPI)
	}
	var api3 ingestPull
	for _, p := range c.pulls(repoID, "") {
		if p.Number == 3 {
			api3 = p
		}
	}
	if api3.ID == "" {
		t.Fatal("API pull request #3 missing")
	}
	return api3
}

func (c ingestClient) checkReviewRefresh(repoID string) {
	t, f := c.t, c.f
	api3 := c.thirdPull(repoID)
	reviewID := c.reviews(api3.ID)[85]
	if reviewID == "" {
		t.Fatal("review #85 missing")
	}
	const reviewQuery = `query($id: ID!) { node(id: $id) { ... on PullRequestReview { databaseId body comments(first: 10) { nodes { databaseId body path } } } } }`
	var review struct {
		Node *struct {
			DatabaseID int `json:"databaseId"`
			Body       string
			Comments   struct {
				Nodes []struct {
					DatabaseID int `json:"databaseId"`
					Body, Path string
				}
			}
		}
	}
	c.query(reviewQuery, map[string]any{"id": reviewID}, &review)
	if review.Node == nil || review.Node.DatabaseID != 85 {
		t.Fatalf("review lookup: %+v", review.Node)
	}
	found := false
	for _, comment := range review.Node.Comments.Nodes {
		if comment.DatabaseID == 85001 && comment.Path == "config.go" && comment.Body != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("review comments: %+v", review.Node.Comments.Nodes)
	}
	// Review comment edits do not bump the PR (observed in
	// docs/raw-captures.md). A checkpoint on PRs alone cannot detect
	// them; refresh children independently.
	editComment := `{"actor":"bob","type":"review_comment_edited","payload":{"repo":"acme/api","number":3,"comment":85001,"body":"Refreshed child"}}`
	if r := f.do(http.MethodPost, "/__control/events", "", editComment); r.status != http.StatusOK {
		t.Fatalf("edit comment: %d %s", r.status, r.body)
	}
	if p := c.thirdPull(repoID); p.ID != api3.ID || p.UpdatedAt != api3.UpdatedAt {
		t.Fatalf("review edit changed parent: %+v -> %+v", api3, p)
	}
	c.query(reviewQuery, map[string]any{"id": reviewID}, &review)
	if review.Node == nil || review.Node.DatabaseID != 85 {
		t.Fatalf("lost review after edit: %+v", review.Node)
	}
	found = false
	for _, comment := range review.Node.Comments.Nodes {
		if comment.DatabaseID == 85001 && comment.Body == "Refreshed child" {
			found = true
		}
	}
	if !found {
		t.Fatalf("refreshed review comments: %+v", review.Node.Comments.Nodes)
	}
}

func (c ingestClient) checkIncremental(repoID, watermark string, cache map[int]ingestPull) {
	t, f := c.t, c.f
	tied := c.pulls(repoID, watermark)
	if len(tied) != 5 {
		t.Fatalf("inclusive checkpoint missed ties: %+v", tied)
	}
	appendEdit := func(number int, body string) {
		t.Helper()
		event := fmt.Sprintf(`{"actor":"alice","type":"pr_edited","payload":{"repo":"acme/sync","number":%d,"body":%q}}`, number, body)
		if r := f.do(http.MethodPost, "/__control/events", "", event); r.status != http.StatusOK {
			t.Fatalf("append event: %d %s", r.status, r.body)
		}
	}
	// Moving an unread item ahead of a keyset cursor can hide it for
	// this traversal. The next inclusive pass must recover it. The
	// under-change behavior is believed, not a live capture; capture a
	// multi-page UPDATED_AT traversal with an intervening edit.
	moving := c.pullsDuring(repoID, "", func() { appendEdit(1, "first change") })
	for _, p := range moving {
		if p.Number == 1 {
			t.Fatalf("moved item unexpectedly remained behind cursor: %+v", p)
		}
	}
	changed := c.pulls(repoID, watermark)
	for _, p := range changed {
		cache[p.Number] = p
	}
	if cache[1].Body != "first change" {
		t.Fatalf("first incremental update: %+v", cache[1])
	}
	watermark = changed[0].UpdatedAt
	appendEdit(2, "second change at checkpoint")
	changed = c.pulls(repoID, watermark)
	for _, p := range changed {
		cache[p.Number] = p
	}
	if len(changed) != 2 || cache[2].Body != "second change at checkpoint" || cache[1].UpdatedAt != cache[2].UpdatedAt || len(cache) != 8 {
		t.Fatalf("incremental tie: changed=%+v cache=%+v", changed, cache)
	}
	if len(c.comments(cache[6].ID)) != 5 {
		t.Fatal("children changed unexpectedly")
	}
}
