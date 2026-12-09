package rest

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Issue comment writes over REST (card 094), on the base world's acme/api:
// alice has write, dana the organisation's read, erin isn't in acme, the
// owner is an admin; #14 is dana's open plain issue, #3 alice's open pull
// request.

// postComment posts a comment as login and returns its ID.
func (f *fixture) postComment(t *testing.T, login string, number int, body string) int64 {
	t.Helper()
	r := f.send(http.MethodPost, login, fmt.Sprintf("/repos/acme/api/issues/%d/comments", number), `{"body":"`+body+`"}`)
	wantStatus(t, r, http.StatusCreated, "")
	return int64(num(t, r.object(t), "id"))
}

func TestIssueCommentCreate(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Erin, "/repos/acme/api/issues/14/comments", `{"body":"From outside."}`) },
		twintest.Want{Actor: world.Erin, Payload: prdomain.IssueCommentPosted{Repo: "acme/api", Number: 14, Body: "From outside."}})
	wantStatus(t, r, http.StatusCreated, "")
	c := r.object(t)
	if loc := r.Header.Get("Location"); loc != c["url"] {
		t.Errorf("Location %q, want the comment's url %v", loc, c["url"])
	}
	if c["body"] != "From outside." || c["author_association"] != "NONE" || c["pin"] != nil || c["minimized"] != nil {
		t.Errorf("the new comment: %s", r.Raw)
	}
	if _, ok := c["pin"]; !ok {
		t.Errorf("no pin: %s", r.Raw)
	}
	if is := f.get(world.Alice, "/repos/acme/api/issues/14").object(t); is["updated_at"] != c["created_at"] {
		t.Errorf("the issue's updated_at %v, want the comment's %v", is["updated_at"], c["created_at"])
	}
	// On a pull request too.
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Dana, "/repos/acme/api/issues/3/comments", `{"body":"Looks fine."}`) },
		twintest.Want{Actor: world.Dana, Payload: prdomain.IssueCommentPosted{Repo: "acme/api", Number: 3, Body: "Looks fine."}})
	wantStatus(t, r, http.StatusCreated, "")
}

func TestIssueCommentCreateRefusals(t *testing.T) {
	f := newBase(t)
	f.refused(t, http.MethodPost, "", "/repos/acme/api/issues/14/comments", `{"body":"x"}`, http.StatusUnauthorized)
	f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/issues/9999/comments", `{"body":"x"}`, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Erin, "/repos/acme/ops/issues/4/comments", `{"body":"x"}`, http.StatusNotFound)
	r := f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/issues/14/comments", `{"body":""}`, http.StatusUnprocessableEntity)
	if e := errorsOf(t, r); len(e) != 1 || e[0]["message"] != "Body cannot be blank" || e[0]["code"] != "unprocessable" || e[0]["field"] != "data" {
		t.Errorf("a blank body: %s", r.Raw)
	}

	// Locked: only write may comment (captured: issues-rest 077 and 078).
	f.send(http.MethodPut, world.Alice, "/repos/acme/api/issues/14/lock", "")
	r = f.refused(t, http.MethodPost, world.Dana, "/repos/acme/api/issues/14/comments", `{"body":"x"}`, http.StatusForbidden)
	wantStatus(t, r, http.StatusForbidden, msgCommentLocked)
	f.postComment(t, world.Alice, 14, "A writer may.")

	// Blocked by the repository's owner (believed): not implemented.
	f.append(`{"actor":"owen","type":"user_blocked","payload":{"blocker":"acme","user":"erin"}}`)
	f.refused(t, http.MethodPost, world.Erin, "/repos/acme/api/issues/13/comments", `{"body":"x"}`, http.StatusNotImplemented)
}

