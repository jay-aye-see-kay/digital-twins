package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// syncQuery is deliberately shaped like a consumer's response, not a
// projection read. GraphQL can return errors alongside data and neither is
// safe to silently discard during a sync.
func syncQuery(t *testing.T, f *fixture, query string, variables any, data any) {
	t.Helper()
	syncQueryAs(t, f, world.Token(world.Alice), query, variables, data)
}

func syncQueryAs(t *testing.T, f *fixture, token, query string, variables any, data any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		t.Fatal(err)
	}
	r := f.do(http.MethodPost, "/graphql", token, string(body))
	if r.status != http.StatusOK {
		t.Fatalf("GraphQL HTTP %d: %s", r.status, r.body)
	}
	var response struct {
		Data   json.RawMessage   `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.body), &response); err != nil {
		t.Fatalf("decode GraphQL response: %v: %s", err, r.body)
	}
	if len(response.Errors) != 0 {
		t.Fatalf("GraphQL errors (even with partial data): %s", r.body)
	}
	if len(response.Data) == 0 || string(response.Data) == "null" {
		t.Fatalf("missing GraphQL data: %s", r.body)
	}
	if err := json.Unmarshal(response.Data, data); err != nil {
		t.Fatalf("decode GraphQL data: %v: %s", err, r.body)
	}
}

func TestConsumerPullRequestSync(t *testing.T) {
	t.Parallel()
	seed := twintest.Stories(t, "page-edge-pulls")
	clk, err := clock.NewStep(start(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.New(twin.Config{Clock: clk, Rand: rng.New(1), From: seed})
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

	// Exercise edited metadata in the list and on an existing populated review.
	edits := []eventlog.Draft{
eventlog.By("alice", prdomain.PREdited{Repo: "acme/pages", Number: 100, Body: new("Edited sync body")}),
eventlog.By("bob", prdomain.ReviewEdited{Repo: "acme/api", Number: 3, Review: 85, Body: "Edited review body"}),
eventlog.By("bob", prdomain.ReviewCommentEdited{Repo: "acme/api", Number: 3, Comment: 85001, Body: "Edited review comment"}),
}
	if r := f.tell(edits...)acme/pages", Number: 100, Body: new("Edited sync body")}),
eventlog.By("bob", prdomain.ReviewEdited{Repo: "acme/api", Number: 3, Review: 85, Body: "Edited review body"}),
eventlog.By("bob", prdomain.ReviewCommentEdited{Repo: "acme/api", Number: 3, Comment: 85001, Body: "Edited review comment"})); r.status != http.StatusOK {
		t.Fatalf("append edits: %d %s", r.status, r.body)
	}

	checkSyncPages(t, f)
	checkSyncNested(t, f)
}

type syncActor struct {
	Login string `json:"login"`
}

type syncPull struct {
	ID                                                   string `json:"id"`
	Number                                               int    `json:"number"`
	Title, Body, State                                   string
	CreatedAt, UpdatedAt, PublishedAt                    string
	Author, Editor                                       *syncActor
	CreatedViaEmail, IncludesCreatedEdit, IsInMergeQueue bool
}

func checkSyncPull(t *testing.T, p syncPull, page int) {
	t.Helper()
	if page == 2 && p.Number != world.PagesPulls {
		t.Errorf("page boundary: got PR #%d on the second page, want #%d", p.Number, world.PagesPulls)
	}
	state := "OPEN"
	if p.Number == world.PagesClosed {
		state = "CLOSED"
	}
	if p.ID == "" || p.Title != fmt.Sprintf("Page edge %d", p.Number) || p.State != state || p.Author == nil || p.Author.Login != world.Alice || p.CreatedAt == "" || p.UpdatedAt == "" || p.PublishedAt != p.CreatedAt || p.CreatedViaEmail || p.IsInMergeQueue {
		t.Errorf("PR #%d metadata: %+v", p.Number, p)
	}
	if p.Number == 100 {
		if p.Body != "Edited sync body" || !p.IncludesCreatedEdit || p.Editor == nil || p.Editor.Login != world.Alice {
			t.Errorf("edited PR: %+v", p)
		}
	} else if p.IncludesCreatedEdit || p.Editor != nil {
		t.Errorf("unedited PR: %+v", p)
	}
}

func checkSyncPages(t *testing.T, f *fixture) {
	t.Helper()
	const query = `query($after: String) {
		repository(owner: "acme", name: "pages") { pullRequests(first: 100, after: $after, orderBy: {field: CREATED_AT, direction: ASC}) {
				totalCount pageInfo { hasNextPage endCursor }
				nodes { id number title body state createdAt updatedAt publishedAt author { login }
					createdViaEmail editor { login } includesCreatedEdit isInMergeQueue }
		} }
	}`
	var after *string
	seen := make(map[int]bool)
	seenCursors := make(map[string]bool)
	pages := 0
	for {
		var result struct {
			Repository *struct {
				PullRequests struct {
					TotalCount int `json:"totalCount"`
					PageInfo   struct {
						HasNextPage bool    `json:"hasNextPage"`
						EndCursor   *string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []syncPull `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		}
		syncQuery(t, f, query, map[string]any{"after": after}, &result)
		if result.Repository == nil {
			t.Fatal("repository missing")
		}
		conn := result.Repository.PullRequests
		pages++
		if conn.TotalCount != world.PagesPulls || (pages == 1 && len(conn.Nodes) != 100) || (pages == 2 && len(conn.Nodes) != 1) || pages > 2 {
			t.Fatalf("page %d: total %d, nodes %d", pages, conn.TotalCount, len(conn.Nodes))
		}
		for _, p := range conn.Nodes {
			if p.Number < 1 || p.Number > world.PagesPulls || seen[p.Number] {
				t.Fatalf("unexpected or duplicate PR #%d", p.Number)
			}
			seen[p.Number] = true
			checkSyncPull(t, p, pages)
		}
		if !conn.PageInfo.HasNextPage {
			break
		}
		if conn.PageInfo.EndCursor == nil || *conn.PageInfo.EndCursor == "" || seenCursors[*conn.PageInfo.EndCursor] {
			t.Fatalf("missing or repeated cursor on page %d", pages)
		}
		seenCursors[*conn.PageInfo.EndCursor] = true
		after = conn.PageInfo.EndCursor
	}
	if pages != 2 || len(seen) != world.PagesPulls {
		t.Fatalf("sync returned %d pages and %d PRs", pages, len(seen))
	}
	for n := 1; n <= world.PagesPulls; n++ {
		if !seen[n] {
			t.Errorf("missing PR #%d", n)
		}
	}

}

