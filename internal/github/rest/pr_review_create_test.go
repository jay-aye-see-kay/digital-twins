package rest

import (
	"encoding/json"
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

// Creating a review over REST (milestone 4, pulls/create-review), in the
// base world: acme/api#7 is alice's, open, adding middleware.go (16 lines,
// all on the RIGHT); bob has write, dana base read, erin is a non-member;
// acme/api#10 is locked; acme/ops is private.

const reviews7 = "/repos/acme/api/pulls/7/reviews"

// head7 is acme/api#7's head SHA.
func head7(t *testing.T, f *fixture) string {
	t.Helper()
	head, ok := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any)
	if !ok {
		t.Fatal("no head")
	}
	return str(t, head, "sha")
}

// TestPullRequestCreateReview: a review with an event is the domain's
// review_submitted, its comments placed at lines (a range by start_line) on
// the side given, answered 200 with the review as pulls/get-review shows it
// (captured: pr-bumps 239, diffs 061); the reviewer's own review request
// ends.
func TestPullRequestCreateReview(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Alice, reviewers7, `{"reviewers":["bob"]}`), http.StatusCreated, "")
	head := head7(t, f)
	var r reply
	evs := twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Bob, reviews7, `{"commit_id":"`+strings.ToUpper(head)+`","body":"Please change these.","event":"REQUEST_CHANGES","comments":[`+
			`{"path":"middleware.go","line":14,"side":"RIGHT","body":"On the log line."},`+
			`{"path":"middleware.go","start_line":11,"start_side":"RIGHT","line":13,"body":"On the handler."}]}`)
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{
		Repo: "acme/api", Number: 7, State: prdomain.ChangesRequested, Body: "Please change these.",
		Comments: []prdomain.InlineComment{
			{Path: "middleware.go", Line: 14, Side: prdomain.Right, Body: "On the log line."},
			{Path: "middleware.go", StartLine: 11, Line: 13, Body: "On the handler."},
		},
	}})
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if jsonNumber(got["id"]) != jsonNumber(float64(evs[0].Seq)) || got["state"] != "CHANGES_REQUESTED" || got["commit_id"] != head || got["submitted_at"] == nil || r.Header.Get("Location") != "" {
		t.Errorf("the 200: %s", r.Raw)
	}
	read := f.get(world.Bob, reviews7+"/"+jsonNumber(got["id"])).object(t)
	if !slices.Equal(slices.Sorted(maps.Keys(read)), slices.Sorted(maps.Keys(got))) || !mapsEqualJSON(t, read, got) {
		t.Errorf("the 200 isn't pulls/get-review's:\n%v\n%v", got, read)
	}
	var all, comments []map[string]any
	if err := json.Unmarshal([]byte(f.get(world.Alice, "/repos/acme/api/pulls/7/comments").Raw), &all); err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		if jsonNumber(c["pull_request_review_id"]) == jsonNumber(got["id"]) {
			comments = append(comments, c)
		}
	}
	if len(comments) != 2 || jsonNumber(comments[0]["line"]) != "14" || comments[0]["side"] != "RIGHT" ||
		jsonNumber(comments[1]["start_line"]) != "11" || jsonNumber(comments[1]["line"]) != "13" || comments[1]["start_side"] != "RIGHT" {
		for _, c := range comments {
			t.Errorf("the review's comment: line %v start_line %v side %v start_side %v", c["line"], c["start_line"], c["side"], c["start_side"])
		}
	}
	if l := f.get(world.Alice, reviewers7).object(t); len(requestedLogins(t, l["users"])) != 0 {
		t.Errorf("bob is still asked after reviewing: %v", l)
	}
}

// TestPullRequestCreatePendingReview: without an event the review is
// review_started, a PENDING review without submitted_at that only its author
// sees (captured: review-extras 007); a second review while it is pending is
// a refusal no capture shows.
func TestPullRequestCreatePendingReview(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Dana, reviews7, `{"body":"Later.","comments":[{"path":"middleware.go","line":2,"body":"Pending line"}]}`)
	}, twintest.Want{Actor: world.Dana, Payload: prdomain.ReviewStarted{
		Repo: "acme/api", Number: 7, Body: "Later.", Comments: []prdomain.InlineComment{{Path: "middleware.go", Line: 2, Body: "Pending line"}},
	}})
	wantStatus(t, r, http.StatusOK, "")
	pending := r.object(t)
	if _, ok := pending["submitted_at"]; ok || pending["state"] != "PENDING" {
		t.Errorf("the pending review: %s", r.Raw)
	}
	id := jsonNumber(pending["id"])
	if s := f.get(world.Dana, reviews7+"/"+id).Status; s != http.StatusOK {
		t.Errorf("its author reads it: %d", s)
	}
	if s := f.get(world.Alice, reviews7+"/"+id).Status; s != http.StatusNotFound {
		t.Errorf("another reads it: %d", s)
	}
	// A second review while one is pending is a refusal no capture shows.
	r = f.refused(t, http.MethodPost, world.Dana, reviews7, `{"body":"Now.","event":"COMMENT"}`, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "pending review") {
		t.Errorf("a second review while pending: %q", msg)
	}
}

