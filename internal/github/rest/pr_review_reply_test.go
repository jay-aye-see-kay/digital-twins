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

// Replying to a review comment over REST (milestone 4,
// pulls/create-reply-for-review-comment), in the base world as for
// pr_review_comment_create_test.go: acme/api#7 is alice's, with dana's
// comment-only review and its one inline comment on middleware.go; bob has
// write, dana base read, erin is a non-member.

// danasComment is the one comment of dana's review on acme/api#7, as alice
// lists it.
func danasComment(t *testing.T, f *fixture) map[string]any {
	t.Helper()
	for _, c := range f.get(world.Alice, comments7+"?per_page=100").list(t) {
		if u, _ := c["user"].(map[string]any); u["login"] == world.Dana {
			return c
		}
	}
	t.Fatal("dana has no review comment on acme/api#7")
	return nil
}

// replies7 is the replies path of comment id on acme/api#7.
func replies7(id any) string { return comments7 + "/" + jsonNumber(id) + "/replies" }

// TestPullRequestCreateReplyForReviewComment: a reply is the domain's
// review_submitted, COMMENTED with no body and one comment answering the
// one named; the 201 is the reply as pulls/get-review-comment shows it,
// with its Location, in a review of its own, in the comment's thread and at
// its place (captured: pr-bumps 247). The pull request's author may reply,
// the comment keeps its identity, and a second reply joins the same thread.
func TestPullRequestCreateReplyForReviewComment(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	to := danasComment(t, f)
	var r reply
	writes := twintest.WantWrites(t, f.tw, func() { r = f.send(http.MethodPost, world.Alice, replies7(to["id"]), `{"body":"Good idea."}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.ReviewSubmitted{
			Repo: "acme/api", Number: 7, State: prdomain.Commented,
			Comments: []prdomain.InlineComment{{ReplyTo: mustInt64(t, jsonNumber(to["id"])), Body: "Good idea."}},
		}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	id := jsonNumber(float64(ids.Child(writes[0].Seq, 1)))
	if jsonNumber(got["id"]) != id || jsonNumber(got["in_reply_to_id"]) != jsonNumber(to["id"]) || jsonNumber(got["pull_request_review_id"]) != jsonNumber(float64(writes[0].Seq)) {
		t.Errorf("the 201: %s", r.Raw)
	}
	for _, k := range []string{"path", "line", "original_line", "side", "start_line", "subject_type", "commit_id", "original_commit_id", "diff_hunk", "position"} {
		if jsonNumber(got[k]) != jsonNumber(to[k]) {
			t.Errorf("%s: the reply's %v, the comment's %v", k, got[k], to[k])
		}
	}
	if loc := r.Header.Get("Location"); loc != got["url"] || !strings.HasSuffix(loc, "/repos/acme/api/pulls/comments/"+id) {
		t.Errorf("Location %q, url %v", loc, got["url"])
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %v", v)
	}
	read := f.get(world.Erin, "/repos/acme/api/pulls/comments/"+id).object(t)
	if !slices.Equal(slices.Sorted(maps.Keys(read)), slices.Sorted(maps.Keys(got))) || !mapsEqualJSON(t, read, got) {
		t.Errorf("the 201 isn't pulls/get-review-comment's:\n%v\n%v", got, read)
	}
	if review := f.get(world.Erin, reviews7+"/"+jsonNumber(got["pull_request_review_id"])).object(t); review["state"] != "COMMENTED" || review["body"] != "" {
		t.Errorf("its review: %v", review)
	}
	if again := f.get(world.Alice, "/repos/acme/api/pulls/comments/"+jsonNumber(to["id"])).object(t); !mapsEqualJSON(t, again, to) {
		t.Errorf("the comment answered changed:\n%v\n%v", again, to)
	}
	second := f.send(http.MethodPost, world.Bob, replies7(to["id"]), `{"body":"Agreed."}`)
	wantStatus(t, second, http.StatusCreated, "")
	if jsonNumber(second.object(t)["in_reply_to_id"]) != jsonNumber(to["id"]) {
		t.Errorf("the second reply: %s", second.Raw)
	}
}

// TestPullRequestCreateReplyForReviewCommentRefusals: what the captures
// show GitHub answering (401, 404, the archived 403) is answered so, and a
// comment that isn't the path pull request's, or is hidden, the plain 404
// (believed); what the twin doesn't model, or no capture shows, is not
// implemented, naming it. Each writes nothing, and the thread stands.
func TestPullRequestCreateReplyForReviewCommentRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	to := danasComment(t, f)
	path := replies7(to["id"])
	ok := `{"body":"x"}`
	f.refused(t, http.MethodPost, "", path, ok, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, world.Bob, replies7(99999), ok, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/pulls/999/comments/"+jsonNumber(to["id"])+"/replies", ok, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/pulls/3/comments/"+jsonNumber(to["id"])+"/replies", ok, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Frank, "/repos/acme/ops/pulls/2/comments/1/replies", ok, http.StatusNotFound)

	first := f.send(http.MethodPost, world.Bob, path, `{"body":"First."}`)
	wantStatus(t, first, http.StatusCreated, "")
	pending := startPending(t, f, world.Dana, "")
	pendingComment := f.get(world.Dana, reviews7+"/"+jsonNumber(pending["id"])+"/comments").list(t)[0]
	thread := f.get(world.Alice, comments7+"?per_page=100").Raw

	for _, c := range []struct{ login, path, body, says string }{
		{world.Bob, replies7(first.object(t)["id"]), ok, "reply to a reply"},
		{world.Dana, replies7(pendingComment["id"]), ok, "pending review"},
		{world.Bob, path, `{"body":""}`, "refuses"},
		{world.Dana, path, ok, "pending review"},
	} {
		r := f.refused(t, http.MethodPost, c.login, c.path, c.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) || str(t, r.object(t), "operation") != "pulls/create-reply-for-review-comment" {
			t.Errorf("%s %s %s: %s, want it to say %q", c.login, c.path, c.body, r.Raw, c.says)
		}
	}
	// Someone else's pending comment is hidden: the plain 404.
	f.refused(t, http.MethodPost, world.Bob, replies7(pendingComment["id"]), ok, http.StatusNotFound)

	// A locked conversation: only write may reply.
	wantStatus(t, f.send(http.MethodPut, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")
	r := f.refused(t, http.MethodPost, world.Erin, path, ok, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "locked") {
		t.Errorf("locked: %q", msg)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Alice, "/repos/acme/api/issues/7/lock", ""), http.StatusNoContent, "")

	// A member of a team asked to review.
	wantStatus(t, f.send(http.MethodPost, world.Alice, reviewers7, `{"team_reviewers":["engineering"]}`), http.StatusCreated, "")
	r = f.refused(t, http.MethodPost, world.Bob, path, ok, http.StatusNotImplemented)
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "a reply while a team is asked to review, by a member of the team") {
		t.Errorf("with a team asked: %q", msg)
	}
	wantStatus(t, f.send(http.MethodDelete, world.Alice, reviewers7, `{"reviewers":[],"team_reviewers":["engineering"]}`), http.StatusOK, "")

	// An archived repository is read-only.
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPost, world.Bob, path, ok, http.StatusForbidden)

	if after := f.get(world.Alice, comments7+"?per_page=100").Raw; after != thread {
		t.Errorf("the review comments moved:\n%s\n%s", thread, after)
	}
}

// TestPullRequestCreateReplyForReviewCommentSpec: the operation as GitHub's
// pinned description (openapi.json, trimmed) documents it: a required body
// of one required property, body, and its responses.
func TestPullRequestCreateReplyForReviewCommentSpec(t *testing.T) {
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
	op := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/comments/{comment_id}/replies"]["post"]
	if op.OperationID != "pulls/create-reply-for-review-comment" || !op.RequestBody.Required {
		t.Fatalf("POST .../replies is %q, body required %t", op.OperationID, op.RequestBody.Required)
	}
	schema := op.RequestBody.Content["application/json"].Schema
	if got := slices.Sorted(maps.Keys(schema.Properties)); !slices.Equal(got, []string{"body"}) || !slices.Equal(schema.Required, []string{"body"}) {
		t.Errorf("the body's properties: %v, required %v", got, schema.Required)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"201", "404"}) {
		t.Errorf("the documented responses: %v", got)
	}
}

// TestPullRequestCreateReplyForReviewCommentContract: the 201s as real
// GitHub sent them (captured: pr-bumps 247 and bump-timing 082, alpha
// replying to a comment on a line): in_reply_to_id the comment, a review of
// its own, Location the url, X-Accepted-OAuth-Scopes ""; the twin's with
// the same keys.
func TestPullRequestCreateReplyForReviewCommentContract(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	to := danasComment(t, f)
	for _, file := range []string{
		"../../../captures/20261129T034738Z-pr-bumps/247-alpha-POST-repos-ghtwin-lab-sandbox-a-pulls-1-comments-47299.json",
		"../../../captures/20261129T035539Z-bump-timing/082-alpha-POST-repos-ghtwin-lab-sandbox-a-pulls-2-comments-47299.json",
	} {
		x := readCapture(t, file)
		b := x.Response.Body
		if x.Request.Method != http.MethodPost || x.Response.Status != http.StatusCreated || b["in_reply_to_id"] == nil || b["pull_request_review_id"] == nil || b["subject_type"] != "line" {
			t.Fatalf("the capture: %s %d %v", x.Request.Method, x.Response.Status, b)
		}
		if loc, _ := x.header("Location"); loc != b["url"] {
			t.Fatalf("the captured Location %q, url %v", loc, b["url"])
		}
		scopes, sent := x.header("X-Accepted-OAuth-Scopes")
		if !sent || scopes != "" {
			t.Fatalf("the captured X-Accepted-OAuth-Scopes: %q (sent %t)", scopes, sent)
		}
		captured := slices.Sorted(maps.Keys(b))

		r := f.send(http.MethodPost, world.Bob, replies7(to["id"]), `{"body":"A reply."}`)
		wantStatus(t, r, http.StatusCreated, "")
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
		if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != scopes {
			t.Errorf("X-Accepted-OAuth-Scopes %q (sent %t), captured %q", v, ok, scopes)
		}
		if r.Header.Get("Location") != got["url"] || got["subject_type"] != "line" {
			t.Errorf("the 201: Location %q, %s", r.Header.Get("Location"), r.Raw)
		}
	}
}
