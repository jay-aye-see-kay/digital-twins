package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// A pending review is its author's alone until it is submitted, as the
// review-extras capture showed (2026-12-02, card 034): bob lists it without
// submitted_at, alice doesn't and gets GitHub's node-lookup 404 for it, and
// nobody's pulls/{n}/comments or review_comments counts its comment. Once
// submitted it is everyone's, and its file-level comment reads as GitHub's.
func TestPendingReview(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const pulls = "/repos/acme/api/pulls/3"
	counted := func(login string) any { return f.get(login, pulls).object(t)["review_comments"] }
	before := counted("alice")
	f.append(eventlog.By("bob", prdomain.ReviewStarted{Repo: "acme/api", Number: 3, Body: "Draft", Comments: []prdomain.InlineComment{{Path: "config.go", SubjectType: prdomain.OnFile, Body: "About the whole file"}}}))

	pending := func(login string) map[string]any {
		return findIn(f.get(login, pulls+"/reviews?per_page=100").list(t), "state", "PENDING")
	}
	mine := pending("bob")
	if mine == nil || mine["body"] != "Draft" {
		t.Fatalf("bob's pending review: %v", mine)
	}
	if _, ok := mine["submitted_at"]; ok {
		t.Errorf("a pending review has submitted_at: %v", mine)
	}
	if theirs := pending("alice"); theirs != nil {
		t.Errorf("alice sees bob's pending review: %v", theirs)
	}
	id := int64(mine["id"].(float64)) //nolint:forcetypeassert // a review's id is a number
	one := fmt.Sprintf("%s/reviews/%d", pulls, id)
	if r := f.get("bob", one); r.Status != http.StatusOK {
		t.Errorf("bob's own pending review: %d %s", r.Status, r.Raw)
	}
	r := f.get("alice", one)
	want := fmt.Sprintf(`"errors":[{"type":"NOT_FOUND","path":["review"],"locations":[{"line":2,"column":7}],"message":"Could not resolve to a node with the global id of '%s'.","normalizedPath":["data","review"]}]`, mine["node_id"])
	if r.Status != http.StatusNotFound || !strings.Contains(r.Raw, want) {
		t.Errorf("alice's read of bob's pending review: %d %s, want the 404 with %s", r.Status, r.Raw, want)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes on the 404: %v, want present and empty", r.Header)
	}
	if n := len(f.get("bob", one+"/comments").list(t)); n != 1 {
		t.Errorf("bob's pending review has %d comments, want 1", n)
	}
	for _, login := range []string{"alice", "bob"} {
		if strings.Contains(f.get(login, pulls+"/comments?per_page=100").Raw, "About the whole file") {
			t.Errorf("%s lists a pending comment", login)
		}
		if got := counted(login); got != before {
			t.Errorf("%s's review_comments %v with a pending comment, want %v", login, got, before)
		}
	}

	f.append(eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 3, Review: id, State: prdomain.Commented, Body: "Done"}))
	theirs := f.get("alice", one).object(t)
	if theirs["state"] != "COMMENTED" || theirs["body"] != "Done" || theirs["submitted_at"] == nil {
		t.Errorf("the submitted review: %v", theirs)
	}
	checkFileComment(t, findIn(f.get("alice", pulls+"/comments?per_page=100").list(t), "body", "About the whole file"))
}

// A pending review deleted is gone for its author too.
func TestPendingReviewDeleted(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("bob", prdomain.ReviewStarted{Repo: "acme/api", Number: 3, Body: "Never sent"}))
	id, _ := findIn(f.get("bob", "/repos/acme/api/pulls/3/reviews?per_page=100").list(t), "state", "PENDING")["id"].(float64)
	if id == 0 {
		t.Fatal("no pending review")
	}
	f.append(eventlog.By("bob", prdomain.ReviewDeleted{Repo: "acme/api", Number: 3, Review: int64(id)}))
	if r := f.get("bob", fmt.Sprintf("/repos/acme/api/pulls/3/reviews/%d", int64(id))); r.Status != http.StatusNotFound || strings.Contains(r.Raw, "errors") {
		t.Errorf("a deleted review: %d %s, want the plain 404", r.Status, r.Raw)
	}
}

// findIn is the first object of a list whose key has the value, or nil.
func findIn(list []map[string]any, key string, value any) map[string]any {
	for _, x := range list {
		if x[key] == value {
			return x
		}
	}
	return nil
}

// checkFileComment checks a submitted file-level comment against GitHub's
// (captured 2026-12-02, review-extras): line 1 on the right, position 1, no
// diff hunk; made pending, it keeps its created_at and takes the
// submission's updated_at.
func checkFileComment(t *testing.T, c map[string]any) {
	t.Helper()
	if c == nil {
		t.Fatal("no file-level comment")
	}
	for k, v := range map[string]any{
		"subject_type": "file", "line": 1.0, "original_line": 1.0, "side": "RIGHT", "start_line": nil, "start_side": nil,
		"position": 1.0, "original_position": 1.0, "diff_hunk": "",
	} {
		if c[k] != v {
			t.Errorf("the file-level comment's %s: %v, want %v", k, c[k], v)
		}
	}
	created, _ := c["created_at"].(string)
	updated, _ := c["updated_at"].(string)
	if created >= updated {
		t.Errorf("created_at %v, updated_at %v: want the submission later", created, updated)
	}
}
