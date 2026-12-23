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

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Submitting a pending review over REST (milestone 4, pulls/submit-review),
// in the base world as for pr_review_create_test.go: acme/api#7 is alice's,
// bob has write, dana base read.

// startPending has login start a pending review on acme/api#7 over REST
// (pulls/create-review without an event), body and one inline comment, and
// returns the 200's review.
func startPending(t *testing.T, f *fixture, login, body string) map[string]any {
	t.Helper()
	r := f.send(http.MethodPost, login, reviews7, `{"body":"`+body+`","comments":[{"path":"middleware.go","line":2,"body":"Pending line"}]}`)
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if got["state"] != "PENDING" {
		t.Fatalf("the pending review: %s", r.Raw)
	}
	return got
}

// commentsOf are review id's comments in acme/api#7's pulls/comments as
// login lists them.
func commentsOf(t *testing.T, f *fixture, login, id string) []map[string]any {
	t.Helper()
	var all, out []map[string]any
	if err := json.Unmarshal([]byte(f.get(login, "/repos/acme/api/pulls/7/comments?per_page=100").Raw), &all); err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		if jsonNumber(c["pull_request_review_id"]) == id {
			out = append(out, c)
		}
	}
	return out
}

// TestPullRequestSubmitReview: a pending review submitted is the domain's
// review_submitted naming it; the 200 is the review as pulls/get-review
// shows it, with the same id, node_id and comments, its new state, body and
// submitted_at (captured: review-extras 024). Before, only its author saw it
// and its comment; after, everyone who can see the pull request does, and
// the reviewer's own review request has ended.
func TestPullRequestSubmitReview(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Alice, reviewers7, `{"reviewers":["bob"]}`), http.StatusCreated, "")
	pending := startPending(t, f, world.Bob, "Thinking.")
	id := jsonNumber(pending["id"])
	one := reviews7 + "/" + id
	comments := f.get(world.Bob, one+"/comments").list(t)
	if len(comments) != 1 {
		t.Fatalf("the pending review's comments: %v", comments)
	}
	// Before: bob's alone.
	if s := f.get(world.Alice, one).Status; s != http.StatusNotFound {
		t.Errorf("alice reads the pending review: %d", s)
	}
	if n := len(commentsOf(t, f, world.Alice, id)) + len(commentsOf(t, f, world.Bob, id)); n != 0 {
		t.Errorf("a pending comment is listed %d times", n)
	}
	if users := requestedLogins(t, f.get(world.Alice, reviewers7).object(t)["users"]); !slices.Equal(users, []string{"bob"}) {
		t.Errorf("asked while pending: %v", users)
	}

	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Bob, one+"/events", `{"event":"REQUEST_CHANGES","body":"Submitted body"}`)
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{
		Repo: "acme/api", Number: 7, Review: int64(pending["id"].(float64)), State: prdomain.ChangesRequested, Body: "Submitted body", //nolint:forcetypeassert // a review's id is a number
	}})
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if jsonNumber(got["id"]) != id || got["node_id"] != pending["node_id"] || got["state"] != "CHANGES_REQUESTED" || got["body"] != "Submitted body" ||
		got["submitted_at"] == nil || got["commit_id"] != pending["commit_id"] || r.Header.Get("Location") != "" {
		t.Errorf("the 200: %s\npending: %v", r.Raw, pending)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || v[0] != "public_repo, repo" {
		t.Errorf("X-Accepted-OAuth-Scopes %v", v)
	}
	// After: everyone's, the same review and comment.
	for _, login := range []string{world.Alice, world.Bob, world.Dana} {
		read := f.get(login, one).object(t)
		if !slices.Equal(slices.Sorted(maps.Keys(read)), slices.Sorted(maps.Keys(got))) || !mapsEqualJSON(t, read, got) {
			t.Errorf("%s: the 200 isn't pulls/get-review's:\n%v\n%v", login, got, read)
		}
		listed := commentsOf(t, f, login, id)
		if len(listed) != 1 || jsonNumber(listed[0]["id"]) != jsonNumber(comments[0]["id"]) || listed[0]["body"] != "Pending line" ||
			listed[0]["created_at"] != comments[0]["created_at"] || jsonNumber(listed[0]["line"]) != "2" {
			t.Errorf("%s: the review's comments %v, want %v", login, listed, comments)
		}
		if findIn(f.get(login, reviews7+"?per_page=100").list(t), "id", got["id"]) == nil {
			t.Errorf("%s doesn't list the review", login)
		}
	}
	if users := requestedLogins(t, f.get(world.Alice, reviewers7).object(t)["users"]); len(users) != 0 {
		t.Errorf("bob is still asked after submitting: %v", users)
	}
	// A second submission: the review is submitted now.
	r = f.refused(t, http.MethodPost, world.Bob, one+"/events", `{"event":"COMMENT","body":"Again"}`, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "already submitted") {
		t.Errorf("a second submission: %q", msg)
	}
}

