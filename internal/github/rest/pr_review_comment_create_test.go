package rest

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Creating a review comment over REST (milestone 4,
// pulls/create-review-comment), in the base world as for
// pr_review_create_test.go: acme/api#7 is alice's, adding middleware.go (16
// lines, all on the RIGHT); bob has write, dana base read, erin is a
// non-member.

const comments7 = "/repos/acme/api/pulls/7/comments"

// lineComment is a body for pulls/create-review-comment at line of
// middleware.go on head, with extra fields.
func lineComment(head, body string, line int, extra string) string {
	return `{"commit_id":"` + head + `","path":"middleware.go","line":` + jsonNumber(float64(line)) + `,"body":"` + body + `"` + extra + `}`
}

// TestPullRequestCreateReviewComment: a comment on its own is the domain's
// review_submitted, COMMENTED with no body and the one comment (a range by
// start_line and start_side here); the 201 is the comment as
// pulls/get-review-comment shows it, with its Location, in a review of its
// own (captured: review-extras 052). The pull request's author may comment
// too, and the commenter's own review request ends.
func TestPullRequestCreateReviewComment(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Alice, reviewers7, `{"reviewers":["bob"]}`), http.StatusCreated, "")
	head := head7(t, f)
	var r reply
	writes := twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Bob, comments7, lineComment(strings.ToUpper(head), "Three lines", 13, `,"start_line":11,"start_side":"RIGHT","side":"RIGHT"`))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{
		Repo: "acme/api", Number: 7, State: prdomain.Commented,
		Comments: []prdomain.InlineComment{{Path: "middleware.go", StartLine: 11, Line: 13, Side: prdomain.Right, Body: "Three lines"}},
	}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	id := jsonNumber(float64(ids.Child(writes[0].Seq, 1)))
	if jsonNumber(got["id"]) != id || jsonNumber(got["pull_request_review_id"]) != jsonNumber(float64(writes[0].Seq)) ||
		jsonNumber(got["start_line"]) != "11" || jsonNumber(got["line"]) != "13" || got["start_side"] != "RIGHT" || got["side"] != "RIGHT" ||
		got["subject_type"] != "line" || got["commit_id"] != head || got["body"] != "Three lines" {
		t.Errorf("the 201: %s", r.Raw)
	}
	if _, ok := got["in_reply_to_id"]; ok {
		t.Errorf("a new thread has in_reply_to_id: %s", r.Raw)
	}
	if loc := r.Header.Get("Location"); loc != got["url"] || !strings.HasSuffix(loc, "/repos/acme/api/pulls/comments/"+id) {
		t.Errorf("Location %q, url %v", loc, got["url"])
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %v", v)
	}
	read := f.get(world.Dana, "/repos/acme/api/pulls/comments/"+id).object(t)
	if !slices.Equal(slices.Sorted(maps.Keys(read)), slices.Sorted(maps.Keys(got))) || !mapsEqualJSON(t, read, got) {
		t.Errorf("the 201 isn't pulls/get-review-comment's:\n%v\n%v", got, read)
	}
	review := f.get(world.Dana, reviews7+"/"+jsonNumber(got["pull_request_review_id"])).object(t)
	if review["state"] != "COMMENTED" || review["body"] != "" {
		t.Errorf("its review: %v", review)
	}
	if l := f.get(world.Alice, reviewers7).object(t); len(requestedLogins(t, l["users"])) != 0 {
		t.Errorf("bob is still asked after commenting: %v", l)
	}
	// The author comments on a file of her own pull request (captured
	// shape: review-extras 038).
	r = f.send(http.MethodPost, world.Alice, comments7, `{"commit_id":"`+head+`","path":"middleware.go","subject_type":"file","body":"About the whole file"}`)
	wantStatus(t, r, http.StatusCreated, "")
	if file := r.object(t); file["subject_type"] != "file" || jsonNumber(file["line"]) != "1" || file["side"] != "RIGHT" || file["start_line"] != nil {
		t.Errorf("the file-level comment: %s", r.Raw)
	}
}

