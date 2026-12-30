package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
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
	f.append(eventlog.By("erin", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: api, Body: "Does this change the default timeout?"}),
		eventlog.By("alice", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: api, Body: "It doesn't: the default is in config.go."}),
		eventlog.By("erin", prdomain.CommitCommentEdited{Repo: "acme/api", Comment: first, Body: "Does this change the default timeout for retries?"}),
		eventlog.By("dana", prdomain.CommitCommentPosted{Repo: "acme/api", SHA: api, Body: "Wrong commit, sorry."}),
		eventlog.By("bob", prdomain.CommitCommentDeleted{Repo: "acme/api", Comment: first + 3}),
		eventlog.By("bob", prdomain.CommitCommentPosted{Repo: "acme/ops", SHA: tip("ops"), Body: "Rolled out on Tuesday."}))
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

// TestCommitCommentReactions (card 355): addReaction and removeReaction take
// a commit comment, whose reactions, groups and viewerCanReact read as an
// issue comment's; an App's token is refused, by its permission or by name.
// Believed.
func TestCommitCommentReactions(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	commitCommentsSeed(t, f)
	id := firstID(f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { commitComments(first: 1) { nodes { id } } } }`).Data)
	add := func(who, content string) reply {
		return f.ask(who, fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: %s}) { reaction { content user { login } reactable { __typename ... on CommitComment { body } } }
			subject { __typename ... on CommitComment { reactions { totalCount viewerHasReacted } } } reactionGroups { content viewerHasReacted reactors(first: 2) { totalCount nodes { ... on User { login } } } } } }`, id, content))
	}
	r := add(world.Dana, "ROCKET")
	if r.Errors != nil {
		t.Fatalf("%s", r.Raw)
	}
	got := obj(obj(r.Data)["addReaction"])
	groups := arr(got["reactionGroups"])
	if jsonString(t, got["reaction"]) != `{"content":"ROCKET","reactable":{"__typename":"CommitComment","body":"Does this change the default timeout for retries?"},"user":{"login":"dana"}}` ||
		jsonString(t, got["subject"]) != `{"__typename":"CommitComment","reactions":{"totalCount":1,"viewerHasReacted":true}}` ||
		len(groups) != 8 || jsonString(t, groups[6]) != `{"content":"ROCKET","reactors":{"nodes":[{"login":"dana"}],"totalCount":1},"viewerHasReacted":true}` {
		t.Errorf("the payload: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		if again := add(world.Dana, "ROCKET"); again.Errors != nil {
			t.Errorf("the same again: %s", again.Raw)
		}
	})
	add(world.Erin, "EYES")
	f.ask(world.Bob, fmt.Sprintf(`{ node(id: %q) { ... on CommitComment { viewerCanReact reactions(first: 5, content: EYES) { totalCount viewerHasReacted nodes { content user { login } } } } } }`, id)).
		want(t, `{"node":{"viewerCanReact":true,"reactions":{"totalCount":1,"viewerHasReacted":false,"nodes":[{"content":"EYES","user":{"login":"erin"}}]}}}`)
	// The reaction's own node leads back to the comment.
	rea := firstID(f.ask(world.Bob, fmt.Sprintf(`{ node(id: %q) { ... on CommitComment { reactions(first: 1) { nodes { id } } } } }`, id)).Data)
	f.ask(world.Bob, fmt.Sprintf(`{ node(id: %q) { ... on Reaction { content reactable { ... on CommitComment { id } } } } }`, rea)).
		want(t, fmt.Sprintf(`{"node":{"content":"ROCKET","reactable":{"id":%q}}}`, id))
	// Taken back by its user; one the viewer hasn't is FORBIDDEN, as on an issue.
	remove := func(who, content string) reply {
		return f.ask(who, fmt.Sprintf(`mutation { removeReaction(input: {subjectId: %q, content: %s}) { subject { ... on CommitComment { reactions { totalCount } } } } }`, id, content))
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		remove(world.Bob, "ROCKET").wantError(t, typeForbidden, `["removeReaction"]`, "bob does not have the correct permissions to execute `RemoveReaction`")
		// The base world's App reads, and has neither Issues nor Contents at write.
		f.ask(world.AppBot, fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: EYES}) { clientMutationId } }`, id)).
			wantError(t, typeForbidden, `["addReaction"]`, "Resource not accessible by integration")
		f.ask(world.AppBot, fmt.Sprintf(`{ node(id: %q) { ... on CommitComment { viewerCanReact } } }`, id)).want(t, `{"node":{"viewerCanReact":false}}`)
	})
	remove(world.Dana, "ROCKET").wantData(t, `{"removeReaction":{"subject":{"reactions":{"totalCount":1}}}}`)
	// An archived repository takes none.
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}))
	f.ask(world.Bob, fmt.Sprintf(`{ node(id: %q) { ... on CommitComment { viewerCanReact } } }`, id)).want(t, `{"node":{"viewerCanReact":false}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		if r := add(world.Bob, "HEART"); len(r.Errors) != 1 {
			t.Errorf("in an archived repository: %s", r.Raw)
		}
	})
}
