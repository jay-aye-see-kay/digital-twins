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

// A review comment edited and deleted, and a review's body edited, over
// REST (milestone 4, card 126: pulls/update-review-comment,
// pulls/delete-review-comment, pulls/update-review), in the base world as
// for pr_review_reply_test.go: acme/api#7 is alice's, with dana's
// comment-only review and its one inline comment on middleware.go; alice
// and bob have write, dana base read, erin is a non-member, the owner admin.

// reviewComment is the path of review comment id in acme/api.
func reviewComment(id any) string { return "/repos/acme/api/pulls/comments/" + jsonNumber(id) }

// pull7UpdatedAt is acme/api#7's updated_at as alice reads it.
func pull7UpdatedAt(t *testing.T, f *fixture) any {
	t.Helper()
	return f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["updated_at"]
}

// TestPullRequestUpdateReviewComment: the author's edit is the domain's
// review_comment_edited; the 200 is the comment as
// pulls/get-review-comment shows it after, with the new body and its
// updated_at moved, everything else as it was (captured: pr-bumps 271,
// bump-timing 117); the pull request's updated_at doesn't move (captured,
// pr-bumps).
func TestPullRequestUpdateReviewComment(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	c := danasComment(t, f)
	pullAt := pull7UpdatedAt(t, f)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Dana, reviewComment(c["id"]), `{"body":"On line three, edited."}`)
	}, twintest.Want{Actor: world.Dana, Payload: prdomain.ReviewCommentEdited{
		Repo: "acme/api", Number: 7, Comment: mustInt64(t, jsonNumber(c["id"])), Body: "On line three, edited.",
	}})
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if got["body"] != "On line three, edited." || got["updated_at"] == c["updated_at"] || got["created_at"] != c["created_at"] {
		t.Errorf("the 200: %s", r.Raw)
	}
	for k := range c {
		if k != "body" && k != "updated_at" && k != "reactions" && jsonNumber(got[k]) != jsonNumber(c[k]) && !mapsEqualJSON(t, map[string]any{k: got[k]}, map[string]any{k: c[k]}) {
			t.Errorf("%s: %v, was %v", k, got[k], c[k])
		}
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %v", v)
	}
	for _, login := range []string{world.Alice, world.Erin} {
		read := f.get(login, reviewComment(c["id"])).object(t)
		if login == world.Alice && (!slices.Equal(slices.Sorted(maps.Keys(read)), slices.Sorted(maps.Keys(got))) || !mapsEqualJSON(t, read, got)) {
			t.Errorf("the 200 isn't pulls/get-review-comment's:\n%v\n%v", got, read)
		}
		if read["body"] != "On line three, edited." {
			t.Errorf("%s reads %v", login, read["body"])
		}
	}
	if after := pull7UpdatedAt(t, f); after != pullAt {
		t.Errorf("the pull request's updated_at moved: %v to %v", pullAt, after)
	}
}

// TestPullRequestUpdateReviewCommentRefusals: what the captures show (401,
// 404, the archived 403) is answered so; someone else's comment by a viewer
// without admin is issue comments' 403 (believed); what the twin doesn't
// model, or no capture shows, is not implemented, naming it. Nothing is
// appended, and the comment stands.
func TestPullRequestUpdateReviewCommentRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	c := danasComment(t, f)
	path := reviewComment(c["id"])
	ok := `{"body":"x"}`
	f.refused(t, http.MethodPatch, "", path, ok, http.StatusUnauthorized)
	f.refused(t, http.MethodPatch, world.Dana, reviewComment(99999), ok, http.StatusNotFound)
	f.refused(t, http.MethodPatch, world.Frank, "/repos/acme/ops/pulls/comments/1", ok, http.StatusNotFound)
	f.refused(t, http.MethodPatch, world.Dana, "/repos/acme/web/pulls/comments/"+jsonNumber(c["id"]), ok, http.StatusNotFound)
	for _, login := range []string{world.Bob, world.Erin} {
		r := f.refused(t, http.MethodPatch, login, path, ok, http.StatusForbidden)
		if msg := str(t, r.object(t), "message"); msg != msgNeedRepoAdmin {
			t.Errorf("%s editing dana's: %s", login, r.Raw)
		}
	}

	pending := startPending(t, f, world.Dana, "")
	pendingComment := f.get(world.Dana, reviews7+"/"+jsonNumber(pending["id"])+"/comments").list(t)[0]
	for _, x := range []struct{ login, path, body, says string }{
		{world.Owner, path, ok, "admin editing someone else's"},
		{world.Dana, path, `{"body":""}`, "empty or blank body"},
		{world.Dana, path, `{"body":" \n"}`, "empty or blank body"},
		{world.Dana, reviewComment(pendingComment["id"]), ok, "pending review"},
	} {
		r := f.refused(t, http.MethodPatch, x.login, x.path, x.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, x.says) || str(t, r.object(t), "operation") != "pulls/update-review-comment" {
			t.Errorf("%s %s %s: %s, want it to say %q", x.login, x.path, x.body, r.Raw, x.says)
		}
	}
	// Someone else's pending comment is hidden: the plain 404.
	f.refused(t, http.MethodPatch, world.Bob, reviewComment(pendingComment["id"]), ok, http.StatusNotFound)

	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPatch, world.Dana, path, ok, http.StatusForbidden)
	if got := f.get(world.Alice, path).object(t); !mapsEqualJSON(t, got, c) {
		t.Errorf("the comment after the refusals:\n%v\n%v", got, c)
	}
}