// TestPullRequestCreateReviewCommentInReplyTo: in_reply_to makes a reply
// in that comment's thread, ignoring the place (the description; believed),
// as its own one-comment review; a reply to a reply is not implemented.
func TestPullRequestCreateReviewCommentInReplyTo(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := head7(t, f)
	root := f.send(http.MethodPost, world.Bob, comments7, lineComment(head, "Root", 14, ""))
	wantStatus(t, root, http.StatusCreated, "")
	rootID := jsonNumber(root.object(t)["id"])
	var r reply
	writes := twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Dana, comments7, `{"commit_id":"0000000000000000000000000000000000000000","path":"nothing.go","line":99,"in_reply_to":`+rootID+`,"body":"Agreed."}`)
	}, twintest.Want{Actor: world.Dana, Payload: prdomain.ReviewSubmitted{
		Repo: "acme/api", Number: 7, State: prdomain.Commented,
		Comments: []prdomain.InlineComment{{ReplyTo: mustInt64(t, rootID), Body: "Agreed."}},
	}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	if jsonNumber(got["in_reply_to_id"]) != rootID || jsonNumber(got["line"]) != "14" || got["path"] != "middleware.go" ||
		jsonNumber(got["pull_request_review_id"]) != jsonNumber(float64(writes[0].Seq)) {
		t.Errorf("the reply: %s", r.Raw)
	}
	r = f.refused(t, http.MethodPost, world.Bob, comments7, `{"commit_id":"`+head+`","path":"middleware.go","in_reply_to":`+jsonNumber(got["id"])+`,"body":"Again."}`, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "reply to a reply") {
		t.Errorf("a reply to a reply: %s", r.Raw)
	}
}

