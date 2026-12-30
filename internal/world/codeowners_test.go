package world_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ownedPull is what both APIs say of one of the code-owners story's pull
// requests.
type ownedPull struct {
	asked    []string // who is asked now, users then teams, "as owner" if so
	events   []string // who was ever asked, in order
	reviews  []string // each review's author and state
	decision string   // GraphQL's reviewDecision
	state    string   // GraphQL's mergeStateStatus; REST's mergeable_state is the same in lower case
	draft    bool
}

// checkout reads a pull request of acme/checkout over GraphQL, and checks that
// REST says the same.
func (s *storyTwin) checkout(number int) ownedPull {
	s.t.Helper()
	const who = `requestedReviewer { ... on User { login } ... on Team { slug } }`
	name := func(node map[string]any) string {
		r, _ := node["requestedReviewer"].(map[string]any)
		if r["login"] != nil {
			return scalar(r["login"])
		}
		return scalar(r["slug"])
	}
	data := s.gql(`query($n: Int!) { repository(owner: "acme", name: "checkout") { pullRequest(number: $n) {
		isDraft reviewDecision mergeStateStatus
		reviewRequests(first: 10) { nodes { asCodeOwner `+who+` } }
		reviews(first: 10) { nodes { author { login } state } }
		timelineItems(first: 10, itemTypes: [REVIEW_REQUESTED_EVENT, REVIEW_REQUEST_REMOVED_EVENT]) { nodes { __typename
			... on ReviewRequestedEvent { `+who+` } } } } } }`, map[string]any{"n": number})
	repo, _ := data["repository"].(map[string]any)
	pr, _ := repo["pullRequest"].(map[string]any)
	got := ownedPull{decision: scalar(pr["reviewDecision"]), state: scalar(pr["mergeStateStatus"]), draft: pr["isDraft"] == true}
	for _, n := range connAt(s.t, pr, "reviewRequests").nodes {
		if n["asCodeOwner"] == true {
			got.asked = append(got.asked, name(n)+" as owner")
		} else {
			got.asked = append(got.asked, name(n))
		}
	}
	for _, n := range connAt(s.t, pr, "reviews").nodes {
		author, _ := n["author"].(map[string]any)
		got.reviews = append(got.reviews, scalar(author["login"])+" "+scalar(n["state"]))
	}
	for _, n := range connAt(s.t, pr, "timelineItems").nodes {
		if n["__typename"] != "ReviewRequestedEvent" {
			s.t.Errorf("#%d: a %v", number, n["__typename"])
		}
		got.events = append(got.events, name(n))
	}
	s.checkoutREST(number, got)
	return got
}

// checkoutREST checks that REST says the same of a pull request as GraphQL. It
// has no asCodeOwner.
func (s *storyTwin) checkoutREST(number int, got ownedPull) {
	s.t.Helper()
	asked := make([]string, 0, len(got.asked))
	for _, a := range got.asked {
		asked = append(asked, strings.TrimSuffix(a, " as owner"))
	}
	path := fmt.Sprintf("/repos/%s/pulls/%d", world.RepoCheckout, number)
	rest := s.get(path)
	wantList(s.t, fmt.Sprintf("#%d asked, over REST", number), append(objects(rest["requested_reviewers"], "login"), objects(rest["requested_teams"], "slug")...), asked)
	if rest["draft"] != got.draft || rest["mergeable_state"] != strings.ToLower(got.state) {
		s.t.Errorf("#%d: REST has draft %v and %v, GraphQL %+v", number, rest["draft"], rest["mergeable_state"], got)
	}
	reviews := make([]string, 0, len(got.reviews))
	for _, r := range s.list(path + "/reviews").items {
		user, _ := r["user"].(map[string]any)
		reviews = append(reviews, scalar(user["login"])+" "+scalar(r["state"]))
	}
	wantList(s.t, fmt.Sprintf("#%d reviews, over REST", number), reviews, got.reviews)
	var events []string
	for _, e := range s.list(fmt.Sprintf("/repos/%s/issues/%d/events", world.RepoCheckout, number)).items {
		if e["event"] == "review_requested" {
			user, _ := e["requested_reviewer"].(map[string]any)
			team, _ := e["requested_team"].(map[string]any)
			if user != nil {
				events = append(events, scalar(user["login"]))
			} else {
				events = append(events, scalar(team["slug"]))
			}
		}
	}
	wantList(s.t, fmt.Sprintf("#%d events, over REST", number), events, got.events)
}

// objects is one field of each object of a JSON list.
func objects(v any, name string) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, o := range list {
		m, _ := o.(map[string]any)
		out = append(out, scalar(m[name]))
	}
	return out
}

// want checks a pull request of acme/checkout, naming when.
func (s *storyTwin) want(when string, number int, want ownedPull) {
	s.t.Helper()
	got := s.checkout(number)
	if !slices.Equal(got.asked, want.asked) || !slices.Equal(got.events, want.events) || !slices.Equal(got.reviews, want.reviews) ||
		got.decision != want.decision || got.state != want.state || got.draft != want.draft {
		s.t.Errorf("%s, #%d:\n got %+v\nwant %+v", when, number, got, want)
	}
}

