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

// Dismissing a review over REST (milestone 4, pulls/dismiss-review), in the
// base world as for pr_review_create_test.go: acme/api#7 is alice's, with
// dana's comment-only review; alice, bob have write, dana base read;
// acme/api#3 has bob's approval dismissed as stale, and #9 bob's request
// for changes alice dismissed.

// submitted has bob create a review with event and body on acme/api#7
// over REST and returns the 200's review.
func submitted(t *testing.T, f *fixture, event, body string) map[string]any {
	t.Helper()
	r := f.send(http.MethodPost, world.Bob, reviews7, `{"event":"`+event+`","body":"`+body+`"}`)
	wantStatus(t, r, http.StatusOK, "")
	return r.object(t)
}

// dismissals7 is the dismissal path of a review on acme/api#7.
func dismissals7(review map[string]any) string {
	return reviews7 + "/" + jsonNumber(review["id"]) + "/dismissals"
}

// reviewBy is the first review of pull request path (".../pulls/N") by
// login in state, as alice lists them.
func reviewBy(t *testing.T, f *fixture, path, login, state string) map[string]any {
	t.Helper()
	for _, r := range f.get(world.Alice, path+"/reviews?per_page=100").list(t) {
		if u, _ := r["user"].(map[string]any); u["login"] == login && r["state"] == state {
			return r
		}
	}
	t.Fatalf("%s has no %s review by %s", path, state, login)
	return nil
}

// TestPullRequestDismissReview: an approval dismissed is the domain's
// review_dismissed with the message; the 200 is the review as
// pulls/get-review shows it to everyone after, DISMISSED with its own body,
// submitted_at and commit (captured: review-extras 106); the pull request's
// issue events gain review_dismissed with the message; a second dismissal is
// a refusal no capture shows.
func TestPullRequestDismissReview(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	approval := submitted(t, f, "APPROVE", "Ship it.")
	id := jsonNumber(approval["id"])
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Alice, dismissals7(approval), `{"message":"Approved before the logging change.","event":"DISMISS"}`)
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.ReviewDismissed{
		Repo: "acme/api", Number: 7, Review: int64(approval["id"].(float64)), Message: "Approved before the logging change.", //nolint:forcetypeassert // a review's id is a number
	}})
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if jsonNumber(got["id"]) != id || got["node_id"] != approval["node_id"] || got["state"] != "DISMISSED" || got["body"] != "Ship it." ||
		got["submitted_at"] != approval["submitted_at"] || got["commit_id"] != approval["commit_id"] || r.Header.Get("Location") != "" {
		t.Errorf("the 200: %s\nthe approval: %v", r.Raw, approval)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %v, want present and empty", v)
	}
	// erin, a non-member, reads bob's author_association as COLLABORATOR
	// where members read MEMBER (bob's membership is private), so the 200
	// is compared with the members' reads, and she sees it dismissed too.
	for _, login := range []string{world.Alice, world.Bob, world.Dana, world.Erin} {
		read := f.get(login, reviews7+"/"+id).object(t)
		if login == world.Erin {
			if read["state"] != "DISMISSED" || read["body"] != "Ship it." || read["id"] != got["id"] {
				t.Errorf("erin reads %v", read)
			}
			continue
		}
		if !slices.Equal(slices.Sorted(maps.Keys(read)), slices.Sorted(maps.Keys(got))) || !mapsEqualJSON(t, read, got) {
			t.Errorf("%s: the 200 isn't pulls/get-review's:\n%v\n%v", login, got, read)
		}
		if listed := findIn(f.get(login, reviews7+"?per_page=100").list(t), "id", got["id"]); listed == nil || listed["state"] != "DISMISSED" {
			t.Errorf("%s lists %v", login, listed)
		}
	}
	var dismissed map[string]any
	for _, ev := range f.get(world.Dana, "/repos/acme/api/issues/7/events?per_page=100").list(t) {
		if ev["event"] == "review_dismissed" {
			dismissed = ev
		}
	}
	d, _ := dismissed["dismissed_review"].(map[string]any)
	actor, _ := dismissed["actor"].(map[string]any)
	if d == nil || jsonNumber(d["review_id"]) != id || d["dismissal_message"] != "Approved before the logging change." || actor["login"] != world.Alice {
		t.Errorf("the review_dismissed issue event: %v", dismissed)
	}
	r = f.refused(t, http.MethodPut, world.Alice, dismissals7(approval), `{"message":"Again."}`, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "already dismissed") {
		t.Errorf("a second dismissal: %q", msg)
	}
}

