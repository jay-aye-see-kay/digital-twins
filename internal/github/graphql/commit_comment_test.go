package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// commitCommentsSeed tells of commit comments in the base world: erin's on the
// tip of acme/api's main, alice's answer, erin's edit of hers, one of dana's
// that bob, with write, deletes, and bob's on the private acme/ops.
func commitCommentsSeed(t *testing.T, f *fixture) {
	t.Helper()
	tip := func(repo string) string {
		r := f.ask(world.Owner, fmt.Sprintf(`{ repository(owner: "acme", name: %q) { object(expression: "main") { oid } } }`, repo))
		return str(obj(obj(obj(r.Data)["repository"])["object"])["oid"])
	}
	api, first := tip("api"), f.tw.Status().Seq+1
	f.append(fmt.Sprintf(`{"actor":"erin","type":"commit_comment_posted","payload":{"repo":"acme/api","sha":%[1]q,"body":"Does this change the default timeout?"}}
{"actor":"alice","type":"commit_comment_posted","payload":{"repo":"acme/api","sha":%[1]q,"body":"It doesn't: the default is in config.go."}}
{"actor":"erin","type":"commit_comment_edited","payload":{"repo":"acme/api","comment":%[3]d,"body":"Does this change the default timeout for retries?"}}
{"actor":"dana","type":"commit_comment_posted","payload":{"repo":"acme/api","sha":%[1]q,"body":"Wrong commit, sorry."}}
{"actor":"bob","type":"commit_comment_deleted","payload":{"repo":"acme/api","comment":%[4]d}}
{"actor":"bob","type":"commit_comment_posted","payload":{"repo":"acme/ops","sha":%[2]q,"body":"Rolled out on Tuesday."}}`, api, tip("ops"), first, first+3))
}

// TestCommitComments (card 354, docs/domain-git.md#commit-comments): a
// repository's commit comments and a commit's, by ID, the comment's fields
// and its node, in the base world with commitCommentsSeed told after it.
// Believed throughout.
func TestCommitComments(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	commitCommentsSeed(t, f)
	const fields = `databaseId body author { login } authorAssociation path position includesCreatedEdit createdViaEmail viewerDidAuthor
		editor { login } repository { nameWithOwner } commit { oid }`
	r := f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { commitComments(first: 5) { totalCount nodes { id url resourcePath createdAt updatedAt publishedAt lastEditedAt `+fields+` } }
		object(expression: "main") { ... on Commit { oid comments(first: 1) { totalCount pageInfo { hasNextPage } edges { cursor node { body } } } } } } }`)
	if r.Errors != nil {
		t.Fatalf("%s", r.Raw)
	}
	repo := obj(obj(r.Data)["repository"])
	main := str(obj(repo["object"])["oid"])
	nodes := arr(obj(repo["commitComments"])["nodes"])
	if len(nodes) != 2 || obj(repo["commitComments"])["totalCount"] != float64(2) {
		t.Fatalf("acme/api's commit comments: %s", r.Raw)
	}
	first := obj(nodes[0])
	id := int64(first["databaseId"].(float64)) //nolint:forcetypeassert // a test's read
	path := fmt.Sprintf("/acme/api/commit/%s#commitcomment-%d", main, id)
	if first["url"] != "https://github.com"+path || first["resourcePath"] != path || first["createdAt"] == first["updatedAt"] ||
		first["publishedAt"] != first["createdAt"] || first["lastEditedAt"] != first["updatedAt"] {
		t.Errorf("erin's comment, edited: %v", first)
	}
	for _, k := range []string{"id", "url", "resourcePath", "createdAt", "updatedAt", "publishedAt", "lastEditedAt", "databaseId"} {
		delete(first, k)
		delete(obj(nodes[1]), k)
	}
	want := `[{"body":"Does this change the default timeout for retries?","author":{"login":"erin"},"authorAssociation":"NONE","path":null,"position":null,
		"includesCreatedEdit":true,"createdViaEmail":false,"viewerDidAuthor":true,"editor":{"login":"erin"},"repository":{"nameWithOwner":"acme/api"},"commit":{"oid":"` + main + `"}},
		{"body":"It doesn't: the default is in config.go.","author":{"login":"alice"},"authorAssociation":"MEMBER","path":null,"position":null,
		"includesCreatedEdit":false,"createdViaEmail":false,"viewerDidAuthor":false,"editor":null,"repository":{"nameWithOwner":"acme/api"},"commit":{"oid":"` + main + `"}}]`
	if got := jsonString(t, nodes); !sameJSON(t, got, want) {
		t.Errorf("the comments\n got %s\nwant %s", got, want)
	}
	of := obj(obj(repo["object"])["comments"])
	if of["totalCount"] != float64(2) || obj(of["pageInfo"])["hasNextPage"] != true || len(arr(of["edges"])) != 1 {
		t.Errorf("main's comments: %v", of)
	}
	// The node, to who reads the repository; the private one's to acme alone.
	node := func(who, id string) reply {
		return f.ask(who, fmt.Sprintf(`{ node(id: %q) { __typename ... on CommitComment { body } } }`, id))
	}
	mine := f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { commitComments(last: 1) { nodes { id } } } }`)
	node(world.Erin, firstID(mine.Data)).want(t, `{"node":{"__typename":"CommitComment","body":"It doesn't: the default is in config.go."}}`)
	ops := firstID(f.ask(world.Bob, `{ repository(owner: "acme", name: "ops") { commitComments(first: 1) { nodes { id } } } }`).Data)
	node(world.Bob, ops).want(t, `{"node":{"__typename":"CommitComment","body":"Rolled out on Tuesday."}}`)
	node(world.Erin, ops).wantError(t, typeNotFound, `["node"]`, "Could not resolve to a node with the global id of '"+ops+"'.")
	// What isn't served says so.
	f.ask(world.Erin, fmt.Sprintf(`{ node(id: %q) { ... on CommitComment { isMinimized } } }`, firstID(mine.Data))).
		wantError(t, typeNotImplemented, `["node","isMinimized"]`, "not implemented: CommitComment.isMinimized")
}
