package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

type ingestReviewComment struct {
	ID, Body, Path string
	DatabaseID     int `json:"databaseId"`
	Author         *syncActor
	ReplyTo        *struct{ ID string }
}

type ingestThreadComments struct {
	TotalCount int
	PageInfo   ingestPage
	Nodes      []ingestReviewComment
}

type ingestThread struct {
	ID, Path               string
	IsResolved, IsOutdated bool
	Comments               ingestThreadComments
}

const threadPageSize = 37

// A full, progressing page and truthful pageInfo bound the traversal even if
// the server emits endlessly changing cursors. The total must remain stable.
func validIngestPage(total, expected, received, before int, page ingestPage) bool {
	return total == expected && before >= 0 && before <= total &&
		received == min(threadPageSize, total-before) &&
		page.HasNextPage == (before+received < total)
}

// Read initial comment pages with each thread page, then continue only the
// incomplete comment connections by thread node ID. Cursors are independent.
func (c ingestClient) threads(number, expected int) []ingestThread {
	c.t.Helper()
	const query = `query($number: Int!, $after: String) { repository(owner: "acme", name: "nested") { pullRequest(number: $number) { reviewThreads(first: 37, after: $after) { totalCount pageInfo { hasNextPage endCursor } nodes { id path isResolved isOutdated comments(first: 37) { totalCount pageInfo { hasNextPage endCursor } nodes { id databaseId body path author { login } replyTo { id } } } } } } } }`
	var all []ingestThread
	cursors := map[string]bool{}
	var after *string
	for {
		var r struct {
			Repository *struct {
				PullRequest *struct {
					ReviewThreads struct {
						TotalCount int
						PageInfo   ingestPage
						Nodes      []ingestThread
					}
				}
			}
		}
		c.query(query, map[string]any{"number": number, "after": after}, &r)
		if r.Repository == nil || r.Repository.PullRequest == nil {
			c.t.Fatal("missing repository or pull request")
		}
		conn := r.Repository.PullRequest.ReviewThreads
		if !validIngestPage(conn.TotalCount, expected, len(conn.Nodes), len(all), conn.PageInfo) {
			c.t.Fatalf("bad thread page: total %d, received %d after %d, pageInfo %+v", conn.TotalCount, len(conn.Nodes), len(all), conn.PageInfo)
		}
		for _, th := range conn.Nodes {
			commentCount := 1
			if len(all) == 0 {
				commentCount = expected
			}
			all = append(all, c.threadComments(th, commentCount))
		}
		after = c.next(conn.PageInfo, cursors)
		if after == nil {
			return all
		}
	}
}

func (c ingestClient) threadComments(th ingestThread, expected int) ingestThread {
	c.t.Helper()
	const query = `query($id: ID!, $after: String) { node(id: $id) { ... on PullRequestReviewThread { id comments(first: 37, after: $after) { totalCount pageInfo { hasNextPage endCursor } nodes { id databaseId body path author { login } replyTo { id } } } } } }`
	page := th.Comments
	cursors := map[string]bool{}
	for {
		before := len(th.Comments.Nodes) - len(page.Nodes)
		if !validIngestPage(page.TotalCount, expected, len(page.Nodes), before, page.PageInfo) {
			c.t.Fatalf("bad comments page for %s: total %d, received %d after %d, pageInfo %+v", th.ID, page.TotalCount, len(page.Nodes), before, page.PageInfo)
		}
		next := c.next(page.PageInfo, cursors)
		if next == nil {
			return th
		}
		var more struct {
			Node *struct {
				ID       string
				Comments ingestThreadComments
			}
		}
		c.query(query, map[string]any{"id": th.ID, "after": next}, &more)
		if more.Node == nil || more.Node.ID != th.ID {
			c.t.Fatalf("thread node mismatch: %+v", more.Node)
		}
		page = more.Node.Comments
		th.Comments.Nodes = append(th.Comments.Nodes, page.Nodes...)
	}
}

// Offline workflow, not a recording. GitHub documents separate cursors for
// each connection: https://docs.github.com/en/graphql/guides/using-pagination-in-the-graphql-api
func TestReviewThreadIngestionWorkflow(t *testing.T) {
	for index, n := range world.NestedPulls() {
		number := index + 1
		t.Run(fmt.Sprintf("pull-%d-%d-items", number, n), func(t *testing.T) {
			c := newIngestStoryClient(t, world.Token(world.Alice), "page-edge-nested")
			got := c.threads(number, n)
			checkIngestThreads(t, got, n)
			if again := c.threads(number, n); !reflect.DeepEqual(got, again) {
				t.Fatal("thread identities or contents changed on re-ingestion")
			}
		})
	}
}