// TestPullRequestDismissReviewRequestForChanges: the reviewer's own request
// for changes dismissed without event (the description leaves it optional),
// as review-extras 106's change request but by its author.
func TestPullRequestDismissReviewRequestForChanges(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	rc := submitted(t, f, "REQUEST_CHANGES", "Use a structured logger.")
	r := f.send(http.MethodPut, world.Bob, dismissals7(rc), `{"message":"Not needed after all."}`)
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); got["state"] != "DISMISSED" || got["body"] != "Use a structured logger." {
		t.Errorf("the 200: %s", r.Raw)
	}
}

// TestPullRequestDismissReviewRefusals: what the captures show (401, 404,
// someone else's pending review as pulls/get-review's node 404) is answered
// so, a body without message is the decoder's 422 (another event its 501), an
// archived repository the 403 the other writes give, and every refusal no
// capture shows is not implemented, naming it; nothing is appended, and
// bob's approval stands for everyone.
func TestPullRequestDismissReviewRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	approval := submitted(t, f, "APPROVE", "")
	id := jsonNumber(approval["id"])
	path := dismissals7(approval)
	msg := `{"message":"x"}`
	f.refused(t, http.MethodPut, "", path, msg, http.StatusUnauthorized)
	f.refused(t, http.MethodPut, world.Alice, "/repos/acme/api/pulls/999/reviews/"+id+"/dismissals", msg, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Alice, "/repos/acme/api/pulls/3/reviews/"+id+"/dismissals", msg, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Alice, reviews7+"/99999/dismissals", msg, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Frank, "/repos/acme/ops/pulls/2/reviews/1/dismissals", msg, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Alice, path, `{"event":"DISMISS"}`, http.StatusUnprocessableEntity)
	// Another event fails the description's enum: the twin's answer to a
	// body ogen refuses, as for every operation (GitHub's isn't captured).
	f.refused(t, http.MethodPut, world.Alice, path, `{"message":"x","event":"APPROVE"}`, http.StatusNotImplemented)

	// Someone else's pending review: the node 404 pulls/get-review gives.
	danas := startPending(t, f, world.Dana, "Later.")
	r := f.refused(t, http.MethodPut, world.Alice, dismissals7(danas), msg, http.StatusNotFound)
	if !strings.Contains(r.Raw, fmt.Sprint(danas["node_id"])) {
		t.Errorf("alice dismissing dana's pending review: %s", r.Raw)
	}

	bobs := startPending(t, f, world.Bob, "Mine, pending.")
	comment := reviewBy(t, f, "/repos/acme/api/pulls/7", world.Dana, "COMMENTED")
	stale := reviewBy(t, f, "/repos/acme/api/pulls/3", world.Bob, "DISMISSED")
	byHand := reviewBy(t, f, "/repos/acme/api/pulls/9", world.Bob, "DISMISSED")
	for _, c := range []struct{ login, path, body, says string }{
		{world.Dana, path, msg, "without write"},
		{world.Bob, dismissals7(bobs), msg, "pending review"},
		{world.Alice, dismissals7(comment), msg, "comment-only"},
		{world.Alice, "/repos/acme/api/pulls/3/reviews/" + jsonNumber(stale["id"]) + "/dismissals", msg, "already dismissed"},
		{world.Alice, "/repos/acme/api/pulls/9/reviews/" + jsonNumber(byHand["id"]) + "/dismissals", msg, "already dismissed"},
		{world.Alice, path, `{"message":""}`, "empty or blank message"},
		{world.Alice, path, `{"message":" \n"}`, "empty or blank message"},
	} {
		r := f.refused(t, http.MethodPut, c.login, c.path, c.body, http.StatusNotImplemented)
		if got := str(t, r.object(t), "message"); !strings.Contains(got, c.says) || str(t, r.object(t), "operation") != "pulls/dismiss-review" {
			t.Errorf("%s %s %s: %s, want it to say %q", c.login, c.path, c.body, r.Raw, c.says)
		}
	}

	// An archived repository is read-only.
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPut, world.Alice, path, msg, http.StatusForbidden)

	for _, login := range []string{world.Alice, world.Bob, world.Dana} {
		if got := f.get(login, reviews7+"/"+id).object(t); got["state"] != "APPROVED" {
			t.Errorf("%s after the refusals: %v", login, got)
		}
	}
	if got := f.get(world.Dana, reviews7+"/"+jsonNumber(danas["id"])).object(t); got["state"] != "PENDING" {
		t.Errorf("dana's pending review after the refusals: %v", got)
	}
	if got := f.get(world.Bob, reviews7+"/"+jsonNumber(bobs["id"])).object(t); got["state"] != "PENDING" {
		t.Errorf("bob's pending review after the refusals: %v", got)
	}
}