// mapsEqualJSON compares two decoded JSON objects.
func mapsEqualJSON(t *testing.T, a, b map[string]any) bool {
	t.Helper()
	x, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(x) == string(y)
}

// TestPullRequestCreateReviewOwnApproval: the author's approval is GitHub's
// 422 (captured: pr-bumps 319), appending nothing.
func TestPullRequestCreateReviewOwnApproval(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.refused(t, http.MethodPost, world.Alice, reviews7, `{"event":"APPROVE"}`, http.StatusUnprocessableEntity)
	var body struct {
		Message          string   `json:"message"`
		DocumentationURL string   `json:"documentation_url"`
		Status           string   `json:"status"`
		Errors           []string `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.Raw), &body); err != nil {
		t.Fatal(err)
	}
	if body.Message != "Unprocessable Entity" || body.Status != "422" || !slices.Equal(body.Errors, []string{"Review Can not approve your own pull request"}) ||
		body.DocumentationURL != "https://docs.github.com/rest/pulls/reviews#create-a-review-for-a-pull-request" {
		t.Errorf("the 422: %s", r.Raw)
	}
	if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %q", got)
	}
}

// TestPullRequestCreateReviewRefusals: what the captures show GitHub
// answering (401, 404, the archived 403) is answered so; what the twin
// doesn't model, or no capture shows, is not implemented, naming it, before
// anything is appended.
func TestPullRequestCreateReviewRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := head7(t, f)
	comment := `{"event":"COMMENT","body":"x"}`
	f.refused(t, http.MethodPost, "", reviews7, comment, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/pulls/999/reviews", comment, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Frank, "/repos/acme/ops/pulls/2/reviews", comment, http.StatusNotFound)
	line := func(extra string) string {
		return `{"event":"COMMENT","comments":[{"path":"middleware.go","body":"x"` + extra + `}]}`
	}
	for _, c := range []struct{ login, path, body, says string }{
		{world.Alice, reviews7, `{"event":"REQUEST_CHANGES","body":"Mine."}`, "own pull request"},
		{world.Bob, reviews7, `{"event":"COMMENT","body":"x","commit_id":"0123456789abcdef0123456789abcdef01234567"}`, "not one of the pull request's commits"},
		{world.Bob, reviews7, `{"commit_id":"0123456789abcdef0123456789abcdef01234567"}`, "not one of the pull request's commits"},
		{world.Bob, reviews7, `{"event":"REQUEST_CHANGES"}`, "without a body"},
		{world.Bob, reviews7, `{"event":"COMMENT"}`, "refuses"},
		{world.Bob, reviews7, line(`,"position":3,"line":3`), "also names a line"},
		{world.Bob, reviews7, line(`,"position":0`), "position below 1"},
		{world.Bob, reviews7, line(`,"position":17`), "names no line"},
		{world.Bob, reviews7, line(``), "neither line nor position"},
		{world.Bob, reviews7, line(`,"line":14,"start_line":12,"start_side":"LEFT"`), "refuses"}, // an added file has no old side
		{world.Bob, reviews7, line(`,"line":14,"start_side":"RIGHT"`), "start_side without start_line"},
		{world.Bob, reviews7, line(`,"line":14,"start_line":0`), "start_line below 1"},
		{world.Bob, reviews7, line(`,"line":40`), "refuses"},
		{world.Bob, reviews7, line(`,"line":4,"side":"LEFT"`), "refuses"},
		{world.Bob, reviews7, line(`,"line":4,"side":"middle"`), "refuses"},
		{world.Bob, reviews7, `{"event":"COMMENT","comments":[{"path":"nothing.go","line":1,"body":"x"}]}`, "refuses"},
	} {
		r := f.refused(t, http.MethodPost, c.login, c.path, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) || str(t, r.object(t), "operation") != "pulls/create-review" {
			t.Errorf("%s %s: %s, want it to say %q", c.login, c.body, r.Raw, c.says)
		}
	}
	// The head's SHA is accepted; an unknown event is the decoder's.
	wantStatus(t, f.send(http.MethodPost, world.Bob, reviews7, `{"event":"APPROVE","commit_id":"`+head+`"}`), http.StatusOK, "")
	f.refused(t, http.MethodPost, world.Bob, reviews7, `{"event":"DISMISS"}`, http.StatusNotImplemented)

	// A locked conversation: only write may review (the domain's rule; no
	// capture shows GitHub's answer).
	wantStatus(t, f.send(http.MethodPut, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")
	r := f.refused(t, http.MethodPost, world.Dana, reviews7, comment, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "locked") {
		t.Errorf("locked: %q", msg)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")

	// A member of a team under the one asked to review: whether their review
	// ends its request isn't modelled.
	wantStatus(t, f.send(http.MethodPost, world.Alice, reviewers7, `{"team_reviewers":["engineering"]}`), http.StatusCreated, "")
	r = f.refused(t, http.MethodPost, world.Mia, reviews7, comment, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "by a member of a team under it") {
		t.Errorf("with a team asked: %q", msg)
	}

	// An archived repository is read-only: the 403 the other pull request
	// writes give.
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPost, world.Bob, reviews7, comment, http.StatusForbidden)
}

// TestPullRequestCreateReviewSpec: the operation as GitHub's pinned
// description (openapi.json, trimmed) documents it: its body's properties,
// none required, the comments' properties, and its responses.
func TestPullRequestCreateReviewSpec(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	type props struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			RequestBody struct {
				Required bool `json:"required"`
				Content  map[string]struct {
					Schema props `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/reviews"]["post"]
	if op.OperationID != "pulls/create-review" || op.RequestBody.Required {
		t.Fatalf("POST .../reviews is %q, body required %t", op.OperationID, op.RequestBody.Required)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"body", "comments", "commit_id", "event"}) || len(schema.Required) != 0 {
		t.Errorf("the body's properties: %v, required %v", got, schema.Required)
	}
	var comments struct {
		Items props `json:"items"`
	}
	if err := json.Unmarshal(schema.Properties["comments"], &comments); err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(comments.Items.Properties)); !slices.Equal(got, []string{"body", "line", "path", "position", "side", "start_line", "start_side"}) ||
		!slices.Equal(slices.Sorted(slices.Values(comments.Items.Required)), []string{"body", "path"}) {
		t.Errorf("a comment's properties: %v, required %v", got, comments.Items.Required)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"200", "403", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// TestPullRequestCreateReviewContract: the 200 as real GitHub sent it
// (captured: pr-bumps 239, bravo's comment review with two inline comments;
// diffs 061, with the head's commit_id and no body), the twin's with the
// same keys as pulls/get-review and X-Accepted-OAuth-Scopes "".
func TestPullRequestCreateReviewContract(t *testing.T) {
	t.Parallel()
	x := readCapture(t, "../../../captures/20261129T034738Z-pr-bumps/239-bravo-POST-repos-ghtwin-lab-sandbox-a-pulls-1-reviews.json")
	d := readCapture(t, "../../../captures/20261201T082010Z-diffs/061-bravo-POST-repos-ghtwin-lab-sandbox-a-pulls-7-reviews.json")
	own := readCapture(t, "../../../captures/20261129T034738Z-pr-bumps/319-alpha-POST-repos-ghtwin-lab-sandbox-a-pulls-1-reviews.json")
	if x.Response.Status != http.StatusOK || d.Response.Status != http.StatusOK || own.Response.Status != http.StatusUnprocessableEntity {
		t.Fatalf("the captures are %d, %d and %d", x.Response.Status, d.Response.Status, own.Response.Status)
	}
	captured := slices.Sorted(maps.Keys(x.Response.Body))
	if dk := slices.Sorted(maps.Keys(d.Response.Body)); !slices.Equal(dk, captured) {
		t.Fatalf("the captures' keys differ: %v, %v", captured, dk)
	}
	if errs, _ := own.Response.Body["errors"].([]any); len(errs) != 1 || errs[0] != msgOwnApproval || own.Response.Body["message"] != "Unprocessable Entity" {
		t.Fatalf("the captured refusal: %v", own.Response.Body)
	}
	scopes, sent := x.header("X-Accepted-OAuth-Scopes")
	if !sent || scopes != "" {
		t.Fatalf("the captured X-Accepted-OAuth-Scopes: %q (sent %t)", scopes, sent)
	}
	if _, ok := x.header("Location"); ok {
		t.Fatal("the capture has a Location")
	}

	f := newBase(t)
	r := f.send(http.MethodPost, world.Bob, reviews7, `{"commit_id":"`+head7(t, f)+`","body":"","event":"COMMENT","comments":[{"path":"middleware.go","line":14,"side":"RIGHT","body":"x"}]}`)
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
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