func checkIngestThreads(t *testing.T, got []ingestThread, n int) {
	t.Helper()
	if len(got) != n {
		t.Fatalf("got %d threads, want %d", len(got), n)
	}
	threads, comments, databases := map[string]bool{}, map[string]bool{}, map[int]bool{}
	for i, th := range got {
		path := fmt.Sprintf("items/%03d.txt", i+1)
		if th.ID == "" || threads[th.ID] || th.Path != path || th.IsResolved || th.IsOutdated {
			t.Fatalf("thread %d: %+v", i, th)
		}
		threads[th.ID] = true
		count := 1
		if i == 0 {
			count = n
		}
		if th.Comments.TotalCount != count || len(th.Comments.Nodes) != count {
			t.Fatalf("%s: %d comments, want %d", path, len(th.Comments.Nodes), count)
		}
		for j, comment := range th.Comments.Nodes {
			checkIngestComment(t, comment, path, th.Comments.Nodes[0].ID, i, j, n)
			if comments[comment.ID] || databases[comment.DatabaseID] {
				t.Fatalf("%s comment %d: duplicate identity %+v", path, j, comment)
			}
			comments[comment.ID], databases[comment.DatabaseID] = true, true
		}
	}
}

func checkIngestComment(t *testing.T, comment ingestReviewComment, path, root string, i, j, n int) {
	t.Helper()
	body, author := fmt.Sprintf("Note %d of %d.", i+1, n), world.Bob
	if j > 0 {
		body, author = fmt.Sprintf("Reply %d of %d.", j, n-1), world.Alice
	}
	if comment.ID == "" || comment.DatabaseID == 0 || comment.Path != path || comment.Body != body || comment.Author == nil || comment.Author.Login != author {
		t.Fatalf("%s comment %d: %+v", path, j, comment)
	}
	if (j == 0 && comment.ReplyTo != nil) || (j > 0 && (comment.ReplyTo == nil || comment.ReplyTo.ID != root)) {
		t.Fatalf("%s comment %d: wrong reply target: %+v", path, j, comment.ReplyTo)
	}
}

// Exercise fatal paths in a child test process: a failure must be attributed to
// the active subtest, and one failed subtest must not abort the others.
func TestIngestFailuresAreAttributed(t *testing.T) {
	if os.Getenv("THREAD_INGEST_FAILURE_CHILD") == "1" {
		t.Run("http-error", func(t *testing.T) {
			failureClient(t, http.StatusBadGateway, "unavailable").query("query { viewer { login } }", nil, nil)
		})
		t.Run("graphql-partial-error", func(t *testing.T) {
			failureClient(t, http.StatusOK, `{"data":{"viewer":null},"errors":[{"message":"failed"}]}`).query("query { viewer { login } }", nil, nil)
		})
		t.Run("missing-cursor", func(t *testing.T) {
			(ingestClient{t: t}).next(ingestPage{HasNextPage: true}, map[string]bool{})
		})
		t.Run("repeated-cursor", func(t *testing.T) {
			cursor := "same"
			(ingestClient{t: t}).next(ingestPage{HasNextPage: true, EndCursor: &cursor}, map[string]bool{cursor: true})
		})
		return
	}
	// Re-execute only this test binary to observe expected fatal subtest failures.
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestIngestFailuresAreAttributed$", "-test.v") //nolint:gosec // os.Args[0] is the running Go test binary, not user input.
	cmd.Env = append(os.Environ(), "THREAD_INGEST_FAILURE_CHILD=1")
	output, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("child did not exit with test failure: %v\n%s", err, output)
	}
	for _, name := range []string{"http-error", "graphql-partial-error", "missing-cursor", "repeated-cursor"} {
		if !strings.Contains(string(output), "--- FAIL: TestIngestFailuresAreAttributed/"+name+" ") {
			t.Errorf("missing attributed failure %s in child output:\n%s", name, output)
		}
	}
}

func failureClient(t *testing.T, status int, body string) ingestClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return ingestClient{t: t, f: &fixture{t: t, srv: srv}}
}

func TestValidIngestPage(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		total, expected, received, before int
		next, valid                       bool
	}{
		{"first", 38, 38, 37, 0, true, true},
		{"last", 38, 38, 1, 37, false, true},
		{"empty", 0, 0, 0, 0, false, true},
		{"changed-total", 39, 38, 37, 0, true, false},
		{"empty-progress", 38, 38, 0, 0, true, false},
		{"early-end", 38, 38, 37, 0, false, false},
		{"endless", 38, 38, 1, 37, true, false},
		{"past-end", 38, 38, 0, 39, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validIngestPage(tc.total, tc.expected, tc.received, tc.before, ingestPage{HasNextPage: tc.next}); got != tc.valid {
				t.Fatalf("validIngestPage = %t, want %t", got, tc.valid)
			}
		})
	}
}
