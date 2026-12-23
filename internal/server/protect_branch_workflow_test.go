package server

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerProtectsABranch follows a tool that sets up a repository: an
// admin takes the protection main has off, finds none, and puts one approval
// and one required check on it over REST. A writer's merge is refused until
// the pull request is approved and its check is green; then the tool takes
// the rule off again.
//
// Source: https://docs.github.com/en/rest/branches/branch-protection#update-branch-protection.
// A PUT of a review rule and its DELETE are captured (merge-gate 002 and 155);
// the check in the body and the 404 are believed.
func TestConsumerProtectsABranch(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, admin := alice, alice
	bob.token, admin.token = world.Token(world.Bob), world.Token(world.Owner)
	const protection = "/repos/acme/api/branches/main/protection"
	unprotect := func() {
		t.Helper()
		if r := admin.do(http.MethodDelete, protection, ""); r.status != http.StatusNoContent || len(r.body) != 0 {
			t.Fatalf("DELETE: %d %q", r.status, r.body)
		}
		gone := admin.object(admin.do(http.MethodGet, protection, ""), http.StatusNotFound)
		if gone["message"] != "Branch not protected" {
			t.Errorf("no rule: %v", gone)
		}
	}
	unprotect()

	const body = `{"required_status_checks":{"strict":false,"checks":[{"context":"ci/build"}]},"enforce_admins":false,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`
	alice.object(alice.do(http.MethodPut, protection, body), http.StatusForbidden)
	made := admin.object(admin.do(http.MethodPut, protection, body), http.StatusOK)
	if asObject(made["required_pull_request_reviews"])["required_approving_review_count"] != 1.0 ||
		!reflect.DeepEqual(asObject(made["required_status_checks"])["contexts"], []any{"ci/build"}) {
		t.Errorf("the rule made: %v", made)
	}
	followProtection(admin, made)

	alice.pushBranch("protected-change")
	pr := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Add gh.txt","head":"protected-change","base":"main"}`), http.StatusCreated)
	pull := linkPath(alice, pr)
	refused := func(why string) {
		t.Helper()
		if got := alice.object(alice.do(http.MethodPut, pull+"/merge", `{}`), http.StatusMethodNotAllowed); got["message"] != why {
			t.Errorf("the merge: %v, want %q", got, why)
		}
	}
	wantMergeState(alice, pull, "BLOCKED", "REVIEW_REQUIRED")
	refused("At least 1 approving review is required by reviewers with write access.")
	bob.object(bob.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	refused(`Required status check "ci/build" is expected.`)
	bob.object(bob.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/statuses/%v", asObject(pr["head"])["sha"]), `{"context":"ci/build","state":"success"}`), http.StatusCreated)
	wantMergeState(alice, pull, "CLEAN", "APPROVED")
	if merged := alice.object(alice.do(http.MethodPut, pull+"/merge", `{}`), http.StatusOK); merged["merged"] != true {
		t.Errorf("the merge: %v", merged)
	}
	unprotect()
}

// followProtection reads a protection object, and its review part, by their
// own links, which lead back to what they are in.
func followProtection(c lifecycleClient, whole map[string]any) {
	c.t.Helper()
	for _, o := range []map[string]any{whole, asObject(whole["required_pull_request_reviews"])} {
		path := linkPath(c, o)
		if got := c.object(c.do(http.MethodGet, path, ""), http.StatusOK); !reflect.DeepEqual(got, o) {
			c.t.Errorf("GET %s: %v, want %v", path, got, o)
		}
	}
}

// linkPath is the path of an object's own url, which must be the twin's.
func linkPath(c lifecycleClient, o map[string]any) string {
	c.t.Helper()
	path, ok := strings.CutPrefix(fmt.Sprint(o["url"]), c.srv.URL)
	if !ok {
		c.t.Fatalf("a url that isn't the twin's in %v", o)
	}
	return path
}
