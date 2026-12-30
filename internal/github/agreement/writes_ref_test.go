package agreement

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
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

// TestBranchRESTWritesReadBackAcrossAPIs (card 110): a branch renamed and
// another merged into it read back the same through both APIs, as the
// branch entity compares them, and as the write meant.
func TestBranchRESTWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	w.ref = branchEntities()[1]
	send := func(step, path, body string, status int) map[string]any {
		t.Helper()
		r := w.cl.send(http.MethodPost, "/repos/"+refRepo+"/"+path, w.owen.Token, "", body)
		if r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		return obj(r.body)
	}
	send("POST refs", "git/refs", `{"ref":"refs/heads/w-ren","sha":"`+w.main+`"}`, http.StatusCreated)
	send("POST rename", "branches/w-ren/rename", `{"new_name":"w-renamed"}`, http.StatusCreated)
	if w.sha("heads/w-ren") != "" || w.sha("heads/w-renamed") != w.main {
		t.Errorf("after the rename: w-ren at %q, w-renamed at %q", w.sha("heads/w-ren"), w.sha("heads/w-renamed"))
	}
	w.agrees("heads/w-ren")
	w.agrees("heads/w-renamed")

	// A side branch with one commit of its own, merged into w-renamed.
	g := w.cl.get(w.owen, "/repos/"+refRepo+"/git/commits/"+w.main)
	tree := str(obj(obj(g.body)["tree"])["sha"])
	c := send("POST commits", "git/commits", fmt.Sprintf(`{"message":"Side","tree":%q,"parents":[%q]}`, tree, w.main), http.StatusCreated)
	send("POST refs", "git/refs", `{"ref":"refs/heads/w-side","sha":"`+str(c["sha"])+`"}`, http.StatusCreated)
	m := send("POST merges", "merges", `{"base":"w-renamed","head":"w-side"}`, http.StatusCreated)
	if got := w.sha("heads/w-renamed"); got != str(m["sha"]) || got == w.main {
		t.Errorf("after the merge, w-renamed is at %q, the merge %v", got, m["sha"])
	}
	w.agrees("heads/w-renamed")
	send("POST merges again", "merges", `{"base":"w-renamed","head":"w-side"}`, http.StatusNoContent)

	// mergeBranch: another commit on w-side, merged by GraphQL.
	c2 := send("POST commits", "git/commits", fmt.Sprintf(`{"message":"Side two","tree":%q,"parents":[%q]}`, tree, str(c["sha"])), http.StatusCreated)
	if r := w.cl.send(http.MethodPatch, "/repos/"+refRepo+"/git/refs/heads/w-side", w.owen.Token, "", `{"sha":"`+str(c2["sha"])+`"}`); r.status != http.StatusOK {
		t.Fatalf("PATCH w-side: %d %s", r.status, r.raw)
	}
	id := str(obj(w.cl.graphql(w.owen, `{ `+gqlRepoRoot(refRepo)+` { id } }`).data["repository"])["id"])
	mb := w.cl.graphql(w.owen, fmt.Sprintf(`mutation { mergeBranch(input: {repositoryId: %q, base: "w-renamed", head: "w-side"}) { mergeCommit { oid } } }`, id))
	if len(mb.errors) > 0 {
		t.Fatalf("mergeBranch: %s", mb.raw)
	}
	if got := w.sha("heads/w-renamed"); got != str(obj(obj(mb.data["mergeBranch"])["mergeCommit"])["oid"]) {
		t.Errorf("after mergeBranch, w-renamed is at %q: %s", got, mb.raw)
	}
	w.agrees("heads/w-renamed")
}

// TestForkSyncReadsBackAcrossAPIs (card 274): a fork's branch synced over REST,
// which GraphQL has no mutation for, reads back the same through both APIs, and
// is its upstream's.
func TestForkSyncReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	const fork = "bob/dotfiles"
	w.en.appendEvents(eventlog.By("bob", orgdomain.RepoForked{Source: "frank/dotfiles", Owner: "bob", Name: "dotfiles"}),
		eventlog.By("frank", prdomain.CommitsPushed{Repo: "frank/dotfiles", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Ahead", Files: []prdomain.File{{Path: "ahead", Content: "ahead\n"}}}}}))
	tip := func(repo string) string {
		return str(obj(obj(w.cl.get(w.owen, "/repos/"+repo+"/git/ref/heads/main").body)["object"])["sha"])
	}
	upstream := tip("frank/dotfiles")
	if behind := tip(fork); behind == upstream || behind == "" {
		t.Fatalf("the fork is at %q, its upstream at %q", behind, upstream)
	}
	if r := w.cl.send(http.MethodPost, "/repos/"+fork+"/merge-upstream", viewerNamed("bob").Token, "", `{"branch":"main"}`); r.status != http.StatusOK {
		t.Fatalf("merge-upstream: %d %s", r.status, r.raw)
	}
	if got := tip(fork); got != upstream {
		t.Errorf("synced, the fork is at %s, want its upstream's %s", got, upstream)
	}
	entityAgrees(w.t, w.en, w.ref, fork+"@heads/main", w.viewers...)
}
