package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// TestConsumerRequestsAndRemovesReviewers is an ordinary client workflow over
// the real HTTP server (not a fidelity recording), as gh pr edit
// --add-reviewer and --remove-reviewer and octokit's
// pulls.requestReviewers and pulls.removeRequestedReviewers do it over REST:
// alice asks bob, mia and the engineering team to review her acme/api#7 and
// follows the 201's Location, takes bob's and the team's requests back, and
// a syncing consumer sees each change in REST's requested_reviewers and
// requested_teams (on the pull request and its list), GraphQL's
// reviewRequests (a User or a Team), and the issue's events.
//
// Sources: "Request reviewers for a pull request" (201 with the pull
// request) and "Remove requested reviewers from a pull request" (200),
// https://docs.github.com/en/rest/pulls/review-requests?apiVersion=2022-11-28;
// "Get all requested reviewers for a pull request" on the same page; the
// review_requested and review_request_removed issue events,
// https://docs.github.com/en/rest/using-the-rest-api/issue-event-types;
// and PullRequest.reviewRequests,
// https://docs.github.com/en/graphql/reference/objects#pullrequest.
func TestConsumerRequestsAndRemovesReviewers(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	const pull = "/repos/acme/api/pulls/7"
	if users, teams := c.requested(pull); len(users)+len(teams) != 0 {
		t.Fatalf("asked before the workflow: %v %v", users, teams)
	}

	res := c.do(http.MethodPost, pull+"/requested_reviewers", `{"reviewers":["bob","mia"],"team_reviewers":["engineering"]}`)
	asked := c.object(res, http.StatusCreated)
	loc := res.header.Get("Location")
	if loc == "" || loc != asked["url"] || !strings.HasPrefix(loc, c.srv.URL+"/") {
		t.Fatalf("Location %q, url %v: not a link into the twin", loc, asked["url"])
	}
	if followed := c.object(c.do(http.MethodGet, strings.TrimPrefix(loc, c.srv.URL), ""), http.StatusOK); !slices.Equal(logins(followed["requested_reviewers"]), []string{"bob", "mia"}) {
		t.Errorf("Location's pull request asks %v", logins(followed["requested_reviewers"]))
	}
	c.askedEverywhere(pull, []string{"bob", "mia"}, []string{"engineering"})

	removed := c.object(c.do(http.MethodDelete, pull+"/requested_reviewers", `{"reviewers":["bob"],"team_reviewers":["engineering"]}`), http.StatusOK)
	if got := logins(removed["requested_reviewers"]); !slices.Equal(got, []string{"mia"}) || len(slugs(removed["requested_teams"])) != 0 {
		t.Errorf("the 200 asks %v and %v", got, removed["requested_teams"])
	}
	c.askedEverywhere(pull, []string{"mia"}, nil)

	events := c.list(c.do(http.MethodGet, "/repos/acme/api/issues/7/events?per_page=100", ""))
	var told []string
	for _, e := range events {
		if k := fmt.Sprint(e["event"]); strings.HasPrefix(k, "review_request") {
			if team, ok := e["requested_team"].(map[string]any); ok {
				told = append(told, k+" team "+fmt.Sprint(team["slug"]))
				continue
			}
			r, _ := e["requested_reviewer"].(map[string]any)
			told = append(told, k+" "+fmt.Sprint(r["login"]))
		}
	}
	want := []string{
		"review_requested bob", "review_requested mia", "review_requested team engineering",
		"review_request_removed bob", "review_request_removed team engineering",
	}
	if !slices.Equal(told, want) {
		t.Errorf("the issue's review request events: %v, want %v", told, want)
	}
}

// requested is the logins and slugs of the pull request's
// requested_reviewers list.
func (c lifecycleClient) requested(pull string) (users, teams []string) {
	l := c.object(c.do(http.MethodGet, pull+"/requested_reviewers", ""), http.StatusOK)
	return logins(l["users"]), slugs(l["teams"])
}

// askedEverywhere checks that REST's pull request and requested_reviewers
// list, and GraphQL's reviewRequests, ask the users and teams wanted and
// nobody else.
func (c lifecycleClient) askedEverywhere(pull string, want, wantTeams []string) {
	t := c.t
	t.Helper()
	if users, teams := c.requested(pull); !slices.Equal(users, want) || !slices.Equal(teams, wantTeams) {
		t.Errorf("requested_reviewers: %v and %v, want %v and %v", users, teams, want, wantTeams)
	}
	p := c.object(c.do(http.MethodGet, pull, ""), http.StatusOK)
	if got := logins(p["requested_reviewers"]); !slices.Equal(got, want) {
		t.Errorf("the pull request's requested_reviewers: %v, want %v", got, want)
	}
	if got := slugs(p["requested_teams"]); !slices.Equal(got, wantTeams) {
		t.Errorf("the pull request's requested_teams: %v, want %v", got, wantTeams)
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewRequests struct {
					TotalCount int
					Nodes      []struct {
						RequestedReviewer struct {
							Typename string `json:"__typename"`
							Login    string
							Slug     string
						}
					}
				}
			}
		}
	}
	c.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { reviewRequests(first: 100) { totalCount nodes { requestedReviewer { __typename ... on User { login } ... on Team { slug } } } } } } }`, &data)
	rr := data.Repository.PullRequest.ReviewRequests
	var got, gotTeams []string
	for _, n := range rr.Nodes {
		switch n.RequestedReviewer.Typename {
		case "User":
			got = append(got, n.RequestedReviewer.Login)
		case "Team":
			gotTeams = append(gotTeams, n.RequestedReviewer.Slug)
		default:
			t.Errorf("GraphQL reviewer of type %q", n.RequestedReviewer.Typename)
		}
	}
	if !slices.Equal(got, want) || !slices.Equal(gotTeams, wantTeams) || rr.TotalCount != len(want)+len(wantTeams) {
		t.Errorf("GraphQL's reviewRequests: %v and %v (totalCount %d), want %v and %v", got, gotTeams, rr.TotalCount, want, wantTeams)
	}
}

// slugs are the slugs of a list of teams.
func slugs(teams any) []string {
	list, _ := teams.([]any)
	out := make([]string, 0, len(list))
	for _, u := range list {
		m, _ := u.(map[string]any)
		out = append(out, fmt.Sprint(m["slug"]))
	}
	return out
}

// logins are the logins of a list of users.
func logins(users any) []string {
	list, _ := users.([]any)
	out := make([]string, 0, len(list))
	for _, u := range list {
		m, _ := u.(map[string]any)
		out = append(out, fmt.Sprint(m["login"]))
	}
	return out
}
