package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// faultyPage is one answer to pullPages' query.
type faultyPage struct {
	Data struct {
		Repository *struct {
			PullRequests struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []*struct {
					Number int `json:"number"`
				} `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"errors"`
}

// pullPages is a consumer that reads every pull request of acme/pages. It keeps
// no page that came with an error, however much data is beside it, and asks for
// it again from the same cursor: with half as many items if the query timed out.
func pullPages(t *testing.T, f *fixture, first int) (numbers []int, met []string) {
	t.Helper()
	const query = `query Pulls($first: Int!, $after: String) { repository(owner: "acme", name: "pages") {
		pullRequests(first: $first, after: $after, orderBy: {field: CREATED_AT, direction: ASC}) {
			pageInfo { hasNextPage endCursor } nodes { number title } } } }`
	var after *string
	for range 100 {
		body, err := json.Marshal(map[string]any{"query": query, "variables": map[string]any{"first": first, "after": after}})
		if err != nil {
			t.Fatal(err)
		}
		r := f.do(http.MethodPost, "/graphql", world.Token(world.Alice), string(body))
		var page faultyPage
		if err := json.Unmarshal([]byte(r.body), &page); err != nil {
			t.Fatalf("%d %s: %v", r.status, r.body, err)
		}
		if len(page.Errors) > 0 {
			switch e := page.Errors[0]; {
			case e.Type == "RATE_LIMITED":
				met = append(met, "limited")
			case strings.Contains(e.Message, "may be the result of a timeout"):
				met = append(met, "timeout")
				first = max(1, first/2)
			default:
				met = append(met, "error")
			}
			continue
		}
		if r.status != http.StatusOK || page.Data.Repository == nil {
			t.Fatalf("no page and no error: %d %s", r.status, r.body)
		}
		pulls := page.Data.Repository.PullRequests
		for _, n := range pulls.Nodes {
			numbers = append(numbers, n.Number)
		}
		if !pulls.PageInfo.HasNextPage {
			return numbers, met
		}
		after = &pulls.PageInfo.EndCursor
	}
	t.Fatal("the sync doesn't finish")
	return nil, nil
}

// TestConsumerPagesThroughGraphQLErrors: a sync meets a page too big to answer,
// a rate limit and an error beside partial data, and a timeout, and still reads
// every pull request once.
func TestConsumerPagesThroughGraphQLErrors(t *testing.T) {
	t.Parallel()
	f := newPages(t)
	f.script(`{"operation":"Pulls","effect":"query_timeout","over_nodes":30}`)
	f.script(`{"operation":"Pulls","after":2,"times":1,"effect":"graphql_error","error":{"path":"repository.pullRequests","type":"RATE_LIMITED"}}`)
	f.script(`{"operation":"Pulls","after":3,"times":1,"effect":"graphql_error","error":{"path":"repository.pullRequests.nodes[3].title","message":"Broken."}}`)
	f.script(`{"operation":"Pulls","after":5,"times":1,"effect":"query_timeout","status":502}`)

	numbers, met := pullPages(t, f, 50)
	want := make([]int, world.PagesPulls)
	for i := range want {
		want[i] = i + 1
	}
	if fmt.Sprint(numbers) != fmt.Sprint(want) {
		t.Errorf("read %v, want each of 1 to %d once", numbers, world.PagesPulls)
	}
	if got := strings.Join(met, " "); got != "timeout limited error timeout" {
		t.Errorf("met %q", got)
	}
	for _, r := range f.faults() {
		if r.Fired != 1 {
			t.Errorf("rule %+v, want it fired once", r)
		}
	}
}
