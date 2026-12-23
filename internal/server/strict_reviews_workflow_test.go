package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// strictShop is acme/shop protected as a company's repository often is: main
// needs an approval, a code owner's among them, and one since the last push by
// someone else, and only the App mender, beside an admin, dismisses a review.
type strictShop struct {
	t      *testing.T
	f      *fixture
	mender string // its token
	pull   string // the pull request's path
	node   string // and node ID
}

const strictRule = `{"required_status_checks":null,"enforce_admins":true,"restrictions":null,"required_pull_request_reviews":{
	"required_approving_review_count":1,"require_code_owner_reviews":true,"require_last_push_approval":true,"dismissal_restrictions":{"apps":["mender"]}}}`

// do sends a REST call and wants its status.
func (s *strictShop) do(token, method, path, body string, status int) map[string]any {
	s.t.Helper()
	r := s.f.do(method, path, token, body)
	if r.status != status {
		s.t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, status)
	}
	out := map[string]any{}
	if strings.HasPrefix(r.body, "{") {
		readerDecode(s.t, r, status, &out)
	}
	return out
}

// put writes a file on a branch.
func (s *strictShop) put(login, branch, path, content string) {
	s.t.Helper()
	s.do(world.Token(login), http.MethodPut, "/repos/acme/shop/contents/"+path, fmt.Sprintf(`{"message":"Write %s","content":%q,"branch":%q}`,
		path, base64.StdEncoding.EncodeToString([]byte(content)), branch), http.StatusCreated)
}

// verdict sends a review of the pull request over REST, and is its ID.
func (s *strictShop) verdict(token, event string) int64 {
	s.t.Helper()
	id, _ := s.do(token, http.MethodPost, s.pull+"/reviews", fmt.Sprintf(`{"event":%q,"body":"x"}`, event), http.StatusOK)["id"].(float64)
	return int64(id)
}

// waits wants the decision, and a merge over REST and GraphQL refused with the
// words.
func (s *strictShop) waits(when, decision, words string) {
	s.t.Helper()
	alice := world.Token(world.Alice)
	r := s.f.query(alice, fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { reviewDecision mergeStateStatus } } }`, s.node))
	if want := fmt.Sprintf(`{"reviewDecision":%q,"mergeStateStatus":"BLOCKED"}`, decision); !strings.Contains(r.body, want) {
		s.t.Errorf("%s: %s, want %s", when, r.body, want)
	}
	if got := s.do(alice, http.MethodPut, s.pull+"/merge", `{}`, http.StatusMethodNotAllowed)["message"]; got != words {
		s.t.Errorf("%s: a merge is told %q, want %q", when, got, words)
	}
	if r := s.f.query(alice, fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId: %q}) { clientMutationId } }`, s.node)); !strings.Contains(r.body, words) {
		s.t.Errorf("%s: a merge over GraphQL is told %s, want %q", when, r.body, words)
	}
}

// mayDismiss is what GraphQL tells a viewer of main's rule.
func (s *strictShop) mayDismiss(token string, want bool) {
	s.t.Helper()
	r := s.f.query(token, `{ repository(owner: "acme", name: "shop") { ref(qualifiedName: "main") { refUpdateRule { viewerAllowedToDismissReviews } } } }`)
	if !strings.Contains(r.body, fmt.Sprintf(`"viewerAllowedToDismissReviews":%v}`, want)) {
		s.t.Errorf("may dismiss: %s, want %v", r.body, want)
	}
}

