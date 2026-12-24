package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// twoCommits are a pull request's first and last commits in acme/api: the
// first an ancestor of the last.
func twoCommits(t *testing.T, f *fixture) (first, last string) {
	t.Helper()
	for n := 1; n < 30; n++ {
		r := f.ask("alice", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { commits(first: 100) { nodes { commit { oid } } } } } }`, n))
		pr := obj(obj(r.Data)["repository"])["pullRequest"]
		if pr == nil {
			continue
		}
		if cs := arr(obj(obj(pr)["commits"])["nodes"]); len(cs) >= 2 {
			return str(obj(obj(cs[0])["commit"])["oid"]), str(obj(obj(cs[len(cs)-1])["commit"])["oid"])
		}
	}
	t.Fatal("no pull request in acme/api has two commits")
	return "", ""
}

// TestRefReads: the default branch as a ref, a missing ref, and what isn't
// implemented.
func TestRefReads(t *testing.T) {
	t.Parallel()
	f := readBase(t)

	// The default branch, by name and as defaultBranchRef: the same ref.
	byName := f.ask("dana", `{ repository(owner: "acme", name: "api") {
		defaultBranchRef { id name prefix target { ... on Commit { oid } } }
		ref(qualifiedName: "main") { id name prefix target { ... on Commit { oid } } repository { nameWithOwner } } } }`)
	r := obj(obj(byName.Data)["repository"])
	def, main := obj(r["defaultBranchRef"]), obj(r["ref"])
	if def["id"] != main["id"] || main["name"] != "main" || main["prefix"] != "refs/heads/" || !strings.HasPrefix(str(main["id"]), "REF_") ||
		len(str(obj(main["target"])["oid"])) != 40 || obj(main["target"])["oid"] != obj(def["target"])["oid"] ||
		obj(main["repository"])["nameWithOwner"] != "acme/api" {
		t.Errorf("main: %+v, default: %+v", main, def)
	}
	f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "refs/heads/nope") { id } } }`).
		want(t, `{"repository":{"ref":null}}`)
	f.ask("dana", `{ repository(owner: "acme", name: "api") { refs(refPrefix: "refs/heads", first: 1) { totalCount } } }`).
		wantError(t, "NOT_IMPLEMENTED", `["repository","refs"]`, "not implemented: Repository.refs with a refPrefix that doesn't end in /")
}

