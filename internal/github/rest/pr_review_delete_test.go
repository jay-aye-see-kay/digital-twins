package rest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Deleting a pending review over REST (milestone 4,
// pulls/delete-pending-review), in the base world as for
// pr_review_create_test.go: acme/api#7 is alice's, with dana's comment-only
// review; alice and bob have write, dana base read.

// TestPullRequestDeletePendingReview: a pending review deleted by its
// author is the domain's review_deleted; the 200 is the review as its author
// read it just before, still PENDING without submitted_at (captured:
// review-extras 079). After, the review and its comment are gone for its
// author too, nobody else's reads moved (the pull request's updated_at and
// review_comments), the author may start another pending review, and a
// second deletion is the plain 404.
func TestPullRequestDeletePendingReview(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pull := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)
	pending := startPending(t, f, world.Bob, "Second thoughts.")
	id := jsonNumber(pending["id"])
	one := reviews7 + "/" + id
	before := f.get(world.Bob, one).object(t)
	if n := len(f.get(world.Bob, one+"/comments").list(t)); n != 1 {
		t.Fatalf("the pending review has %d comments", n)
	}

	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Bob, one, "") }, twintest.Want{
		Actor: world.Bob, Payload: prdomain.ReviewDeleted{Repo: "acme/api", Number: 7, Review: int64(pending["id"].(float64))}, //nolint:forcetypeassert // a review's id is a number
	})
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if !slices.Equal(slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(got))) || !mapsEqualJSON(t, before, got) {
		t.Errorf("the 200 isn't the review as read before:\n%v\n%v", got, before)
	}
	if _, ok := got["submitted_at"]; ok || got["state"] != "PENDING" || got["body"] != "Second thoughts." || r.Header.Get("Location") != "" {
		t.Errorf("the 200: %s", r.Raw)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "public_repo, repo" {
		t.Errorf("X-Accepted-OAuth-Scopes %v", v)
	}

	// Gone, for its author too.
	if s := f.get(world.Bob, one).Status; s != http.StatusNotFound {
		t.Errorf("bob reads the deleted review: %d", s)
	}
	if s := f.get(world.Bob, one+"/comments").Status; s != http.StatusNotFound {
		t.Errorf("bob lists the deleted review's comments: %d", s)
	}
	if findIn(f.get(world.Bob, reviews7+"?per_page=100").list(t), "id", got["id"]) != nil {
		t.Error("bob still lists the deleted review")
	}
	if strings.Contains(f.get(world.Bob, "/repos/acme/api/pulls/7/comments?per_page=100").Raw, "Pending line") {
		t.Error("bob still lists its comment")
	}
	// Nobody else's reads moved.
	after := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)
	if after["updated_at"] != pull["updated_at"] || jsonNumber(after["review_comments"]) != jsonNumber(pull["review_comments"]) {
		t.Errorf("the pull request moved: updated_at %v -> %v, review_comments %v -> %v", pull["updated_at"], after["updated_at"], pull["review_comments"], after["review_comments"])
	}
	// The author may start another, and the deleted one is the plain 404.
	if again := startPending(t, f, world.Bob, "Fresh."); again["id"] == got["id"] {
		t.Errorf("the new pending review reuses the deleted one's id: %v", again)
	}
	r = f.refused(t, http.MethodDelete, world.Bob, one, "", http.StatusNotFound)
	if strings.Contains(r.Raw, fmt.Sprint(pending["node_id"])) {
		t.Errorf("a deleted review is a node 404: %s", r.Raw)
	}
}

// TestPullRequestDeletePendingReviewBelieved: the domain lets a pending
// review's author delete it on a locked pull request without write, and
// after the head moved (believed; no capture shows either).
func TestPullRequestDeletePendingReviewBelieved(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	danas := startPending(t, f, world.Dana, "Later.")
	bobs := startPending(t, f, world.Bob, "Mine.")
	wantStatus(t, f.send(http.MethodPut, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")
	wantStatus(t, f.send(http.MethodDelete, world.Dana, reviews7+"/"+jsonNumber(danas["id"]), ""), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodDelete, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")
	head, _ := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any)
	f.append(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: fmt.Sprint(head["ref"]), Commits: []prdomain.PushedCommit{{Message: "More", Files: []prdomain.File{{Path: "more.txt", Content: "more\n"}}}}}))
	r := f.send(http.MethodDelete, world.Bob, reviews7+"/"+jsonNumber(bobs["id"]), "")
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["commit_id"] != bobs["commit_id"] {
		t.Errorf("the 200 after a push: %s, started on %v", r.Raw, bobs["commit_id"])
	}
}