// send is a REST write as alice, which must answer with the status.
func (s *storyTwin) send(method, path, body string, want int) string {
	s.t.Helper()
	status, out, _ := s.do(method, "/repos/"+world.RepoCheckout+path, []byte(body))
	if status != want {
		s.t.Errorf("%s %s: %d %s, want %d", method, path, status, out, want)
	}
	return string(out)
}

// TestCodeOwnersStory is the state each pull request of the code-owners story
// is there to show, over both APIs, and then what a merge of it answers.
// Believed, as all of CODEOWNERS is (docs/domain-branch-protection.md#codeowners).
func TestCodeOwnersStory(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, world.StoryCodeOwners)

	found, _ := s.get("/repos/" + world.RepoCheckout + "/codeowners/errors")["errors"].([]any)
	if len(found) != 1 || !strings.Contains(fmt.Sprint(found[0]), "make sure @zoe exists and has write access") {
		t.Errorf("codeowners/errors: %v", found)
	}
	const waits, approved = "REVIEW_REQUIRED", "bob APPROVED"
	for _, c := range []struct {
		number int
		want   ownedPull
		merge  int
		says   string
	}{
		{world.CheckoutWaiting, ownedPull{
			asked: []string{"dana as owner", "engineering as owner"}, events: []string{"dana", "engineering"}, decision: waits, state: "BLOCKED",
		}, http.StatusMethodNotAllowed, "At least 1 approving review is required"},
		{world.CheckoutApproved, ownedPull{
			events: []string{"engineering"}, reviews: []string{approved}, decision: "APPROVED", state: "CLEAN",
		}, http.StatusOK, `"merged":true`},
		{world.CheckoutLate, ownedPull{
			asked: []string{"dana as owner"}, events: []string{"engineering", "dana"}, reviews: []string{approved}, decision: waits, state: "BLOCKED",
		}, http.StatusMethodNotAllowed, "Waiting on code owner review from dana."},
		{world.CheckoutDraft, ownedPull{decision: waits, state: "BLOCKED", draft: true}, http.StatusNotImplemented, "GitHub's answer to merging a draft"},
		{world.CheckoutOwn, ownedPull{
			reviews: []string{approved}, decision: waits, state: "BLOCKED",
		}, http.StatusMethodNotAllowed, "Waiting on code owner review from alice."},
	} {
		s.want("in the story", c.number, c.want)
		if got := s.send(http.MethodPut, fmt.Sprintf("/pulls/%d/merge", c.number), "", c.merge); !strings.Contains(got, c.says) {
			t.Errorf("merging #%d: %s, want %q", c.number, got, c.says)
		}
	}
}

// TestTeamReviewedThenItsFilesChange is what follows a team member's review,
// which ended the request a CODEOWNERS file made of the team: the team was asked
// once, so neither a push that touches more of its files nor a draft made ready
// asks it again, and the approval still counts. A draft the team was never asked
// about is different: made ready after a member's review, it asks the team.
// Believed: no source shows a team's case
// (docs/domain-branch-protection.md#codeowners).
func TestTeamReviewedThenItsFilesChange(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, world.StoryCodeOwners)
	push := func(branch, path string) {
		t.Helper()
		s.send(http.MethodPut, "/contents/"+path, fmt.Sprintf(`{"message":"More","content":"eA==","branch":%q}`, branch), http.StatusCreated)
	}
	turn := func(mutation string, number any) {
		t.Helper()
		id := s.get(fmt.Sprintf("/repos/%s/pulls/%v", world.RepoCheckout, number))["node_id"]
		s.gql(fmt.Sprintf(`mutation { %s(input: {pullRequestId: %q}) { clientMutationId } }`, mutation, id), nil)
	}
	const n = world.CheckoutApproved
	want := ownedPull{events: []string{"engineering"}, reviews: []string{"bob APPROVED"}, decision: "APPROVED", state: "CLEAN"}
	s.want("reviewed", n, want)
	push("empty-cart", "basket.go")
	s.want("pushed to", n, want)
	turn("convertPullRequestToDraft", n)
	push("empty-cart", "trolley.go")
	draft := want
	draft.draft = true
	s.want("a draft again", n, draft)
	turn("markPullRequestReadyForReview", n)
	s.want("made ready", n, want)

	push("split", "split.go") // engineering's
	s.appendEvents(eventlog.By("bob", prdomain.ReviewSubmitted{Repo: world.RepoCheckout, Number: world.CheckoutDraft, State: prdomain.Commented, Body: "Early days."}))
	turn("markPullRequestReadyForReview", world.CheckoutDraft)
	both := []string{"dana", "engineering"}
	s.want("reviewed before the team was asked, and made ready", world.CheckoutDraft, ownedPull{
		asked: []string{"dana as owner", "engineering as owner"}, events: both, reviews: []string{"bob COMMENTED"}, decision: "REVIEW_REQUIRED", state: "BLOCKED",
	})
}
