package server

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

// TestConsumerFindsPullRequestsOfCommits is an ordinary client workflow over
// the real HTTP server (not a fidelity recording), as a changelog or release
// notes tool does it (octokit's repos.listPullRequestsAssociatedWithCommit,
// gh's lookups of a commit's pull request): it walks main's history over
// REST and asks, for each commit, which pull request brought it in. Every
// pull request merged into main is found, by its merge commit or one of its
// commits, each is merged into main as GraphQL reads it, and the root
// commit has none. Then it follows an open pull request's head commit to
// that pull request.
//
// Source: "List pull requests associated with a commit",
// https://docs.github.com/en/rest/commits/commits?apiVersion=2022-11-28#list-pull-requests-associated-with-a-commit
// (believed: no capture sends it).
func TestConsumerFindsPullRequestsOfCommits(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	history := c.list(c.do(http.MethodGet, "/repos/acme/api/commits?sha=main&per_page=100", ""))
	found := map[string]bool{}
	for i, commit := range history {
		pulls := c.list(c.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/commits/%v/pulls", commit["sha"]), ""))
		if i == len(history)-1 && len(pulls) != 0 {
			t.Errorf("the root commit lists %d pull requests", len(pulls))
		}
		for _, p := range pulls {
			if p["merged_at"] == nil || fmt.Sprint(p["state"]) != "closed" {
				t.Errorf("commit %v: #%v isn't merged (state %v)", commit["sha"], p["number"], p["state"])
			}
			found[fmt.Sprint(p["number"])] = true
		}
	}
	numbers := make([]string, 0, len(found))
	for n := range found {
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	if want := []string{"1", "10", "2", "6", "8", "9"}; !slices.Equal(numbers, want) {
		t.Errorf("pull requests of main's commits: %v, want %v", numbers, want)
	}
	for _, n := range numbers {
		var data struct {
			Repository struct {
				PullRequest struct {
					Merged      bool
					BaseRefName string
				}
			}
		}
		c.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: `+n+`) { merged baseRefName } } }`, &data)
		if pr := data.Repository.PullRequest; !pr.Merged || pr.BaseRefName != "main" {
			t.Errorf("#%s in GraphQL: %+v", n, pr)
		}
	}

	open := c.object(c.do(http.MethodGet, "/repos/acme/api/pulls/3", ""), http.StatusOK)
	head, _ := open["head"].(map[string]any)
	pulls := c.list(c.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/commits/%v/pulls", head["sha"]), ""))
	if len(pulls) != 1 || pulls[0]["url"] != open["url"] {
		t.Errorf("#3's head lists %v", pulls)
	}
}

// TestConsumerRerequestsReview is an ordinary client workflow over the real
// HTTP server (not a fidelity recording), as gh pr edit --add-reviewer of
// someone who has reviewed, or octokit's pulls.rerequestReviewers, does it
// over REST: dana reviewed alice's acme/api#7; alice asks her to review
// again, and a syncing consumer sees dana asked in REST's
// requested_reviewers and GraphQL's reviewRequests, and a review_requested
// issue event.
//
// Source: the rerequest endpoint in GitHub's REST description
// (pulls/rerequest-reviewers; believed: no capture sends it).
func TestConsumerRerequestsReview(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	const pull = "/repos/acme/api/pulls/7"
	asked := c.object(c.do(http.MethodPost, pull+"/requested_reviewers/rerequest", `{"reviewers":["dana"]}`), http.StatusCreated)
	if got := logins(asked["requested_reviewers"]); !slices.Equal(got, []string{"dana"}) {
		t.Errorf("the 201 asks %v", got)
	}
	c.askedEverywhere(pull, []string{"dana"}, nil)
	events := c.list(c.do(http.MethodGet, "/repos/acme/api/issues/7/events?per_page=100", ""))
	last := events[len(events)-1]
	r, _ := last["requested_reviewer"].(map[string]any)
	if last["event"] != "review_requested" || r["login"] != "dana" {
		t.Errorf("the last event: %v", last)
	}
}