// TestPullRequestDismissReviewSpec: the operation as GitHub's pinned
// description (openapi.json, trimmed) documents it: a required body with a
// required message and an optional event that can only be DISMISS, and its
// responses.
func TestPullRequestDismissReviewSpec(t *testing.T) {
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
	op := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}/dismissals"]["put"]
	if op.OperationID != "pulls/dismiss-review" || !op.RequestBody.Required {
		t.Fatalf("PUT .../dismissals is %q, body required %t", op.OperationID, op.RequestBody.Required)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"event", "message"}) || !slices.Equal(schema.Required, []string{"message"}) {
		t.Errorf("the body's properties: %v, required %v", got, schema.Required)
	}
	if got := schema.Properties["event"].Enum; !slices.Equal(got, []string{"DISMISS"}) {
		t.Errorf("event's enum: %v", got)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"200", "404", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// TestPullRequestDismissReviewContract: the 200s as real GitHub sent them
// (captured: pr-bumps 351 and review-extras 106, a request for changes, and
// review-decision 088, an approval with no body; each admin's, with
// "event":"DISMISS"): DISMISSED with the review's own body, not the message,
// and X-Accepted-OAuth-Scopes ""; the twin's with the same keys.
func TestPullRequestDismissReviewContract(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, c := range []struct{ path, event, body string }{
		{"../../../captures/20261129T034738Z-pr-bumps/351-admin-PUT-repos-ghtwin-lab-sandbox-a-pulls-1-reviews-6101309.json", "REQUEST_CHANGES", "Changes, please."},
		{"../../../captures/20261202T040836Z-review-extras/106-admin-PUT-repos-ghtwin-lab-sandbox-a-pulls-10-reviews-614461.json", "REQUEST_CHANGES", "Change it"},
		{"../../../captures/20261129T035127Z-review-decision/088-admin-PUT-repos-ghtwin-lab-sandbox-b-pulls-1-reviews-6101308.json", "APPROVE", ""},
	} {
		x := readCapture(t, c.path)
		if x.Request.Method != http.MethodPut || x.Response.Status != http.StatusOK || x.Response.Body["state"] != "DISMISSED" || x.Response.Body["body"] != c.body {
			t.Fatalf("%s: %s %d %v", c.path, x.Request.Method, x.Response.Status, x.Response.Body)
		}
		captured := slices.Sorted(maps.Keys(x.Response.Body))
		scopes, sent := x.header("X-Accepted-OAuth-Scopes")
		if !sent || scopes != "" {
			t.Fatalf("%s: X-Accepted-OAuth-Scopes %q (sent %t)", c.path, scopes, sent)
		}
		if _, ok := x.header("Location"); ok {
			t.Fatalf("%s has a Location", c.path)
		}

		review := submitted(t, f, c.event, c.body)
		r := f.send(http.MethodPut, world.Owner, dismissals7(review), `{"message":"Dismissed by the contract.","event":"DISMISS"}`)
		wantStatus(t, r, http.StatusOK, "")
		got := r.object(t)
		if got["state"] != "DISMISSED" || got["body"] != c.body || got["id"] != review["id"] {
			t.Errorf("%s: the 200: %s", c.path, r.Raw)
		}
		served := slices.Sorted(maps.Keys(got))
		var omitted []string
		if v := r.Header.Get("X-Twin-Omitted-Fields"); v != "" {
			omitted = strings.Split(v, ",")
		}
		if extra := diff(served, captured); len(extra) > 0 {
			t.Errorf("%s: served keys the capture lacks: %v", c.path, extra)
		}
		if missing := diff(captured, append(slices.Clone(served), omitted...)); len(missing) > 0 {
			t.Errorf("%s: captured keys neither served nor omitted: %v", c.path, missing)
		}
		if got, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(got) != 1 || got[0] != scopes {
			t.Errorf("%s: X-Accepted-OAuth-Scopes %q (sent %t), captured %q", c.path, got, ok, scopes)
		}
		if r.Header.Get("Location") != "" {
			t.Errorf("%s: Location %q", c.path, r.Header.Get("Location"))
		}
	}
}