// TestPullRequestDeleteReviewComment: a reply deleted by its author is the
// domain's review_comment_deleted, 204 with no body (captured: pr-bumps
// 303); it is gone from every read, its comment-only review with it, and
// the comment it answered stands. Someone with write deletes another's
// (believed, as issue comments). Each deletion moves the pull request's
// updated_at (captured, pr-bumps; the delay is off in the base world).
func TestPullRequestDeleteReviewComment(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	to := danasComment(t, f)
	re := f.send(http.MethodPost, world.Alice, replies7(to["id"]), `{"body":"Good idea."}`)
	wantStatus(t, re, http.StatusCreated, "")
	pullAt := pull7UpdatedAt(t, f)
	got := re.object(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Alice, reviewComment(got["id"]), "") },
		twintest.Want{Actor: world.Alice, Payload: prdomain.ReviewCommentDeleted{Repo: "acme/api", Number: 7, Comment: mustInt64(t, jsonNumber(got["id"]))}})
	wantStatus(t, r, http.StatusNoContent, "")
	if r.Raw != "" {
		t.Errorf("the 204's body: %q", r.Raw)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
		t.Errorf("X-Accepted-OAuth-Scopes %v", v)
	}
	for _, login := range []string{world.Alice, world.Erin} {
		wantStatus(t, f.get(login, reviewComment(got["id"])), http.StatusNotFound, "")
		wantStatus(t, f.get(login, reviews7+"/"+jsonNumber(got["pull_request_review_id"])), http.StatusNotFound, "")
		if findIn(f.get(login, comments7+"?per_page=100").list(t), "id", got["id"]) != nil {
			t.Errorf("%s still lists the reply", login)
		}
	}
	if again := f.get(world.Alice, reviewComment(to["id"])).object(t); !mapsEqualJSON(t, again, to) {
		t.Errorf("the comment answered changed:\n%v\n%v", again, to)
	}
	f.refused(t, http.MethodDelete, world.Alice, reviewComment(got["id"]), "", http.StatusNotFound)

	// bob, with write, deletes dana's comment, now with no replies.
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Bob, reviewComment(to["id"]), "") },
		twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewCommentDeleted{Repo: "acme/api", Number: 7, Comment: mustInt64(t, jsonNumber(to["id"]))}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.get(world.Dana, reviewComment(to["id"])), http.StatusNotFound, "")
	if after, _ := pull7UpdatedAt(t, f).(string); after <= pullAt.(string) { //nolint:forcetypeassert // updated_at is a string
		t.Errorf("the pull request's updated_at didn't move: %v to %v", pullAt, after)
	}
}