// TestRefMutations: a tag made, found, moved and deleted, and a branch made
// and deleted, by each mutation.
func TestRefMutations(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	first, last := twoCommits(t, f)
	repo := str(obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])

	// Creating: bob writes, dana reads; a taken name is UNPROCESSABLE.
	create := fmt.Sprintf(`mutation { createRef(input: {repositoryId: %q, name: "refs/tags/gql/v1", oid: %q}) { ref { id name prefix target { ... on Commit { oid } } } } }`, repo, first)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("dana", create).wantError(t, "FORBIDDEN", `["createRef"]`, "dana does not have the correct permissions to execute `CreateRef`")
	})
	made := f.ask("bob", create)
	tag := str(obj(obj(obj(made.Data)["createRef"])["ref"])["id"])
	made.want(t, `{"createRef":{"ref":{"id":"`+tag+`","name":"gql/v1","prefix":"refs/tags/","target":{"oid":"`+first+`"}}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("bob", create).wantError(t, "UNPROCESSABLE", `["createRef"]`, `A ref named "refs/tags/gql/v1" already exists in the repository.`)
	})

	// Found by its short name, by node ID, and under a prefix, named after it.
	f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "gql/v1") { id } } }`).
		want(t, `{"repository":{"ref":{"id":"`+tag+`"}}}`)
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on Ref { name prefix } } }`, tag)).
		want(t, `{"node":{"name":"gql/v1","prefix":"refs/tags/"}}`)
	f.ask("dana", `{ repository(owner: "acme", name: "api") { refs(refPrefix: "refs/tags/", first: 1) { totalCount edges { cursor node { name prefix } } pageInfo { hasNextPage } } } }`).
		want(t, `{"repository":{"refs":{"totalCount":1,"edges":[{"cursor":"MQ","node":{"name":"gql/v1","prefix":"refs/tags/"}}],"pageInfo":{"hasNextPage":false}}}}`)
	refsMoved(t, f, repo, tag, first, last)
}

// refsMoved moves TestRefMutations' tag, then updates and deletes refs.
func refsMoved(t *testing.T, f *fixture, repo, tag, first, last string) {
	t.Helper()
	// Moving: a fast-forward, the same place, a rewind (not implemented
	// without force), then forced.
	update := func(oid string, force bool) string {
		return fmt.Sprintf(`mutation { updateRef(input: {refId: %q, oid: %q, force: %v}) { ref { target { ... on Commit { oid } } } } }`, tag, oid, force)
	}
	f.ask("bob", update(last, false)).want(t, `{"updateRef":{"ref":{"target":{"oid":"`+last+`"}}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("bob", update(last, false)).want(t, `{"updateRef":{"ref":{"target":{"oid":"`+last+`"}}}}`)
		f.ask("bob", update(first, false)).wantError(t, "NOT_IMPLEMENTED", `["updateRef"]`, "not implemented: Mutation.updateRef that isn't a fast-forward, without force")
		f.ask("dana", update(first, true)).wantError(t, "FORBIDDEN", `["updateRef"]`, "dana does not have the correct permissions to execute `UpdateRef`")
	})
	f.ask("bob", update(first, true)).want(t, `{"updateRef":{"ref":{"target":{"oid":"`+first+`"}}}}`)

	// Several at once: one made, one deleted, all or none.
	refs := fmt.Sprintf(`mutation { updateRefs(input: {repositoryId: %q, refUpdates: [
		{name: "refs/heads/gql", afterOid: %q, beforeOid: "0000000000000000000000000000000000000000"},
		{name: "refs/tags/gql/v1", afterOid: "0000000000000000000000000000000000000000", beforeOid: %q}]}) { clientMutationId } }`, repo, last, first)
	f.ask("bob", refs).want(t, `{"updateRefs":{"clientMutationId":null}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("bob", refs).wantError(t, "NOT_IMPLEMENTED", `["updateRefs"]`, "not implemented: Mutation.updateRefs with a beforeOid the ref isn't at")
	})
	f.ask("dana", `{ repository(owner: "acme", name: "api") { gql: ref(qualifiedName: "gql") { target { ... on Commit { oid } } } tags: refs(refPrefix: "refs/tags/") { totalCount } } }`).
		want(t, `{"repository":{"gql":{"target":{"oid":"`+last+`"}},"tags":{"totalCount":0}}}`)
	f.ask("bob", fmt.Sprintf(`mutation { deleteRef(input: {refId: %q}) { clientMutationId } }`, tag)).
		wantError(t, "NOT_FOUND", `["deleteRef"]`, "Could not resolve to a node with the global id of '"+tag+"'.")

	// Deleting.
	branch := str(obj(obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "gql") { id } } }`).Data)["repository"])["ref"])["id"])
	del := fmt.Sprintf(`mutation { deleteRef(input: {refId: %q}) { clientMutationId } }`, branch)
	f.ask("bob", del).want(t, `{"deleteRef":{"clientMutationId":null}}`)
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { id } }`, branch)).
		wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of '"+branch+"'.")
}

// TestPullMergeRefs: refs/pull/N/merge, by name and under refs/pull/, is an
// open pull request's potentialMergeCommit, with the commit as its target;
// a pull request with none has no such ref (card 137, believed).
func TestPullMergeRefs(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	data := f.ask("dana", `{ repository(owner: "acme", name: "api") {
		pullRequests(first: 100) { nodes { number state potentialMergeCommit { oid } } }
		refs(refPrefix: "refs/pull/", first: 100) { nodes { name target { oid } } } } }`)
	repo := obj(obj(data.Data)["repository"])
	listed := map[string]string{}
	for _, n := range arr(obj(repo["refs"])["nodes"]) {
		listed[str(obj(n)["name"])] = str(obj(obj(n)["target"])["oid"])
	}
	withRef := 0
	for _, p := range arr(obj(repo["pullRequests"])["nodes"]) {
		n := fmt.Sprint(obj(p)["number"])
		want := ""
		if pm := obj(obj(p)["potentialMergeCommit"]); obj(p)["state"] == "OPEN" && pm != nil {
			want = str(pm["oid"])
			withRef++
		}
		if listed[n+"/merge"] != want {
			t.Errorf("#%s (%v): refs/pull/%s/merge lists %q, want %q", n, obj(p)["state"], n, listed[n+"/merge"], want)
		}
		r := f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "refs/pull/`+n+`/merge") { prefix name target { oid ... on Commit { parents(first: 2) { totalCount } } } } } }`)
		ref := obj(obj(obj(r.Data)["repository"])["ref"])
		switch {
		case want == "" && ref != nil:
			t.Errorf("#%s: ref %v, want null", n, ref)
		case want != "" && (ref == nil || str(obj(ref["target"])["oid"]) != want || ref["prefix"] != "refs/pull/"+n+"/" || ref["name"] != "merge"):
			t.Errorf("#%s: ref %v, want the test merge %s", n, ref, want)
		}
	}
	if withRef == 0 {
		t.Error("no open pull request in acme/api has a test merge")
	}
}
