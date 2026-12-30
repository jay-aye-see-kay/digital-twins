package rest

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Issue comment writes over REST (card 094), on the base world's acme/api:
// #14 is dana's open plain issue, #3 alice's open pull request; owen is the
// owner (admin), alice and bob have write, dana read, erin isn't in acme.

// commentIDOf is a created comment's database ID.
func commentIDOf(t *testing.T, r reply) int64 {
	t.Helper()
	return int64(num(t, r.object(t), "id"))
}

func TestIssueCommentCreate(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Bob, "/repos/acme/api/issues/14/comments", `{"body":"Same here."}`)
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.IssueCommentPosted{Repo: "acme/api", Number: 14, Body: "Same here."}})
	wantStatus(t, r, http.StatusCreated, "")
	c := r.object(t)
	if loc := r.Header.Get("Location"); loc != c["url"] {
		t.Errorf("Location %q, want the comment's url %v", loc, c["url"])
	}
	// pin and minimized are present and null while the comment is neither
	// (captured, issues-rest 092), and the issue is the plain issue's.
	for _, k := range []string{"pin", "minimized", "performed_via_github_app"} {
		if v, ok := c[k]; !ok || v != nil {
			t.Errorf("%s = %v (present %v), want null", k, v, ok)
		}
	}
	if url, _ := c["issue_url"].(string); !strings.HasSuffix(url, "/repos/acme/api/issues/14") || c["author_association"] != "MEMBER" || c["body"] != "Same here." {
		t.Errorf("comment %s", r.Raw)
	}
	if is := f.get(world.Bob, "/repos/acme/api/issues/14").object(t); num(t, is, "comments") < 1 {
		t.Errorf("the issue's comment count didn't count it: %v", is["comments"])
	}

	// A pull request's conversation is the same operation, and an outsider
	// may comment on a public repository.
	r = f.send(http.MethodPost, world.Erin, "/repos/acme/api/issues/3/comments", `{"body":"From outside."}`)
	wantStatus(t, r, http.StatusCreated, "")
	if got := r.object(t); got["author_association"] != "NONE" || got["html_url"] == nil {
		t.Errorf("an outsider's comment on a pull request: %s", r.Raw)
	}
}

func TestIssueCommentCreateRefusals(t *testing.T) {
	f := newBase(t)
	f.refused(t, http.MethodPost, "", "/repos/acme/api/issues/14/comments", `{"body":"x"}`, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/issues/9999/comments", `{"body":"x"}`, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Erin, "/repos/acme/ops/issues/1/comments", `{"body":"x"}`, http.StatusNotFound)

	r := f.refused(t, http.MethodPost, world.Bob, "/repos/acme/api/issues/14/comments", `{"body":""}`, http.StatusUnprocessableEntity)
	if e := errorsOf(t, r); len(e) != 1 || e[0]["code"] != "unprocessable" || e[0]["field"] != "data" || e[0]["resource"] != "IssueComment" || e[0]["message"] != "Body cannot be blank" {
		t.Errorf("a blank body (captured: issues-rest 108): %s", r.Raw)
	}

	// A locked conversation takes comments from write only (captured:
	// issues-rest 077 and 078).
	wantStatus(t, f.send(http.MethodPut, world.Bob, "/repos/acme/api/issues/14/lock", ""), http.StatusNoContent, "")
	r = f.refused(t, http.MethodPost, world.Dana, "/repos/acme/api/issues/14/comments", `{"body":"x"}`, http.StatusForbidden)
	if obj := r.object(t); obj["message"] != "Unable to create comment because issue is locked." || obj["documentation_url"] != "https://docs.github.com/articles/locking-conversations/" {
		t.Errorf("a locked issue: %s", r.Raw)
	}
	wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/issues/14/comments", `{"body":"A collaborator."}`), http.StatusCreated, "")
}

func TestIssueCommentUpdateAndDelete(t *testing.T) {
	f := newBase(t)
	id := commentIDOf(t, f.send(http.MethodPost, world.Dana, "/repos/acme/api/issues/14/comments", `{"body":"First."}`))
	path := "/repos/acme/api/issues/comments/" + strconv.FormatInt(id, 10)

	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Dana, path, `{"body":"Edited."}`)
	}, twintest.Want{Actor: world.Dana, Payload: prdomain.IssueCommentEdited{Repo: "acme/api", Number: 14, Comment: id, Body: "Edited."}})
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["body"] != "Edited." {
		t.Errorf("the edit: %s", r.Raw)
	}

	// Only the author or an admin edits (captured: charlie refused,
	// issues-rest 105); a blank body is the update's own 422 (107).
	f.refused(t, http.MethodPatch, world.Erin, path, `{"body":"Nope."}`, http.StatusForbidden)
	r = f.refused(t, http.MethodPatch, world.Dana, path, `{"body":""}`, http.StatusUnprocessableEntity)
	if e := errorsOf(t, r); len(e) != 1 || e[0]["code"] != "custom" || e[0]["field"] != "body" || e[0]["message"] != "body cannot be blank" {
		t.Errorf("a blank body (captured: issues-rest 107): %s", r.Raw)
	}
	wantStatus(t, f.send(http.MethodPatch, world.Owner, path, `{"body":"An admin's edit."}`), http.StatusOK, "")

	// The author or write deletes (captured: 129, 133); a second delete is
	// a 404 (130).
	f.refused(t, http.MethodDelete, world.Erin, path, "", http.StatusForbidden)
	twintest.WantWrites(t, f.tw, func() {
		r = f.send(http.MethodDelete, world.Bob, path, "")
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.IssueCommentDeleted{Repo: "acme/api", Number: 14, Comment: id}})
	wantStatus(t, r, http.StatusNoContent, "")
	f.refused(t, http.MethodDelete, world.Bob, path, "", http.StatusNotFound)
	f.refused(t, http.MethodGet, world.Bob, path, "", http.StatusNotFound)
}