// TestPullRequestSubmitReviewKeepsBody: with no body sent, the pending
// review's body stands (believed; review-extras 024 sent one), and the
// author may submit their own pending review as a COMMENT.
func TestPullRequestSubmitReviewKeepsBody(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pending := startPending(t, f, world.Alice, "My notes.")
	r := f.send(http.MethodPost, world.Alice, reviews7+"/"+jsonNumber(pending["id"])+"/events", `{"event":"COMMENT"}`)
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["state"] != "COMMENTED" || got["body"] != "My notes." {
		t.Errorf("the 200: %s", r.Raw)
	}
}

// TestPullRequestSubmitReviewRefusals: what the captures show (401, 404,
// someone else's pending review as pulls/get-review's node 404) is answered
// so, a missing event is the decoder's 422, and a request for changes with
// no body is not implemented, naming it; nothing is appended.
func TestPullRequestSubmitReviewRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pending := startPending(t, f, world.Bob, "")
	id := jsonNumber(pending["id"])
	events := reviews7 + "/" + id + "/events"
	comment := `{"event":"COMMENT","body":"x"}`
	f.refused(t, http.MethodPost, "", events, comment, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/pulls/999/reviews/"+id+"/events", comment, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/pulls/3/reviews/"+id+"/events", comment, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Bob, reviews7+"/99999/events", comment, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Frank, "/repos/acme/ops/pulls/2/reviews/1/events", comment, http.StatusNotFound)
	// Someone else's pending review: the node 404 pulls/get-review gives.
	r := f.refused(t, http.MethodPost, world.Alice, events, comment, http.StatusNotFound)
	if !strings.Contains(r.Raw, fmt.Sprint(pending["node_id"])) {
		t.Errorf("alice submitting bob's pending review: %s", r.Raw)
	}
	// The event is required (the decoder's answer).
	f.refused(t, http.MethodPost, world.Bob, events, `{"body":"x"}`, http.StatusUnprocessableEntity)
	for _, c := range []struct{ body, says string }{
		{`{"event":"REQUEST_CHANGES"}`, "without a body"},
		{`{"event":"REQUEST_CHANGES","body":""}`, "without a body"},
	} {
		r := f.refused(t, http.MethodPost, world.Bob, events, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) || str(t, r.object(t), "operation") != "pulls/submit-review" {
			t.Errorf("%s: %s, want it to say %q", c.body, r.Raw, c.says)
		}
	}
}

