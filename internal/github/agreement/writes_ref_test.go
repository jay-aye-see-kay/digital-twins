package agreement

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// refWriter is a writer of acme/ops's refs as owen, and the viewers each
// write is read back as.
type refWriter struct {
	settingsWriter
	ref     entity
	main    string
	viewers []string
}

const refRepo = "acme/ops"

func newRefWriter(t *testing.T) refWriter {
	t.Helper()
	w := refWriter{settingsWriter: newSettingsWriter(t), ref: refEntities()[1], viewers: []string{"owen", "alice", "tom", "erin", ""}}
	if w.main = w.sha("heads/main"); w.main == "" {
		t.Fatalf("%s has no main", refRepo)
	}
	return w
}

// sha is the commit a ref names, read over REST ("" for none).
func (w refWriter) sha(name string) string {
	w.t.Helper()
	return str(obj(obj(w.cl.get(w.owen, "/repos/"+refRepo+"/git/ref/"+name).body)["object"])["sha"])
}

// agrees reads a ref back through both APIs as every viewer.
func (w refWriter) agrees(name string) {
	w.t.Helper()
	entityAgrees(w.t, w.en, w.ref, refRepo+"@"+name, w.viewers...)
}

// TestRefRESTWritesReadBackAcrossAPIs (card 107): REST's create, update
// and delete of a ref read back the same through both APIs, as the ref
// entity compares them, and as the write meant.
func TestRefRESTWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	send := func(step, method, path, body string, status int) {
		t.Helper()
		if r := w.cl.send(method, "/repos/"+refRepo+"/git/"+path, w.owen.Token, "", body); r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
	}
	send("POST refs", http.MethodPost, "refs", `{"ref":"refs/heads/w-rest","sha":"`+w.main+`"}`, http.StatusCreated)
	if got := w.sha("heads/w-rest"); got != w.main {
		t.Errorf("after POST refs, w-rest is %q, want main's %s", got, w.main)
	}
	w.agrees("heads/w-rest")
	send("PATCH ref", http.MethodPatch, "refs/heads/w-rest", `{"sha":"`+w.main+`","force":true}`, http.StatusOK)
	w.agrees("heads/w-rest")
	send("DELETE ref", http.MethodDelete, "refs/heads/w-rest", "", http.StatusNoContent)
	w.agrees("heads/w-rest")
}

// TestRefMutationsReadBackAcrossAPIs (card 107): createRef, updateRef,
// updateRefs and deleteRef read back the same through both APIs.
func TestRefMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	mutate := func(step, mutation string) map[string]any {
		t.Helper()
		g := w.cl.graphql(w.owen, "mutation { "+mutation+" }")
		if len(g.errors) > 0 {
			t.Fatalf("%s: %s", step, g.raw)
		}
		return g.data
	}
	id := str(obj(w.cl.graphql(w.owen, `{ `+gqlRepoRoot(refRepo)+` { id } }`).data["repository"])["id"])
	made := mutate("createRef", fmt.Sprintf(`createRef(input: {repositoryId: %q, name: "refs/tags/w-gql", oid: %q}) { ref { id name prefix } }`, id, w.main))
	created := obj(obj(made["createRef"])["ref"])
	if created["name"] != "w-gql" || created["prefix"] != "refs/tags/" {
		t.Errorf("createRef's ref: %v", created)
	}
	w.agrees("tags/w-gql")
	mutate("updateRef", fmt.Sprintf(`updateRef(input: {refId: %q, oid: %q, force: true}) { ref { id } }`, str(created["id"]), w.main))
	w.agrees("tags/w-gql")
	mutate("updateRefs", fmt.Sprintf(`updateRefs(input: {repositoryId: %q, refUpdates: [{name: "refs/heads/w-many", afterOid: %q}, {name: "refs/tags/w-gql", afterOid: %q}]}) { clientMutationId }`,
		id, w.main, strings.Repeat("0", 40)))
	if got := w.sha("heads/w-many"); got != w.main {
		t.Errorf("after updateRefs, w-many is %q, want main's %s", got, w.main)
	}
	w.agrees("heads/w-many")
	w.agrees("tags/w-gql")
	many := str(obj(obj(w.cl.graphql(w.owen, `{ `+gqlRepoRoot(refRepo)+` { ref(qualifiedName: "refs/heads/w-many") { id } } }`).data["repository"])["ref"])["id"])
	mutate("deleteRef", fmt.Sprintf(`deleteRef(input: {refId: %q}) { clientMutationId }`, many))
	if got := w.sha("heads/w-many"); got != "" {
		t.Errorf("after deleteRef, w-many is still at %s", got)
	}
	w.agrees("heads/w-many")
}
