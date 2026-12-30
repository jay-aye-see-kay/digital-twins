package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// partNode asks for what every part of a pull request has by its node ID.
func (f *fixture) partNode(viewer, id string) reply {
	f.t.Helper()
	return f.ask(viewer, fmt.Sprintf(`{ node(id: %q) { __typename id
		... on Commit { oid message repository { nameWithOwner } }
		... on PullRequestCommit { commit { id } pullRequest { number } }
		... on Reaction { databaseId content user { login } reactable { __typename id } } } }`, id))
}

func notThere(id string) string {
	return "Could not resolve to a node with the global id of '" + id + "'."
}

// TestPullPartNodes: node(id:) of a commit and of a pull request's commit gives
// what the connection did, and nothing to a viewer who can't read the
// repository.
func TestPullPartNodes(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask(world.Alice, `{ repository(owner: "acme", name: "ops") { pullRequest(number: 2) { commits(first: 1) { nodes { id commit { id oid } } } } } }`)
	entry := lookup(r.Data, "repository", "pullRequest", "commits", "nodes", 0)
	listed, commit, sha := str(lookup(entry, "id")), str(lookup(entry, "commit", "id")), str(lookup(entry, "commit", "oid"))
	if listed == "" || commit == "" {
		t.Fatal(r.Raw)
	}
	n := f.partNode(world.Alice, commit)
	if len(n.Errors) != 0 || lookup(n.Data, "node", "__typename") != "Commit" || lookup(n.Data, "node", "id") != commit ||
		lookup(n.Data, "node", "oid") != sha || lookup(n.Data, "node", "repository", "nameWithOwner") != world.RepoOps {
		t.Errorf("a commit: %s", n.Raw)
	}
	f.partNode(world.Alice, listed).want(t, fmt.Sprintf(`{"node":{"__typename":"PullRequestCommit","id":%q,"commit":{"id":%q},"pullRequest":{"number":2}}}`, listed, commit))
	for _, id := range []string{commit, listed} {
		hidden := f.partNode(world.Erin, id)
		hidden.wantData(t, `{"node":null}`)
		hidden.wantError(t, "NOT_FOUND", `["node"]`, notThere(id))
	}
}

// TestReactionNodes: a reaction by its node ID, on each kind of thing, and
// the IDs that name none.
func TestReactionNodes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issue(number: 13) { id }
		pullRequest(number: 3) { id comments(first: 1) { nodes { id } } reviews(first: 1) { nodes { id } }
			reviewThreads(first: 1) { nodes { comments(first: 1) { nodes { id } } } } } } }`)
	repo := lookup(r.Data, "repository")
	for typ, id := range map[string]string{
		"Issue": str(lookup(repo, "issue", "id")), "PullRequest": str(lookup(repo, "pullRequest", "id")),
		"IssueComment":             str(lookup(repo, "pullRequest", "comments", "nodes", 0, "id")),
		"PullRequestReview":        str(lookup(repo, "pullRequest", "reviews", "nodes", 0, "id")),
		"PullRequestReviewComment": str(lookup(repo, "pullRequest", "reviewThreads", "nodes", 0, "comments", "nodes", 0, "id")),
	} {
		added := f.ask(world.Alice, fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: ROCKET}) { reaction { id databaseId } } }`, id))
		node := str(lookup(added.Data, "addReaction", "reaction", "id"))
		if node == "" {
			t.Fatalf("%s: %s", typ, added.Raw)
		}
		f.partNode(world.Erin, node).want(t, fmt.Sprintf(`{"node":{"__typename":"Reaction","id":%q,"databaseId":%v,"content":"ROCKET","user":{"login":"alice"},"reactable":{"__typename":%q,"id":%q}}}`,
			node, lookup(added.Data, "addReaction", "reaction", "databaseId"), typ, id))
		// The same reaction said to be on something else is none.
		n, err := ids.ParseReactionNode(node)
		if err != nil {
			t.Fatal(err)
		}
		wrong := ids.NodeReaction(ids.OnReview, 1, 1, n)
		f.partNode(world.Erin, wrong).wantError(t, "NOT_FOUND", `["node"]`, notThere(wrong))
		// Taken back, it is gone.
		f.ask(world.Alice, fmt.Sprintf(`mutation { removeReaction(input: {subjectId: %q, content: ROCKET}) { clientMutationId } }`, id))
		f.partNode(world.Erin, node).wantError(t, "NOT_FOUND", `["node"]`, notThere(node))
	}
	for _, bad := range []string{"REA_!!", "PURC_!!", "C_!!"} {
		f.partNode(world.Erin, bad).wantError(t, "NOT_FOUND", `["node"]`, strings.TrimSuffix(notThere(bad), "."))
	}
	for _, bad := range []string{"REA_kgAB", "PURC_kgAB", "C_kgAB"} {
		f.partNode(world.Erin, bad).wantError(t, "NOT_FOUND", `["node"]`, "Invalid global ID template")
	}
}

// TestPartNodesFollowTheTokensPermissions: an App's token reads a pull
// request's commit, and a reaction on a pull request, only with pull
// requests: read, as it does the pull request itself; a commit, as
// Repository.object gives it, without.
func TestPartNodesFollowTheTokensPermissions(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.makeAPIPrivate() // a public one asks for none of these (TestAppsReadPublicRepositories)
	_, in := f.readerApp()
	pull := f.id(`{ repository(owner: "acme", name: "api") { pullRequest(number: 1) { id } } }`, "repository", "pullRequest", "id")
	r := f.ask(world.Alice, fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: ROCKET}) { reaction { id } } }`, pull))
	reaction := str(lookup(r.Data, "addReaction", "reaction", "id"))
	listed := f.id(`{ repository(owner: "acme", name: "api") { pullRequest(number: 1) { commits(first: 1) { nodes { id } } } } }`, "repository", "pullRequest", "commits", "nodes", 0, "id")
	commit := f.id(`{ repository(owner: "acme", name: "api") { object(expression: "main") { id } } }`, "repository", "object", "id")
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "contents", Login: world.AppBot, Installation: in.ID, Permissions: map[string]string{"contents": "read", "metadata": "read"}}))
	for _, id := range []string{reaction, listed} {
		f.ask("token:contents", fmt.Sprintf(`{ node(id: %q) { id } }`, id)).wantError(t, "FORBIDDEN", `["node"]`, "Resource not accessible by integration")
		f.ask(world.AppBot, fmt.Sprintf(`{ node(id: %q) { id } }`, id)).want(t, fmt.Sprintf(`{"node":{"id":%q}}`, id))
	}
	f.ask("token:contents", fmt.Sprintf(`{ node(id: %q) { id } }`, commit)).want(t, fmt.Sprintf(`{"node":{"id":%q}}`, commit))
}