// TestConsumerNeedsAnOwner is a reviewer App on a repository that asks for a
// code owner's review and an approval of the last push, set over REST. The App's
// approval counts and isn't enough: bob, who owns the code, approves too. bob
// then pushes a fix, so neither approval is of the last push, his own next one
// doesn't help, and the App's does. A change request is dismissed by the App the
// rule names, and by no other writer. Offline and believed, not a recording:
// https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-pull-request-reviews-before-merging
// https://github.blog/changelog/2022-10-20-new-branch-protections-last-pusher-and-locked-branch
func TestConsumerNeedsAnOwner(t *testing.T) {
	t.Parallel()
	f, apps := newMarkerWriters(t)
	s := &strictShop{t: t, f: f, mender: apps.Token(world.Mender, world.Org, apptest.Ask{}).Token}
	alice, bob, owen := world.Token(world.Alice), world.Token(world.Bob), world.Token(world.Owner)

	// The owner of the organisation says who owns the code, and protects main.
	s.put(world.Owner, "main", "CODEOWNERS", "*.go @bob\n")
	s.do(owen, http.MethodPut, shopProtection, strictRule, http.StatusOK)
	tip, _ := asObject(s.do(alice, http.MethodGet, "/repos/acme/shop/git/ref/heads/main", "", http.StatusOK)["object"])["sha"].(string)
	s.do(alice, http.MethodPost, "/repos/acme/shop/git/refs", fmt.Sprintf(`{"ref":"refs/heads/tax","sha":%q}`, tip), http.StatusCreated)
	s.put(world.Alice, "tax", "tax.go", "package shop\n")
	opened := s.do(alice, http.MethodPost, "/repos/acme/shop/pulls", `{"title":"Tax","head":"tax","base":"main"}`, http.StatusCreated)
	s.pull, s.node = fmt.Sprintf("/repos/acme/shop/pulls/%v", opened["number"]), fmt.Sprint(opened["node_id"])

	const (
		required = "REVIEW_REQUIRED"
		pushed   = "New changes require approval from someone other than the last pusher."
	)
	s.waits("opened", required, "At least 1 approving review is required by reviewers with write access.")
	s.verdict(s.mender, approve)
	s.waits("the App approves", required, "Waiting on code owner review from bob.")

	// Someone objects. A writer can't dismiss it, and the App can.
	objection := s.verdict(owen, requestChanges)
	s.waits("owen objects", stateChanges, "At least 1 approving review is required by reviewers with write access.")
	s.mayDismiss(bob, false)
	s.mayDismiss(s.mender, true)
	dismiss := fmt.Sprintf("%s/reviews/%d/dismissals", s.pull, objection)
	if refused := s.do(bob, http.MethodPut, dismiss, `{"message":"Settled"}`, http.StatusNotImplemented)["message"]; !strings.Contains(fmt.Sprint(refused), notLet) {
		t.Errorf("bob dismisses it: %v", refused)
	}
	s.do(s.mender, http.MethodPut, dismiss, `{"message":"Settled"}`, http.StatusOK)
	s.waits("and the App dismisses it", required, "Waiting on code owner review from bob.")

	// bob approves, which would do, but finds something to mend first.
	s.verdict(bob, approve)
	s.approved()
	s.put(world.Bob, "tax", "rate.go", "package shop\n")
	s.waits("bob pushes", required, pushed)
	s.verdict(bob, approve)
	s.waits("bob approves his own push", required, pushed)
	s.verdict(s.mender, approve)
	s.approved()
	s.do(s.mender, http.MethodPut, s.pull+"/merge", `{"merge_method":"squash"}`, http.StatusOK)
}

// approved wants nothing in the merge's way, as both APIs say.
func (s *strictShop) approved() {
	s.t.Helper()
	r := s.f.query(world.Token(world.Alice), fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { reviewDecision mergeStateStatus } } }`, s.node))
	if !strings.Contains(r.body, `{"reviewDecision":"APPROVED","mergeStateStatus":"CLEAN"}`) {
		s.t.Errorf("approved: %s", r.body)
	}
	if got := s.do(world.Token(world.Alice), http.MethodGet, s.pull, "", http.StatusOK)["mergeable_state"]; got != "clean" {
		s.t.Errorf("approved: mergeable_state %v", got)
	}
}
