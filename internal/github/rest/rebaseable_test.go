package rest

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestPullRebaseable (card 136): rebaseable is the test rebase's answer
// (prproj testRebase): true for commits that replay cleanly, false for a
// pull request whose commits conflict one at a time though the merge
// doesn't, which a rebase merge then refuses with a 405 (believed); false
// after a push to the base until the head moves (captured: merge-gate 049
// to 076); and false a moment after a close, the close's own answer keeping
// it (captured: pr-bumps 367 and 368; the replay checks that second).
func TestPullRebaseable(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Add words", Files: []prdomain.File{{Path: "words.txt", Content: "one\ntwo\nthree\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "clean", From: "main", Commits: []prdomain.PushedCommit{{Message: "Add a", Files: []prdomain.File{{Path: "a.txt", Content: "a\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "there-and-back", From: "main", Commits: []prdomain.PushedCommit{{Message: "Shout two", Files: []prdomain.File{{Path: "words.txt", Content: "one\nTWO\nthree\n"}}}, {Message: "Whisper two", Files: []prdomain.File{{Path: "words.txt", Content: "one\ntwo\nthree\n"}}}}}),
		eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Number two", Files: []prdomain.File{{Path: "words.txt", Content: "one\n2\nthree\n"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Clean", Base: "main", Head: "clean"}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "There and back", Base: "main", Head: "there-and-back"}))
	read := func(n string) map[string]any { return f.get(world.Alice, "/repos/acme/api/pulls/"+n).object(t) }
	want := func(n string, mergeable, rebaseable any, why string) {
		t.Helper()
		if p := read(n); p["mergeable"] != mergeable || p["rebaseable"] != rebaseable {
			t.Errorf("%s: #%s mergeable %v rebaseable %v, want %v %v", why, n, p["mergeable"], p["rebaseable"], mergeable, rebaseable)
		}
	}
	want("15", true, true, "a clean rebase")
	want("16", true, false, "a rebase that conflicts where the merge doesn't")

	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Alice, "/repos/acme/api/pulls/16/merge", `{"merge_method":"rebase"}`)
	})
	if r.Status != http.StatusMethodNotAllowed || r.object(t)["message"] != "This branch can't be rebased" {
		t.Errorf("a rebase merge that can't rebase: %d %s", r.Status, r.Raw)
	}

	f.append(eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Add b", Files: []prdomain.File{{Path: "b.txt", Content: "b\n"}}}}}))
	want("15", true, false, "after a push to the base")
	f.append(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "clean", Commits: []prdomain.PushedCommit{{Message: "Add c", Files: []prdomain.File{{Path: "c.txt", Content: "c\n"}}}}}))
	want("15", true, true, "after a push to the head")

	// The step clock has moved on by the time the close answers, so its
	// answer is a moment after it too (fidelity replays the same second).
	wantStatus(t, f.send(http.MethodPatch, world.Alice, "/repos/acme/api/pulls/15", `{"state":"closed"}`), http.StatusOK, "")
	want("15", true, false, "a moment after the close")
}