// TestPullRequestDeletePendingReviewRefusals: what the captures show (401,
// 404, someone else's pending review as pulls/get-review's node 404) is
// answered so, an archived repository is the 403 the other writes give, and
// deleting a submitted review is not implemented, naming it; nothing is
// appended, and bob's pending review and its comment stand.
func TestPullRequestDeletePendingReviewRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pending := startPending(t, f, world.Bob, "")
	id := jsonNumber(pending["id"])
	one := reviews7 + "/" + id
	f.refused(t, http.MethodDelete, "", one, "", http.StatusUnauthorized)
	f.refused(t, http.MethodDelete, world.Bob, "/repos/acme/api/pulls/999/reviews/"+id, "", http.StatusNotFound)
	f.refused(t, http.MethodDelete, world.Bob, "/repos/acme/api/pulls/3/reviews/"+id, "", http.StatusNotFound)
	f.refused(t, http.MethodDelete, world.Bob, reviews7+"/99999", "", http.StatusNotFound)
	f.refused(t, http.MethodDelete, world.Frank, "/repos/acme/ops/pulls/2/reviews/1", "", http.StatusNotFound)
	// Someone else's pending review: the node 404 pulls/get-review gives,
	// even for someone with write.
	r := f.refused(t, http.MethodDelete, world.Alice, one, "", http.StatusNotFound)
	if !strings.Contains(r.Raw, fmt.Sprint(pending["node_id"])) {
		t.Errorf("alice deleting bob's pending review: %s", r.Raw)
	}
	// A submitted review, its author's or not.
	comment := reviewBy(t, f, "/repos/acme/api/pulls/7", world.Dana, "COMMENTED")
	for _, login := range []string{world.Dana, world.Alice} {
		r := f.refused(t, http.MethodDelete, login, reviews7+"/"+jsonNumber(comment["id"]), "", http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "submitted review") || str(t, r.object(t), "operation") != "pulls/delete-pending-review" {
			t.Errorf("%s deleting dana's submitted review: %s", login, r.Raw)
		}
	}
	// An archived repository is read-only.
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodDelete, world.Bob, one, "", http.StatusForbidden)

	if got := f.get(world.Bob, one).object(t); got["state"] != "PENDING" {
		t.Errorf("after the refusals: %v", got)
	}
	if n := len(f.get(world.Bob, one+"/comments").list(t)); n != 1 {
		t.Errorf("after the refusals the pending review has %d comments", n)
	}
	if got := f.get(world.Alice, reviews7+"/"+jsonNumber(comment["id"])).object(t); got["state"] != "COMMENTED" {
		t.Errorf("dana's review after the refusals: %v", got)
	}
}

// TestPullRequestDeletePendingReviewSpec: the operation as GitHub's pinned
// description (openapi.json, trimmed) documents it: no request body, and
// its responses.
func TestPullRequestDeletePendingReviewSpec(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string                     `json:"operationId"`
			RequestBody json.RawMessage            `json:"requestBody"`
			Responses   map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}"]["delete"]
	if op.OperationID != "pulls/delete-pending-review" || op.RequestBody != nil {
		t.Fatalf("DELETE .../reviews/{id} is %q, body %s", op.OperationID, op.RequestBody)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"200", "404", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// TestPullRequestDeletePendingReviewContract: the 200 as real GitHub sent it
// (captured: review-extras 079, admin deleting the pending review 066
// started with one inline comment and no body): the same id, PENDING, no
// submitted_at, X-Accepted-OAuth-Scopes "public_repo, repo"; the twin's
// with the same keys.
func TestPullRequestDeletePendingReviewContract(t *testing.T) {
	t.Parallel()
	started := readCapture(t, "../../../captures/20261202T040836Z-review-extras/066-admin-POST-repos-ghtwin-lab-sandbox-a-pulls-10-reviews.json")
	x := readCapture(t, "../../../captures/20261202T040836Z-review-extras/079-admin-DELETE-repos-ghtwin-lab-sandbox-a-pulls-10-reviews-614.json")
	if x.Request.Method != http.MethodDelete || started.Response.Status != http.StatusOK || x.Response.Status != http.StatusOK {
		t.Fatalf("the captures are %d and %s %d", started.Response.Status, x.Request.Method, x.Response.Status)
	}
	if started.Response.Body["id"] != x.Response.Body["id"] || x.Response.Body["state"] != "PENDING" || x.Response.Body["body"] != "" {
		t.Fatalf("the captured pending review and its deletion: %v\n%v", started.Response.Body, x.Response.Body)
	}
	if _, ok := x.Response.Body["submitted_at"]; ok {
		t.Fatal("the captured deletion has submitted_at")
	}
	captured := slices.Sorted(maps.Keys(x.Response.Body))
	scopes, sent := x.header("X-Accepted-OAuth-Scopes")
	if !sent || scopes != "public_repo, repo" {
		t.Fatalf("the captured X-Accepted-OAuth-Scopes: %q (sent %t)", scopes, sent)
	}
	if _, ok := x.header("Location"); ok {
		t.Fatal("the capture has a Location")
	}

	f := newBase(t)
	pending := startPending(t, f, world.Bob, "")
	r := f.send(http.MethodDelete, world.Bob, reviews7+"/"+jsonNumber(pending["id"]), "")
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if got["id"] != pending["id"] || got["state"] != "PENDING" || got["body"] != "" {
		t.Errorf("the 200: %s", r.Raw)
	}
	served := slices.Sorted(maps.Keys(got))
	var omitted []string
	if v := r.Header.Get("X-Twin-Omitted-Fields"); v != "" {
		omitted = strings.Split(v, ",")
	}
	if extra := diff(served, captured); len(extra) > 0 {
		t.Errorf("served keys the capture lacks: %v", extra)
	}
	if missing := diff(captured, append(slices.Clone(served), omitted...)); len(missing) > 0 {
		t.Errorf("captured keys neither served nor omitted: %v", missing)
	}
	if got, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(got) != 1 || got[0] != scopes {
		t.Errorf("X-Accepted-OAuth-Scopes %q (sent %t), captured %q", got, ok, scopes)
	}
	if r.Header.Get("Location") != "" {
		t.Errorf("Location %q", r.Header.Get("Location"))
	}
}
