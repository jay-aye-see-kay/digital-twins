package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestCommitCommentWritesReadBackAcrossAPIs (card 354): a commit comment
// made, edited and deleted over REST (GraphQL has no mutation for one) reads
// back the same through both APIs, to every viewer, as the commit comment
// entities compare them.
func TestCommitCommentWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	agrees := func(want int) {
		t.Helper()
		es := commitCommentEntities()
		entityAgrees(w.t, w.en, es[0], refRepo, w.viewers...)
		entityAgrees(w.t, w.en, es[1], refRepo+"@main", w.viewers...)
		if got := len(list(w.cl.get(w.owen, "/repos/"+refRepo+"/commits/"+w.main+"/comments").body)); got != want {
			t.Errorf("%d comments on main, want %d", got, want)
		}
	}
	send := func(step, method, path, token, body string, status int) map[string]any {
		t.Helper()
		r := w.cl.send(method, "/repos/"+refRepo+path, token, "", body)
		if r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		return obj(r.body)
	}
	before := len(list(w.cl.get(w.owen, "/repos/"+refRepo+"/commits/"+w.main+"/comments").body))
	agrees(before)
	made := send("create", http.MethodPost, "/commits/"+w.main+"/comments", w.owen.Token, `{"body":"Why this?"}`, http.StatusCreated)
	agrees(before + 1)
	path := fmt.Sprintf("/comments/%.0f", num(made["id"]))
	if got := send("edit", http.MethodPatch, path, w.owen.Token, `{"body":"Why this, and why now?"}`, http.StatusOK); got["body"] != "Why this, and why now?" {
		t.Errorf("the edited comment: %v", got)
	}
	agrees(before + 1)
	send("delete", http.MethodDelete, path, w.owen.Token, "", http.StatusNoContent)
	agrees(before)
}
