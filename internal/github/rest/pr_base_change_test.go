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

// Base changes over REST (card 132): pulls/update with another base is one
// pr_edited, and the projection derives the rest. The base world's acme/api#7
// is alice's open pull request from request-logging into main, with dana's
// inline comment on middleware.go and no approval.

const pull7 = "/repos/acme/api/pulls/7"

// TestPullBaseChange: alice moves #7 onto a branch that already has its
// middleware.go commit, after a push of another file: the pull request now
// spans only the new commit, its file list loses middleware.go, dana's
// thread on it is outdated, its timeline has base_ref_changed, and moving it
// back restores it.
func TestPullBaseChange(t *testing.T) {
	f := newBase(t)
	head := str(t, sub(t, f.get(world.Alice, pull7).object(t), "head"), "sha")
	wantStatus(t, f.send(http.MethodPost, world.Alice, "/repos/acme/api/git/refs", `{"ref":"refs/heads/logging-base","sha":"`+head+`"}`), http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPut, world.Alice, "/repos/acme/api/contents/LOGGING.md",
		`{"message":"Document the logging","content":"TG9ncyBlYWNoIHJlcXVlc3QuCg==","branch":"request-logging"}`), http.StatusCreated, "")
	before := f.get(world.Alice, pull7).object(t)
	if jsonNumber(before["commits"]) != "2" || jsonNumber(before["changed_files"]) != "2" {
		t.Fatalf("before: commits %v, changed_files %v", before["commits"], before["changed_files"])
	}

	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Alice, pull7, `{"base":"logging-base"}`) },
		twintest.Want{Actor: world.Alice, Payload: prdomain.PREdited{Repo: "acme/api", Number: 7, Base: new("logging-base")}})
	wantStatus(t, r, http.StatusOK, "")
	got := r.object(t)
	if b := sub(t, got, "base"); str(t, b, "ref") != "logging-base" || str(t, b, "sha") != head {
		t.Errorf("base: %v", b)
	}
	if jsonNumber(got["commits"]) != "1" || jsonNumber(got["changed_files"]) != "1" {
		t.Errorf("after: commits %v, changed_files %v", got["commits"], got["changed_files"])
	}
	if back := f.get(world.Alice, pull7); back.Raw != r.Raw {
		t.Errorf("the 200 isn't pulls/get's body:\n%s\n%s", r.Raw, back.Raw)
	}
	files := f.get(world.Alice, pull7+"/files").list(t)
	if len(files) != 1 || files[0]["filename"] != "LOGGING.md" {
		t.Errorf("files: %v", files)
	}
	comments := f.get(world.Alice, pull7+"/comments").list(t)
	if len(comments) != 1 || comments[0]["line"] != nil {
		t.Errorf("dana's comment should be outdated (line null): %v", comments)
	}
	items := f.get(world.Alice, "/repos/acme/api/issues/7/timeline?per_page=100").list(t)
	kinds := make([]string, 0, len(items))
	for _, it := range items {
		kinds = append(kinds, fmt.Sprint(it["event"]))
	}
	if !strings.Contains(strings.Join(kinds, " "), "base_ref_changed") {
		t.Errorf("timeline: %v, want a base_ref_changed", kinds)
	}

	// Back to main: middleware.go is in the pull request again, and the
	// thread follows its line.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Alice, pull7, `{"base":"main","title":"Add request logging, documented"}`)
	},
		twintest.Want{Actor: world.Alice, Payload: prdomain.PREdited{Repo: "acme/api", Number: 7, Title: new("Add request logging, documented"), Base: new("main")}})
	wantStatus(t, r, http.StatusOK, "")
	got = r.object(t)
	if str(t, sub(t, got, "base"), "ref") != "main" || jsonNumber(got["commits"]) != "2" || jsonNumber(got["changed_files"]) != "2" {
		t.Errorf("back on main: %s", r.Raw)
	}
	if c := f.get(world.Alice, pull7+"/comments").list(t); c[0]["line"] == nil {
		t.Errorf("dana's comment is back in the diff: %v", c[0])
	}
}

// TestPullBaseChangeRefusals: what no capture shows GitHub's answer to, or
// the twin doesn't model, is a named 501 that appends nothing.
func TestPullBaseChangeRefusals(t *testing.T) {
	f := newBase(t)
	for _, c := range []struct{ login, path, body, says string }{
		{world.Alice, pull3, `{"base":"release"}`, "stale-approval rule"},                 // dana's approval, main's rule
		{world.Alice, "/repos/acme/api/pulls/5", `{"base":"release"}`, "closed"},          // closed
		{world.Owner, "/repos/acme/api/pulls/1", `{"base":"release"}`, "merged"},          // merged
		{world.Alice, pull7, `{"base":"nowhere"}`, "isn't there"},                         // no such branch
		{world.Alice, pull7, `{"base":"request-logging"}`, "is the head branch"},          // the head
		{world.Alice, pull7, `{"base":"alice:main"}`, "another repository"},               // owner:branch
		{world.Dana, pull7, `{"base":"release"}`, "may not edit"},                         // a reader, not the author
		{world.Alice, "/repos/acme/api/pulls/11", `{"base":"release"}`, "stale-approval"}, // approved after the force push
	} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, c.login, c.path, c.body) })
		wantStatus(t, r, http.StatusNotImplemented, "")
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) {
			t.Errorf("%s %s %s: %q, want it to say %q", c.login, c.path, c.body, msg, c.says)
		}
	}
}
