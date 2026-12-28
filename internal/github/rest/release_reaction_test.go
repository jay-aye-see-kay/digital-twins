package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestReleaseReactions (card 356, docs/domain-releases.md#reactions): a
// published release takes six emoji from anyone who reads the repository,
// 201, and the same again is 200 with the first; its body has a rollup only
// once somebody reacted (observed on public repositories); its user takes a
// reaction back, and nobody else. Believed: an issue's answers, which are
// captured, with a release's own list of emoji.
func TestReleaseReactions(t *testing.T) { //nolint:funlen // one release's reactions, then each refusal
	t.Parallel()
	f := newBase(t)
	made := f.send(http.MethodPost, alice, relPath, `{"tag_name":"v1.0.0","name":"One"}`)
	id := releaseID(t, made)
	one := fmt.Sprintf("%s/%d", relPath, id)
	reactions := one + "/reactions"
	if _, has := made.object(t)["reactions"]; has {
		t.Errorf("a release nobody reacted to has a rollup: %s", made.Raw)
	}
	if got := f.get("", reactions).list(t); len(got) != 0 {
		t.Errorf("its reactions: %v", got)
	}
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Erin, reactions, `{"content":"hooray"}`) },
		twintest.Want{Actor: world.Erin, Payload: prdomain.ReleaseReactionAdded{Repo: world.RepoAPI, Release: id, Content: prdomain.Hooray}})
	wantStatus(t, r, http.StatusCreated, "")
	first := r.object(t)
	if first["content"] != "hooray" || sub(t, first, "user")["login"] != "erin" || !strings.HasPrefix(str(t, first, "node_id"), "REA_") {
		t.Errorf("created %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Erin, reactions, `{"content":"hooray"}`) })
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["id"] != first["id"] {
		t.Errorf("the same again: %s", r.Raw)
	}
	wantStatus(t, f.send(http.MethodPost, world.Dana, reactions, `{"content":"rocket"}`), http.StatusCreated, "")
	// The rollup has all ten keys, and is in every read of the release;
	// updated_at doesn't move.
	before := made.object(t)
	for _, path := range []string{one, relPath + "/latest", relPath + "/tags/v1.0.0"} {
		got := f.get("", path).object(t)
		roll := sub(t, got, "reactions")
		if len(roll) != 10 || roll["url"] != "http://twin.test"+reactions || roll["total_count"] != float64(2) || roll["hooray"] != float64(1) || roll["rocket"] != float64(1) ||
			roll["-1"] != float64(0) || roll["confused"] != float64(0) || got["updated_at"] != before["updated_at"] {
			t.Errorf("GET %s: %v", path, got)
		}
	}
	if list := f.get("", relPath).list(t); len(list) != 1 || sub(t, list[0], "reactions")["total_count"] != float64(2) {
		t.Errorf("the list: %v", list)
	}
	page := f.get("", reactions+"?per_page=1")
	if got := page.list(t); len(got) != 1 || sub(t, got[0], "user")["login"] != "erin" || !strings.Contains(page.Header.Get("Link"), `rel="next"`) {
		t.Errorf("a page of one: %s, Link %q", page.Raw, page.Header.Get("Link"))
	}
	if got := f.get("", reactions+"?content=rocket").list(t); len(got) != 1 || got[0]["content"] != "rocket" {
		t.Errorf("rockets: %v", got)
	}
	// Refusals append nothing. A release takes no -1 and no confused.
	draft := releaseID(t, f.send(http.MethodPost, alice, relPath, `{"tag_name":"v2.0.0","draft":true}`))
	del := fmt.Sprintf("%s/%d", reactions, num(t, first, "id"))
	const six = `is not a member of ["+1", "laugh", "heart", "hooray", "rocket", "eyes"].`
	for _, c := range []struct {
		method, who, path, body string
		status                  int
		message                 string
	}{
		{http.MethodPost, "", reactions, `{"content":"+1"}`, http.StatusUnauthorized, "Requires authentication"},
		{http.MethodPost, world.Dana, reactions, `{"content":"-1"}`, http.StatusUnprocessableEntity, "Invalid request.\n\n-1 " + six},
		{http.MethodPost, world.Dana, reactions, `{"content":"confused"}`, http.StatusUnprocessableEntity, "Invalid request.\n\nconfused " + six},
		{http.MethodPost, world.Dana, relPath + "/999999/reactions", `{"content":"+1"}`, http.StatusNotFound, "Not Found"},
		{http.MethodPost, alice, fmt.Sprintf("%s/%d/reactions", relPath, draft), `{"content":"+1"}`, http.StatusNotImplemented, "not implemented: GitHub's answer to the reactions of a draft release"},
		{http.MethodGet, alice, fmt.Sprintf("%s/%d/reactions", relPath, draft), "", http.StatusNotImplemented, "not implemented: GitHub's answer to the reactions of a draft release"},
		{http.MethodGet, world.Erin, fmt.Sprintf("%s/%d/reactions", relPath, draft), "", http.StatusNotFound, "Not Found"},
		{http.MethodPost, world.AppBot, reactions, `{"content":"+1"}`, http.StatusNotImplemented, "not implemented: a write by an App's installation token"},
		{http.MethodDelete, world.Dana, del, "", http.StatusForbidden, "Must have admin rights to Repository."},
		{http.MethodDelete, world.Owner, del, "", http.StatusForbidden, "Must have admin rights to Repository."},
		{http.MethodDelete, world.Erin, reactions + "/999999", "", http.StatusNotFound, "Not Found"},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.who, c.path, c.body) })
		if r.Status != c.status || !strings.HasPrefix(str(t, r.object(t), "message"), c.message) {
			t.Errorf("%s %s as %q with %s: %d %s, want %d %s", c.method, c.path, c.who, c.body, r.Status, r.Raw, c.status, c.message)
		}
	}
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Erin, del, "") },
		twintest.Want{Actor: world.Erin, Payload: prdomain.ReleaseReactionRemoved{Repo: world.RepoAPI, Release: id, Content: prdomain.Hooray}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.send(http.MethodDelete, world.Erin, del, ""), http.StatusNotFound, "Not Found")
	// A deleted release's reactions go with it.
	wantStatus(t, f.send(http.MethodDelete, alice, one, ""), http.StatusNoContent, "")
	wantStatus(t, f.get("", reactions), http.StatusNotFound, "Not Found")
}