// TestPullRequestDeleteReviewCommentRefusals: 401, 404 and the archived
// 403 as the other writes; someone else's comment by a viewer without write
// is issue comments' 403 (believed); a pending review's comment and a
// thread's first comment while it has replies are not implemented, naming
// it. Nothing is appended, and the thread stands.
func TestPullRequestDeleteReviewCommentRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	c := danasComment(t, f)
	path := reviewComment(c["id"])
	f.refused(t, http.MethodDelete, "", path, "", http.StatusUnauthorized)
	f.refused(t, http.MethodDelete, world.Bob, reviewComment(99999), "", http.StatusNotFound)
	f.refused(t, http.MethodDelete, world.Frank, "/repos/acme/ops/pulls/comments/1", "", http.StatusNotFound)
	r := f.refused(t, http.MethodDelete, world.Erin, path, "", http.StatusForbidden)
	if msg := str(t, r.object(t), "message"); msg != msgNeedRepoAdmin {
		t.Errorf("erin deleting dana's: %s", r.Raw)
	}

	wantStatus(t, f.send(http.MethodPost, world.Bob, replies7(c["id"]), `{"body":"A reply."}`), http.StatusCreated, "")
	pending := startPending(t, f, world.Dana, "")
	pendingComment := f.get(world.Dana, reviews7+"/"+jsonNumber(pending["id"])+"/comments").list(t)[0]
	thread := f.get(world.Alice, comments7+"?per_page=100").Raw
	for _, x := range []struct{ login, path, says string }{
		{world.Dana, path, "first comment while it has replies"},
		{world.Dana, reviewComment(pendingComment["id"]), "pending review"},
	} {
		r := f.refused(t, http.MethodDelete, x.login, x.path, "", http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, x.says) || str(t, r.object(t), "operation") != "pulls/delete-review-comment" {
			t.Errorf("%s %s: %s, want it to say %q", x.login, x.path, r.Raw, x.says)
		}
	}
	f.refused(t, http.MethodDelete, world.Bob, reviewComment(pendingComment["id"]), "", http.StatusNotFound)

	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodDelete, world.Bob, path, "", http.StatusForbidden)
	if after := f.get(world.Alice, comments7+"?per_page=100").Raw; after != thread {
		t.Errorf("the review comments moved:\n%s\n%s", thread, after)
	}
}

// TestPullRequestUpdateReview: a submitted review's body replaced by its
// author is the domain's review_edited; the 200 is the review as
// pulls/get-review shows it after, the state, submitted_at and commit as
// they were (captured: pr-bumps 279, a COMMENTED review).
func TestPullRequestUpdateReview(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, event := range []string{"COMMENT", "APPROVE", "REQUEST_CHANGES"} {
		review := submitted(t, f, event, "Review body.")
		var r reply
		twintest.WantAppended(t, f.tw, func() {
			r = f.send(http.MethodPut, world.Bob, reviews7+"/"+jsonNumber(review["id"]), `{"body":"Review body, edited."}`)
		}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewEdited{
			Repo: "acme/api", Number: 7, Review: mustInt64(t, jsonNumber(review["id"])), Body: "Review body, edited.",
		}})
		wantStatus(t, r, http.StatusOK, "")
		got := r.object(t)
		for k := range review {
			if k != "body" && !mapsEqualJSON(t, map[string]any{k: got[k]}, map[string]any{k: review[k]}) {
				t.Errorf("%s %s: %v, was %v", event, k, got[k], review[k])
			}
		}
		if got["body"] != "Review body, edited." {
			t.Errorf("%s: the 200: %s", event, r.Raw)
		}
		if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != "" {
			t.Errorf("X-Accepted-OAuth-Scopes %v", v)
		}
		if read := f.get(world.Alice, reviews7+"/"+jsonNumber(review["id"])).object(t); !mapsEqualJSON(t, read, got) {
			t.Errorf("%s: the 200 isn't pulls/get-review's:\n%v\n%v", event, got, read)
		}
	}
}