func checkSyncNested(t *testing.T, f *fixture) {
	t.Helper()
	const nested = `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) {
		reviews(first: 20) { nodes { databaseId fullDatabaseId body author { login } editor { login }
			includesCreatedEdit authorCanPushToRepository createdViaEmail isMinimized minimizedReason
			comments(first: 10) { nodes { databaseId fullDatabaseId body path state subjectType author { login } editor { login }
				includesCreatedEdit createdViaEmail isMinimized minimizedReason } } } }
	} } }`
	type comment struct {
		DatabaseID                                        int    `json:"databaseId"`
		FullDatabaseID                                    string `json:"fullDatabaseId"`
		Body, Path, State, SubjectType                    string
		Author, Editor                                    *syncActor
		IncludesCreatedEdit, CreatedViaEmail, IsMinimized bool
		MinimizedReason                                   *string
	}
	var result struct {
		Repository *struct {
			PullRequest *struct {
				Reviews struct {
					Nodes []struct {
						DatabaseID                                                                   int    `json:"databaseId"`
						FullDatabaseID                                                               string `json:"fullDatabaseId"`
						Body                                                                         string
						Author, Editor                                                               *syncActor
						IncludesCreatedEdit, AuthorCanPushToRepository, CreatedViaEmail, IsMinimized bool
						MinimizedReason                                                              *string
						Comments                                                                     struct{ Nodes []comment } `json:"comments"`
					} `json:"nodes"`
				} `json:"reviews"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	syncQuery(t, f, nested, nil, &result)
	if result.Repository == nil || result.Repository.PullRequest == nil {
		t.Fatal("base-world PR missing")
	}
	foundReview, foundComment := false, false
	for _, review := range result.Repository.PullRequest.Reviews.Nodes {
		if review.DatabaseID != 85 {
			continue
		}
		foundReview = true
		if review.FullDatabaseID != "85" || review.Body != "Edited review body" || review.Author == nil || review.Author.Login != world.Bob || review.Editor == nil || review.Editor.Login != world.Bob || !review.IncludesCreatedEdit || !review.AuthorCanPushToRepository || review.CreatedViaEmail || review.IsMinimized || review.MinimizedReason != nil {
			t.Errorf("review: %+v", review)
		}
		for _, c := range review.Comments.Nodes {
			if c.DatabaseID != 85001 {
				continue
			}
			foundComment = true
			if c.FullDatabaseID != "85001" || c.Body != "Edited review comment" || c.Path != "config.go" || c.State != "SUBMITTED" || c.SubjectType != "LINE" || c.Author == nil || c.Author.Login != world.Bob || c.Editor == nil || c.Editor.Login != world.Bob || !c.IncludesCreatedEdit || c.CreatedViaEmail || c.IsMinimized || c.MinimizedReason != nil {
				t.Errorf("review comment: %+v", c)
			}
		}
	}
	if !foundReview || !foundComment {
		t.Errorf("nested nodes: review found %v, comment found %v", foundReview, foundComment)
	}
}