func TestIssueCommentUpdateAndDelete(t *testing.T) {
	f := newBase(t)
	mine := f.postComment(t, world.Dana, 14, "Mine.")
	path := fmt.Sprintf("/repos/acme/api/issues/comments/%d", mine)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Dana, path, `{"body":"Mine, edited."}`) },
		twintest.Want{Actor: world.Dana, Payload: prdomain.IssueCommentEdited{Repo: "acme/api", Number: 14, Comment: mine, Body: "Mine, edited."}})
	wantStatus(t, r, http.StatusOK, "")
	if c := r.object(t); c["body"] != "Mine, edited." || c["updated_at"] == c["created_at"] {
		t.Errorf("edited: %s", r.Raw)
	}
	// Someone else without admin: 403 (captured: issues-rest 105).
	wantStatus(t, f.refused(t, http.MethodPatch, world.Alice, path, `{"body":"x"}`, http.StatusForbidden), http.StatusForbidden, msgNeedRepoAdmin)
	r = f.refused(t, http.MethodPatch, world.Dana, path, `{"body":""}`, http.StatusUnprocessableEntity)
	if e := errorsOf(t, r); len(e) != 1 || e[0]["message"] != "body cannot be blank" || e[0]["code"] != "custom" || e[0]["field"] != "body" {
		t.Errorf("a blank body: %s", r.Raw)
	}
	f.refused(t, http.MethodPatch, world.Alice, "/repos/acme/api/issues/comments/99999999", `{"body":"x"}`, http.StatusNotFound)

	// Delete: not by read (403), by write (204), then 404.
	wantStatus(t, f.refused(t, http.MethodDelete, world.Erin, path, "", http.StatusForbidden), http.StatusForbidden, msgNeedRepoAdmin)
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Alice, path, "") },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueCommentDeleted{Repo: "acme/api", Number: 14, Comment: mine}})
	wantStatus(t, r, http.StatusNoContent, "")
	f.refused(t, http.MethodDelete, world.Alice, path, "", http.StatusNotFound)
}

func TestIssueCommentPin(t *testing.T) {
	f := newBase(t)
	id := f.postComment(t, world.Dana, 14, "Pin me.")
	other := f.postComment(t, world.Dana, 14, "Not me.")
	path := fmt.Sprintf("/repos/acme/api/issues/comments/%d/pin", id)
	before := f.get(world.Alice, fmt.Sprintf("/repos/acme/api/issues/comments/%d", id)).object(t)

	wantStatus(t, f.refused(t, http.MethodPut, world.Dana, path, "", http.StatusForbidden), http.StatusForbidden, msgNeedRepoAdmin)
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Alice, path, "") },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueCommentPinned{Repo: "acme/api", Number: 14, Comment: id}})
	wantStatus(t, r, http.StatusOK, "")
	c := r.object(t)
	if pin := sub(t, c, "pin"); str(t, sub(t, pin, "pinned_by"), "login") != world.Alice || pin["pinned_at"] == nil {
		t.Errorf("the pin: %s", r.Raw)
	}
	if c["updated_at"] != before["updated_at"] {
		t.Errorf("a pin moved updated_at: %v, was %v", c["updated_at"], before["updated_at"])
	}
	if is := f.get(world.Dana, "/repos/acme/api/issues/14").object(t); int64(num(t, sub(t, is, "pinned_comment"), "id")) != id {
		t.Errorf("pinned_comment: %v", is["pinned_comment"])
	}
	// Another while one is pinned, or the pinned one again: not recorded.
	f.refused(t, http.MethodPut, world.Alice, fmt.Sprintf("/repos/acme/api/issues/comments/%d/pin", other), "", http.StatusNotImplemented)
	f.refused(t, http.MethodPut, world.Alice, path, "", http.StatusNotImplemented)

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Alice, path, "") },
		twintest.Want{Actor: world.Alice, Payload: prdomain.IssueCommentUnpinned{Repo: "acme/api", Number: 14, Comment: id}})
	wantStatus(t, r, http.StatusNoContent, "")
	f.refused(t, http.MethodDelete, world.Alice, path, "", http.StatusNotImplemented)
	if is := f.get(world.Dana, "/repos/acme/api/issues/14").object(t); is["pinned_comment"] != nil {
		t.Errorf("pinned_comment after the unpin: %v", is["pinned_comment"])
	}
}