// mustInt64 parses a decimal ID.
func mustInt64(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	if err := json.Unmarshal([]byte(s), &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestPullRequestCreateReviewCommentRefusals: what the captures show GitHub
// answering (401, 404, the archived 403) is answered so; what the twin
// doesn't model, or no capture shows, is not implemented, naming it; each
// writes nothing, and the pull request's review comments stand.
func TestPullRequestCreateReviewCommentRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := head7(t, f)
	before := f.get(world.Alice, comments7+"?per_page=100").Raw
	ok := lineComment(head, "x", 14, "")
	f.refused(t, http.MethodPost, "", comments7, ok, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/pulls/999/comments", ok, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Frank, "/repos/acme/ops/pulls/2/comments", ok, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Bob, comments7, `{"commit_id":"`+head+`","path":"middleware.go","in_reply_to":99999,"body":"x"}`, http.StatusNotFound)
	for _, c := range reviewCommentRefusals(head) {
		r := f.refused(t, http.MethodPost, c.login, comments7, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) || str(t, r.object(t), "operation") != "pulls/create-review-comment" {
			t.Errorf("%s %s: %s, want it to say %q", c.login, c.body, r.Raw, c.says)
		}
	}
	// A bad side is the decoder's refusal.
	f.refused(t, http.MethodPost, world.Bob, comments7, lineComment(head, "x", 14, `,"side":"middle"`), http.StatusNotImplemented)

	// A commenter with a pending review (believed: GitHub's 422 "User can
	// only have one pending review per pull request"; not captured).
	startPending(t, f, world.Dana, "")
	r := f.refused(t, http.MethodPost, world.Dana, comments7, ok, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "pending review") {
		t.Errorf("with a pending review: %q", msg)
	}

	// A locked conversation: only write may comment.
	wantStatus(t, f.send(http.MethodPut, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")
	r = f.refused(t, http.MethodPost, world.Erin, comments7, ok, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "locked") {
		t.Errorf("locked: %q", msg)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")

	// A member of a team under the one asked to review.
	wantStatus(t, f.send(http.MethodPost, world.Alice, reviewers7, `{"team_reviewers":["engineering"]}`), http.StatusCreated, "")
	r = f.refused(t, http.MethodPost, world.Mia, comments7, ok, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "by a member of a team under it") {
		t.Errorf("with a team asked: %q", msg)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Alice, reviewers7, `{"reviewers":[],"team_reviewers":["engineering"]}`), http.StatusOK, "")

	// An archived repository is read-only.
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPost, world.Bob, comments7, ok, http.StatusForbidden)

	if after := f.get(world.Alice, comments7+"?per_page=100").Raw; after != before {
		t.Errorf("the review comments moved:\n%s\n%s", before, after)
	}
}

// TestPullRequestCreateReviewCommentPendingTarget: a reply to a comment of
// the replier's own pending review is not implemented; to someone else's
// it is the plain 404 (they can't see it). Nothing is written.
func TestPullRequestCreateReviewCommentPendingTarget(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pending := startPending(t, f, world.Dana, "")
	comments := f.get(world.Dana, reviews7+"/"+jsonNumber(pending["id"])+"/comments").list(t)
	if len(comments) != 1 {
		t.Fatalf("the pending review's comments: %v", comments)
	}
	to := jsonNumber(comments[0]["id"])
	body := `{"commit_id":"x","path":"middleware.go","in_reply_to":` + to + `,"body":"x"}`
	r := f.refused(t, http.MethodPost, world.Dana, comments7, body, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "pending review") {
		t.Errorf("a reply to her own pending comment: %s", r.Raw)
	}
	f.refused(t, http.MethodPost, world.Bob, comments7, body, http.StatusNotFound)
}

// TestPullRequestCreateReviewCommentSpec: the operation as GitHub's pinned
// description (openapi.json, trimmed) documents it: its body's properties,
// those required, and its responses.
func TestPullRequestCreateReviewCommentSpec(t *testing.T) {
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
						Properties map[string]json.RawMessage `json:"properties"`
						Required   []string                   `json:"required"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/comments"]["post"]
	if op.OperationID != "pulls/create-review-comment" || !op.RequestBody.Required {
		t.Fatalf("POST .../comments is %q, body required %t", op.OperationID, op.RequestBody.Required)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	want := []string{"body", "commit_id", "in_reply_to", "line", "path", "position", "side", "start_line", "start_side", "subject_type"}
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, want) ||
		!slices.Equal(slices.Sorted(slices.Values(schema.Required)), []string{"body", "commit_id", "path"}) {
		t.Errorf("the body's properties: %v, required %v", got, schema.Required)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"201", "403", "422"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// TestPullRequestCreateReviewCommentContract: the 201s as real GitHub sent
// them (captured: review-extras 038, a file-level comment, and 052, a range
// of lines on the RIGHT, each with the head's commit_id): a review of its
// own, the place sent, Location the url, X-Accepted-OAuth-Scopes ""; the
// twin's with the same keys.
func TestPullRequestCreateReviewCommentContract(t *testing.T) {
	t.Parallel()
	fileX := readCapture(t, "../../../captures/20261202T040836Z-review-extras/038-admin-POST-repos-ghtwin-lab-sandbox-a-pulls-10-comments.json")
	rangeX := readCapture(t, "../../../captures/20261202T040836Z-review-extras/052-admin-POST-repos-ghtwin-lab-sandbox-a-pulls-10-comments.json")
	f := newBase(t)
	head := head7(t, f)
	for _, c := range []struct {
		x    capturedExchange
		sent string
	}{
		{fileX, `{"commit_id":"` + head + `","path":"middleware.go","subject_type":"file","body":"About the whole file"}`},
		{rangeX, lineComment(head, "Three lines", 13, `,"start_line":11,"start_side":"RIGHT","side":"RIGHT"`)},
	} {
		b := c.x.Response.Body
		if c.x.Request.Method != http.MethodPost || c.x.Response.Status != http.StatusCreated || b["pull_request_review_id"] == nil || b["commit_id"] != b["original_commit_id"] {
			t.Fatalf("the capture: %s %d %v", c.x.Request.Method, c.x.Response.Status, b)
		}
		if loc, _ := c.x.header("Location"); loc != b["url"] {
			t.Fatalf("the captured Location %q, url %v", loc, b["url"])
		}
		scopes, sent := c.x.header("X-Accepted-OAuth-Scopes")
		if !sent || scopes != "" {
			t.Fatalf("the captured X-Accepted-OAuth-Scopes: %q (sent %t)", scopes, sent)
		}
		captured := slices.Sorted(maps.Keys(b))

		r := f.send(http.MethodPost, world.Bob, comments7, c.sent)
		wantStatus(t, r, http.StatusCreated, "")
		got := r.object(t)
		for _, k := range []string{"subject_type", "start_line", "start_side", "side"} {
			if (got[k] == nil) != (b[k] == nil) {
				t.Errorf("%s: served %v, captured %v", k, got[k], b[k])
			}
		}
		if got["subject_type"] != b["subject_type"] || got["side"] != b["side"] {
			t.Errorf("subject_type and side: served %v %v, captured %v %v", got["subject_type"], got["side"], b["subject_type"], b["side"])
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
		if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != scopes {
			t.Errorf("X-Accepted-OAuth-Scopes %q (sent %t), captured %q", v, ok, scopes)
		}
		if r.Header.Get("Location") != got["url"] {
			t.Errorf("Location %q, url %v", r.Header.Get("Location"), got["url"])
		}
	}
}

// reviewCommentRefusals are what pulls/create-review-comment refuses by
// name on acme/api#7 at head, each with what its message says.
func reviewCommentRefusals(head string) []struct{ login, body, says string } {
	file := `{"commit_id":"` + head + `","path":"middleware.go","subject_type":"file","body":"x"`
	return []struct{ login, body, says string }{
		{world.Bob, lineComment("0123456789abcdef0123456789abcdef01234567", "x", 14, ""), "not one of the pull request's commits"},
		{world.Bob, `{"commit_id":"` + head + `","path":"middleware.go","position":3,"side":"RIGHT","body":"x"}`, "also names a line, range or side"},
		{world.Bob, `{"commit_id":"` + head + `","path":"middleware.go","position":-1,"body":"x"}`, "position below 1"},
		{world.Bob, `{"commit_id":"` + head + `","path":"middleware.go","position":17,"body":"x"}`, "names no line"},
		{world.Bob, `{"commit_id":"` + head + `","path":"nothing.go","position":1,"body":"x"}`, "names no line"},
		{world.Bob, `{"commit_id":"` + head + `","path":"middleware.go","body":"x"}`, "neither line nor position"},
		{world.Bob, lineComment(head, "x", 14, `,"start_line":12,"start_side":"LEFT"`), "refuses"}, // an added file has no old side
		{world.Bob, lineComment(head, "x", 14, `,"start_line":12,"start_side":"side"`), `start_side "side"`},
		{world.Bob, lineComment(head, "x", 14, `,"start_side":"RIGHT"`), "start_side without start_line"},
		{world.Bob, lineComment(head, "x", 14, `,"start_line":0`), "start_line below 1"},
		{world.Bob, file + `,"line":3}`, "file-level"},
		{world.Bob, file + `,"side":"RIGHT"}`, "file-level"},
		{world.Bob, lineComment(head, "x", 40, ""), "refuses"},
		{world.Bob, lineComment(head, "x", 4, `,"side":"LEFT"`), "refuses"},
		{world.Bob, lineComment(head, "", 14, ""), "refuses"},
		{world.Bob, `{"commit_id":"` + head + `","path":"nothing.go","line":1,"body":"x"}`, "refuses"},
		{world.Bob, `{"commit_id":"` + head + `","path":"nothing.go","subject_type":"file","body":"x"}`, "refuses"},
	}
}
