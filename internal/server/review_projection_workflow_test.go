package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// TestSubmittedReviewProjectionAcrossAPIs is a projection baseline, not a
// create-review workflow (TestConsumerCreatesReview is): the control plane
// appends the same domain event pulls/create-review appends. REST and
// GraphQL must expose the same review and inline comment, including their
// identifiers.
func TestSubmittedReviewProjectionAcrossAPIs(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	const pull = "/repos/acme/api/pulls/7"
	event := []eventlog.Draft{eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 7, State: prdomain.Commented, Body: "Review body", Comments: []prdomain.InlineComment{{Path: "middleware.go", Line: 14, Body: "Inline body"}}})}
	c.object(c.tell(event...)d{Repo: "acme/api", Number: 7, State: prdomain.Commented, Body: "Review body", Comments: []prdomain.InlineComment{{Path: "middleware.go", Line: 14, Body: "Inline body"}}})), http.StatusOK)

	var review map[string]any
	for _, r := range c.list(c.do(http.MethodGet, pull+"/reviews", "")) {
		if r["body"] == "Review body" {
			review = r
		}
	}
	if review == nil || review["state"] != "COMMENTED" {
		t.Fatalf("review: %v", review)
	}
	id := fmt.Sprint(review["id"])
	url := fmt.Sprint(review["pull_request_url"])
	if !strings.HasPrefix(url, c.srv.URL+"/") || strings.TrimPrefix(url, c.srv.URL) != pull {
		t.Fatalf("review pull request url: %s", url)
	}
	if got := c.object(c.do(http.MethodGet, pull+"/reviews/"+id, ""), http.StatusOK); fmt.Sprint(got["id"]) != id {
		t.Fatalf("get review: %v", got)
	}
	comments := c.list(c.do(http.MethodGet, pull+"/reviews/"+id+"/comments", ""))
	if len(comments) != 1 || comments[0]["body"] != "Inline body" || comments[0]["path"] != "middleware.go" {
		t.Fatalf("review comments: %v", comments)
	}
	commentID := fmt.Sprint(comments[0]["id"])

	var data struct {
		Repository struct {
			PullRequest struct {
				Reviews struct {
					Nodes []struct {
						DatabaseID int `json:"databaseId"`
						Body       string
						State      string
						Author     struct{ Login string }
						Comments   struct {
							Nodes []struct {
								DatabaseID int `json:"databaseId"`
								Body, Path string
							}
						}
					}
				}
			}
		}
	}
	c.graphql(`{ repository(owner:"acme",name:"api") { pullRequest(number:7) { reviews(first:100) { nodes { databaseId body state author { login } comments(first:100) { nodes { databaseId body path } } } } } } }`, &data)
	for _, r := range data.Repository.PullRequest.Reviews.Nodes {
		if strconv.Itoa(r.DatabaseID) != id {
			continue
		}
		if r.Body != "Review body" || r.State != "COMMENTED" || r.Author.Login != "bob" || len(r.Comments.Nodes) != 1 || strconv.Itoa(r.Comments.Nodes[0].DatabaseID) != commentID || r.Comments.Nodes[0].Body != "Inline body" || r.Comments.Nodes[0].Path != "middleware.go" {
			t.Fatalf("GraphQL review: %+v", r)
		}
		return
	}
	t.Fatalf("GraphQL missing review %s", id)
}