func TestIssueCommentPin(t *testing.T) {
	f := newBase(t)
	id := commentIDOf(t, f.send(http.MethodPost, world.Dana, "/repos/acme/api/issues/14/comments", `{"body":"Pin me."}`))
	other := commentIDOf(t, f.send(http.MethodPost, world.Dana, "/repos/acme/api/issues/14/comments", `{"body":"Not me."}`))
	path := "/repos/acme/api/issues/comments/" + strconv.FormatInt(id, 10) + "/pin"

	f.refused(t, http.MethodPut, world.Dana, path, "", http.StatusForbidden) // the author, without write (captured: charlie)
	var r reply
	twintest.WantWrites(t, f.tw, func() { r = f.send(http.MethodPut, world.Bob, path, "") },
		twintest.Want{Actor: world.Bob, Payload: prdomain.IssueCommentPinned{Repo: "acme/api", Number: 14, Comment: id}})
	wantStatus(t, r, http.StatusOK, "")
	pin := sub(t, r.object(t), "pin")
	if str(t, sub(t, pin, "pinned_by"), "login") != world.Bob || pin["pinned_at"] == nil {
		t.Errorf("pin %v", pin)
	}

	// Pinning the pinned comment changes nothing; the issue and a read show
	// the pin; a second comment can't be pinned beside it (not implemented).
	twintest.WantNoWrite(t, f.tw, func() { f.send(http.MethodPut, world.Bob, path, "") })
	if got := f.get(world.Dana, "/repos/acme/api/issues/comments/"+strconv.FormatInt(id, 10)).object(t); got["pin"] == nil {
		t.Errorf("the read: %v", got)
	}
	if pc := sub(t, f.get(world.Dana, "/repos/acme/api/issues/14").object(t), "pinned_comment"); int64(num(t, pc, "id")) != id {
		t.Errorf("the issue's pinned_comment: %v", pc)
	}
	f.refused(t, http.MethodPut, world.Bob, "/repos/acme/api/issues/comments/"+strconv.FormatInt(other, 10)+"/pin", "", http.StatusNotImplemented)

	// Unpinning: write only; 204; again, nothing.
	f.refused(t, http.MethodDelete, world.Dana, path, "", http.StatusForbidden)
	twintest.WantWrites(t, f.tw, func() { r = f.send(http.MethodDelete, world.Bob, path, "") },
		twintest.Want{Actor: world.Bob, Payload: prdomain.IssueCommentUnpinned{Repo: "acme/api", Number: 14, Comment: id}})
	wantStatus(t, r, http.StatusNoContent, "")
	twintest.WantNoWrite(t, f.tw, func() { f.send(http.MethodDelete, world.Bob, path, "") })
	if pc := f.get(world.Dana, "/repos/acme/api/issues/14").object(t)["pinned_comment"]; pc != nil {
		t.Errorf("the issue's pinned_comment after the unpin: %v", pc)
	}
}

// The body media types (captured: media-types 54 and 55): html is body_html
// alone, full is all three, and a body the twin can't render is not
// implemented rather than unrendered.
func TestIssueCommentBodyMediaTypes(t *testing.T) {
	f := newBase(t)
	id := commentIDOf(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/issues/14/comments", `{"body":"A comment after the merge."}`))
	md := commentIDOf(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/issues/14/comments", `{"body":"Some **bold** text, @dana."}`))
	path := "/repos/acme/api/issues/comments/" + strconv.FormatInt(id, 10)

	got := f.get(world.Dana, path, "Accept", "application/vnd.github.html+json").object(t)
	if _, ok := got["body"]; ok || got["body_html"] != `<p dir="auto">A comment after the merge.</p>` {
		t.Errorf("html: %v", got)
	}
	got = f.get(world.Dana, path, "Accept", "application/vnd.github.full+json").object(t)
	if got["body"] != "A comment after the merge." || got["body_text"] != "A comment after the merge." || got["body_html"] != `<p dir="auto">A comment after the merge.</p>` {
		t.Errorf("full: %v", got)
	}
	got = f.get(world.Dana, path, "Accept", "application/vnd.github.text+json").object(t)
	if _, ok := got["body"]; ok || got["body_text"] != "A comment after the merge." {
		t.Errorf("text: %v", got)
	}
	if got := f.get(world.Dana, path, "Accept", "application/vnd.github.raw+json").object(t); got["body"] == nil || got["body_html"] != nil {
		t.Errorf("raw: %v", got)
	}
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/issues/comments/"+strconv.FormatInt(md, 10), "Accept", "application/vnd.github.full+json"), http.StatusNotImplemented, "")
	wantStatus(t, f.get(world.Dana, "/repos/acme/api/pulls/3", "Accept", "application/vnd.github.html+json"), http.StatusNotImplemented, "")
}