// TestPullRequestSubmitReviewUnmodelled: the refusals of the pull request's
// state and of its author's own pending review, none captured, are not
// implemented, naming them, and an archived repository is the 403 the other
// writes give; nothing is appended, and bob's pending review is still
// pending and his alone.
func TestPullRequestSubmitReviewUnmodelled(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pending := startPending(t, f, world.Bob, "")
	id := jsonNumber(pending["id"])
	events := events7(pending)
	comment := `{"event":"COMMENT","body":"x"}`

	// The author's verdict on their own pull request, and an empty body
	// for a pending review with a body.
	own := events7(startPending(t, f, world.Alice, "Mine."))
	for _, c := range []struct{ body, says string }{
		{`{"event":"APPROVE"}`, "own pull request"},
		{`{"event":"REQUEST_CHANGES","body":"x"}`, "own pull request"},
		{`{"event":"COMMENT","body":""}`, "empty body"},
	} {
		r := f.refused(t, http.MethodPost, world.Alice, own, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) {
			t.Errorf("alice %s: %q, want it to say %q", c.body, msg, c.says)
		}
	}

	// A member of a team asked to review.
	wantStatus(t, f.send(http.MethodPost, world.Alice, reviewers7, `{"team_reviewers":["engineering"]}`), http.StatusCreated, "")
	r := f.refused(t, http.MethodPost, world.Bob, events, comment, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "team is asked") {
		t.Errorf("with a team asked: %q", msg)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Alice, reviewers7, `{"reviewers":[],"team_reviewers":["engineering"]}`), http.StatusOK, "")

	// A locked conversation: dana (read) has a pending review from before.
	danas := events7(startPending(t, f, world.Dana, "Later."))
	wantStatus(t, f.send(http.MethodPut, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")
	r = f.refused(t, http.MethodPost, world.Dana, danas, comment, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "locked") {
		t.Errorf("locked: %q", msg)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")

	// The head moved since the review was started.
	head, _ := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any)
	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"` + fmt.Sprint(head["ref"]) +
		`","commits":[{"message":"More","files":[{"path":"more.txt","content":"more\n"}]}]}}`)
	r = f.refused(t, http.MethodPost, world.Bob, events, comment, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "earlier commit than the head") {
		t.Errorf("after a push: %q", msg)
	}

	// An archived repository is read-only.
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPost, world.Bob, events, comment, http.StatusForbidden)

	// The pending review is still pending, and still bob's alone.
	if got := f.get(world.Bob, reviews7+"/"+id).object(t); got["state"] != "PENDING" {
		t.Errorf("after the refusals: %v", got)
	}
	if s := f.get(world.Alice, reviews7+"/"+id).Status; s != http.StatusNotFound {
		t.Errorf("alice reads it after the refusals: %d", s)
	}
}

// events7 is the submission path of a pending review on acme/api#7.
func events7(review map[string]any) string {
	return reviews7 + "/" + jsonNumber(review["id"]) + "/events"
}

// TestPullRequestSubmitReviewSpec: the operation as GitHub's pinned
// description (openapi.json, trimmed) documents it: a required body with
// body and a required event, and its responses.
func TestPullRequestSubmitReviewSpec(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			RequestBody struct {
				Required bool `json:"required"`
				Content  map[string]struct {
					Schema struct {
						Properties map[string]struct {
							Enum []string `json:"enum"`
						} `json:"properties"`
						Required []string `json:"required"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/events"]["post"]
	if op.OperationID != "pulls/submit-review" || !op.RequestBody.Required {
		t.Fatalf("POST .../events is %q, body required %t", op.OperationID, op.RequestBody.Required)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"body", "event"}) || !slices.Equal(schema.Required, []string{"event"}) {
		t.Errorf("the body's properties: %v, required %v", got, schema.Required)
	}
	if got := schema.Properties["event"].Enum; !slices.Equal(got, []string{"APPROVE", "REQUEST_CHANGES", "COMMENT"}) {
		t.Errorf("event's enum: %v", got)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"200", "403", "404", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// TestPullRequestSubmitReviewContract: the 200 as real GitHub sent it
// (captured: review-extras 024, bravo submitting 007's pending review as
// COMMENT with a new body), the twin's with the same keys, the review's
// identity kept, and X-Accepted-OAuth-Scopes "public_repo, repo".
func TestPullRequestSubmitReviewContract(t *testing.T) {
	t.Parallel()
	started := readCapture(t, "../../../captures/20261202T040836Z-review-extras/007-bravo-POST-repos-ghtwin-lab-sandbox-a-pulls-10-reviews.json")
	x := readCapture(t, "../../../captures/20261202T040836Z-review-extras/024-bravo-POST-repos-ghtwin-lab-sandbox-a-pulls-10-reviews-61445.json")
	if started.Response.Status != http.StatusOK || x.Response.Status != http.StatusOK {
		t.Fatalf("the captures are %d and %d", started.Response.Status, x.Response.Status)
	}
	if started.Response.Body["id"] != x.Response.Body["id"] || started.Response.Body["node_id"] != x.Response.Body["node_id"] ||
		started.Response.Body["state"] != "PENDING" || x.Response.Body["state"] != "COMMENTED" || x.Response.Body["body"] != "Submitted body" {
		t.Fatalf("the captured pending review and its submission: %v\n%v", started.Response.Body, x.Response.Body)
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
	pending := startPending(t, f, world.Bob, "Pending body")
	r := f.send(http.MethodPost, world.Bob, events7(pending), `{"event":"COMMENT","body":"Submitted body"}`)
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if got["id"] != pending["id"] || got["node_id"] != pending["node_id"] || got["state"] != "COMMENTED" || got["body"] != "Submitted body" {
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