// TestPullRequestUpdateReviewRefusals: 401, 404 (someone else's pending
// review the node 404 pulls/get-review gives) and the archived 403 as the
// other writes; someone else's review, a pending one and an empty or blank
// body are not implemented, naming it; nothing is appended.
func TestPullRequestUpdateReviewRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	review := submitted(t, f, "COMMENT", "Mine.")
	path := reviews7 + "/" + jsonNumber(review["id"])
	ok := `{"body":"x"}`
	f.refused(t, http.MethodPut, "", path, ok, http.StatusUnauthorized)
	f.refused(t, http.MethodPut, world.Bob, reviews7+"/99999", ok, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Bob, "/repos/acme/api/pulls/3/reviews/"+jsonNumber(review["id"]), ok, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Frank, "/repos/acme/ops/pulls/2/reviews/1", ok, http.StatusNotFound)
	f.refused(t, http.MethodPut, world.Bob, path, `{}`, http.StatusUnprocessableEntity)
	danas := startPending(t, f, world.Dana, "Later.")
	f.refused(t, http.MethodPut, world.Bob, reviews7+"/"+jsonNumber(danas["id"]), ok, http.StatusNotFound)

	for _, x := range []struct{ login, path, body, says string }{
		{world.Alice, path, ok, "someone else's review"},
		{world.Owner, path, ok, "someone else's review"},
		{world.Dana, reviews7 + "/" + jsonNumber(danas["id"]), ok, "pending review"},
		{world.Bob, path, `{"body":""}`, "empty or blank body"},
		{world.Bob, path, `{"body":"  "}`, "empty or blank body"},
	} {
		r := f.refused(t, http.MethodPut, x.login, x.path, x.body, http.StatusNotImplemented)
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, x.says) || str(t, r.object(t), "operation") != "pulls/update-review" {
			t.Errorf("%s %s %s: %s, want it to say %q", x.login, x.path, x.body, r.Raw, x.says)
		}
	}
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"archived":true}`), http.StatusOK, "")
	f.refused(t, http.MethodPut, world.Bob, path, ok, http.StatusForbidden)
	if got := f.get(world.Alice, path).object(t); got["body"] != "Mine." {
		t.Errorf("the review after the refusals: %v", got)
	}
}

// TestPullRequestReviewCommentWritesSpec: the three operations as GitHub's
// pinned description (openapi.json, trimmed) documents them: the edits'
// required body of one required property, body, and each one's responses.
func TestPullRequestReviewCommentWritesSpec(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	type operation struct {
		OperationID string `json:"operationId"`
		RequestBody *struct {
			Required bool `json:"required"`
			Content  map[string]struct {
				Schema struct {
					Properties map[string]json.RawMessage `json:"properties"`
					Required   []string                   `json:"required"`
				} `json:"schema"`
			} `json:"content"`
		} `json:"requestBody"`
		Responses map[string]json.RawMessage `json:"responses"`
	}
	var doc struct {
		Paths map[string]map[string]operation `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	comment := doc.Paths["/repos/{owner}/{repo}/pulls/comments/{comment_id}"]
	review := doc.Paths["/repos/{owner}/{repo}/pulls/{pull_number}/reviews/{review_id}"]
	for _, c := range []struct {
		op        operation
		id        string
		body      bool
		responses []string
	}{
		{comment["patch"], "pulls/update-review-comment", true, []string{"200"}},
		{comment["delete"], "pulls/delete-review-comment", false, []string{"204", "404"}},
		{review["put"], "pulls/update-review", true, []string{"200", "422"}},
	} {
		if c.op.OperationID != c.id {
			t.Errorf("want %s, the description has %q", c.id, c.op.OperationID)
			continue
		}
		if c.body {
			if c.op.RequestBody == nil || !c.op.RequestBody.Required {
				t.Errorf("%s: the body isn't required", c.id)
				continue
			}
			s := c.op.RequestBody.Content["application/json"].Schema
			if got := slices.Sorted(maps.Keys(s.Properties)); !slices.Equal(got, []string{"body"}) || !slices.Equal(s.Required, []string{"body"}) {
				t.Errorf("%s: the body's properties %v, required %v", c.id, got, s.Required)
			}
		} else if c.op.RequestBody != nil {
			t.Errorf("%s has a request body", c.id)
		}
		if got := slices.Sorted(maps.Keys(c.op.Responses)); !slices.Equal(got, c.responses) {
			t.Errorf("%s: the documented responses %v, want %v", c.id, got, c.responses)
		}
	}
}

