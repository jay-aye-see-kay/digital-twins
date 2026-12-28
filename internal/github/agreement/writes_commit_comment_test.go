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
		for _, e := range commitCommentEntities() {
			sub := refRepo
			if e.name == "commit comments" {
				sub += "@main"
			}
			entityAgrees(w.t, w.en, e, sub, w.viewers...)
		}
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
	reactToCommitComment(t, w, made, func() { agrees(before + 1) })
	if got := send("edit", http.MethodPatch, path, w.owen.Token, `{"body":"Why this, and why now?"}`, http.StatusOK); got["body"] != "Why this, and why now?" {
		t.Errorf("the edited comment: %v", got)
	}
	agrees(before + 1)
	send("delete", http.MethodDelete, path, w.owen.Token, "", http.StatusNoContent)
	agrees(before)
}

// reactToCommitComment (card 355) reacts to the comment over each API, the same again,
// and takes both back, with agrees after each.
func reactToCommitComment(t *testing.T, w refWriter, made map[string]any, agrees func()) {
	t.Helper()
	path := fmt.Sprintf("/comments/%.0f", num(made["id"]))
	send := func(step, method, path, token, body string, status int) map[string]any {
		t.Helper()
		r := w.cl.send(method, "/repos/"+refRepo+path, token, "", body)
		if r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		return obj(r.body)
	}
	rc := send("react", http.MethodPost, path+"/reactions", w.owen.Token, `{"content":"rocket"}`, http.StatusCreated)
	send("react again", http.MethodPost, path+"/reactions", w.owen.Token, `{"content":"rocket"}`, http.StatusOK)
	mutate := func(mutation, content string) {
		t.Helper()
		q := fmt.Sprintf(`mutation { %s(input: {subjectId: %q, content: %s}) { reaction { content } subject { id } } }`, mutation, str(made["node_id"]), content)
		if r := w.cl.graphql(w.owen, q); r.status != http.StatusOK || len(r.errors) != 0 {
			t.Fatalf("%s: %d %s", mutation, r.status, r.raw)
		}
	}
	mutate("addReaction", "EYES")
	agrees()
	mutate("removeReaction", "ROCKET")
	agrees()
	send("unreact", http.MethodDelete, fmt.Sprintf("%s/reactions/%.0f", path, num(rc["id"])), w.owen.Token, "", http.StatusNotFound)
	eyes := list(w.cl.get(w.owen, "/repos/"+refRepo+path+"/reactions").body)
	if len(eyes) != 1 || obj(eyes[0])["content"] != "eyes" {
		t.Fatalf("the reactions left: %v", eyes)
	}
	send("unreact", http.MethodDelete, fmt.Sprintf("%s/reactions/%.0f", path, num(obj(eyes[0])["id"])), w.owen.Token, "", http.StatusNoContent)
	agrees()
}
