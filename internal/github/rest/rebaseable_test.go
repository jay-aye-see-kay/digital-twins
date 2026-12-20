package rest

import (
	"net/http"
	"testing"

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
	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"main","commits":[{"message":"Add words","files":[{"path":"words.txt","content":"one\ntwo\nthree\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"clean","from":"main","commits":[{"message":"Add a","files":[{"path":"a.txt","content":"a\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"there-and-back","from":"main","commits":[{"message":"Shout two","files":[{"path":"words.txt","content":"one\nTWO\nthree\n"}]},{"message":"Whisper two","files":[{"path":"words.txt","content":"one\ntwo\nthree\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"main","commits":[{"message":"Number two","files":[{"path":"words.txt","content":"one\n2\nthree\n"}]}]}}
{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"Clean","base":"main","head":"clean"}}
{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"There and back","base":"main","head":"there-and-back"}}`)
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

	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"main","commits":[{"message":"Add b","files":[{"path":"b.txt","content":"b\n"}]}]}}`)
	want("15", true, false, "after a push to the base")
	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"clean","commits":[{"message":"Add c","files":[{"path":"c.txt","content":"c\n"}]}]}}`)
	want("15", true, true, "after a push to the head")

	// The step clock has moved on by the time the close answers, so its
	// answer is a moment after it too (fidelity replays the same second).
	wantStatus(t, f.send(http.MethodPatch, world.Alice, "/repos/acme/api/pulls/15", `{"state":"closed"}`), http.StatusOK, "")
	want("15", true, false, "a moment after the close")
}