// TestPullRequestReviewCommentWritesContract: the answers as real GitHub
// sent them (captured: pr-bumps 271 and bump-timing 117, bravo editing its
// own comment; pr-bumps 279, bravo editing its own COMMENTED review;
// pr-bumps 303, alpha deleting its own reply): the 200s with the twin's
// keys, the 204 with no body, X-Accepted-OAuth-Scopes "" on all.
func TestPullRequestReviewCommentWritesContract(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const dir = "../../../captures/"
	c := danasComment(t, f)
	for _, file := range []string{
		"20261129T034738Z-pr-bumps/271-bravo-PATCH-repos-ghtwin-lab-sandbox-a-pulls-comments-472993.json",
		"20261129T035539Z-bump-timing/117-bravo-PATCH-repos-ghtwin-lab-sandbox-a-pulls-comments-472994.json",
	} {
		x := readCapture(t, dir+file)
		b := x.Response.Body
		if x.Request.Method != http.MethodPatch || x.Response.Status != http.StatusOK || b["body"] == nil || b["created_at"] == b["updated_at"] {
			t.Fatalf("%s: %s %d %v", file, x.Request.Method, x.Response.Status, b)
		}
		r := f.send(http.MethodPatch, world.Dana, reviewComment(c["id"]), `{"body":"Edited by the contract."}`)
		wantStatus(t, r, http.StatusOK, "")
		capturedKeysAgree(t, file, r, b)
		capturedScopesAgree(t, file, r, x)
	}

	file := "20261129T034738Z-pr-bumps/279-bravo-PUT-repos-ghtwin-lab-sandbox-a-pulls-1-reviews-6101303.json"
	x := readCapture(t, dir+file)
	if x.Request.Method != http.MethodPut || x.Response.Status != http.StatusOK || x.Response.Body["state"] != "COMMENTED" || x.Response.Body["body"] != "Review body, edited." {
		t.Fatalf("%s: %s %d %v", file, x.Request.Method, x.Response.Status, x.Response.Body)
	}
	review := submitted(t, f, "COMMENT", "Review body.")
	r := f.send(http.MethodPut, world.Bob, reviews7+"/"+jsonNumber(review["id"]), `{"body":"Review body, edited."}`)
	wantStatus(t, r, http.StatusOK, "")
	capturedKeysAgree(t, file, r, x.Response.Body)
	capturedScopesAgree(t, file, r, x)

	file = "20261129T034738Z-pr-bumps/303-alpha-DELETE-repos-ghtwin-lab-sandbox-a-pulls-comments-47299.json"
	x = readCapture(t, dir+file)
	if x.Request.Method != http.MethodDelete || x.Response.Status != http.StatusNoContent || len(x.Response.Body) != 0 {
		t.Fatalf("%s: %s %d %v", file, x.Request.Method, x.Response.Status, x.Response.Body)
	}
	re := f.send(http.MethodPost, world.Alice, replies7(c["id"]), `{"body":"A reply."}`)
	wantStatus(t, re, http.StatusCreated, "")
	r = f.send(http.MethodDelete, world.Alice, reviewComment(re.object(t)["id"]), "")
	wantStatus(t, r, http.StatusNoContent, "")
	if r.Raw != "" {
		t.Errorf("%s: the 204's body %q", file, r.Raw)
	}
	capturedScopesAgree(t, file, r, x)
}

// capturedKeysAgree: the twin served the captured body's keys, but for
// those it declares omitted.
func capturedKeysAgree(t *testing.T, file string, r reply, captured map[string]any) {
	t.Helper()
	served := slices.Sorted(maps.Keys(r.object(t)))
	var omitted []string
	if v := r.Header.Get("X-Twin-Omitted-Fields"); v != "" {
		omitted = strings.Split(v, ",")
	}
	if extra := diff(served, slices.Sorted(maps.Keys(captured))); len(extra) > 0 {
		t.Errorf("%s: served keys the capture lacks: %v", file, extra)
	}
	if missing := diff(slices.Sorted(maps.Keys(captured)), append(slices.Clone(served), omitted...)); len(missing) > 0 {
		t.Errorf("%s: captured keys neither served nor omitted: %v", file, missing)
	}
}

// capturedScopesAgree: the twin sent the captured X-Accepted-OAuth-Scopes,
// which is "".
func capturedScopesAgree(t *testing.T, file string, r reply, x capturedExchange) {
	t.Helper()
	scopes, sent := x.header("X-Accepted-OAuth-Scopes")
	if !sent || scopes != "" {
		t.Fatalf("%s: the captured X-Accepted-OAuth-Scopes %q (sent %t)", file, scopes, sent)
	}
	if v, ok := r.Header["X-Accepted-Oauth-Scopes"]; !ok || len(v) != 1 || v[0] != scopes {
		t.Errorf("%s: X-Accepted-OAuth-Scopes %q (sent %t), captured %q", file, v, ok, scopes)
	}
}
