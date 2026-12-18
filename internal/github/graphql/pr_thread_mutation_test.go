package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestThreadMutationsGraphQL: resolveReviewThread and unresolveReviewThread
// on acme/api#7's seeded thread (dana's), by the pull request's author and
// by someone with write (card 125; resolve and unresolve captured by the
// author, pr-bumps 287 and 295), and what is refused appends nothing.
func TestThreadMutationsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	thread, root := danaThread(t, f)
	threadID, err := entityIDOf(root, ids.ReviewComment)
	if err != nil {
		t.Fatal(err)
	}
	var r reply
	resolve := func(who, mutation string) {
		r = f.ask(who, fmt.Sprintf(`mutation { %s(input: {threadId: %q, clientMutationId: "c"}) { clientMutationId thread { id isResolved resolvedBy { login } } } }`, mutation, thread))
	}

	// Dana wrote the thread but has only read, and isn't the author: refused.
	twintest.WantNothingAppended(t, f.tw, func() { resolve(world.Dana, "resolveReviewThread") })
	r.wantError(t, typeForbidden, `["resolveReviewThread"]`, "dana does not have the correct permissions to execute `ResolveReviewThread`")

	twintest.WantAppended(t, f.tw, func() { resolve(world.Alice, "resolveReviewThread") },
		twintest.Want{Actor: world.Alice, Payload: prdomain.ReviewThreadResolved{Repo: "acme/api", Number: 7, Thread: threadID}})
	r.want(t, fmt.Sprintf(`{"resolveReviewThread":{"clientMutationId":"c","thread":{"id":%q,"isResolved":true,"resolvedBy":{"login":"alice"}}}}`, thread))
	twintest.WantNothingAppended(t, f.tw, func() { resolve(world.Bob, "resolveReviewThread") })
	wantNotImplemented(t, r, "resolveReviewThread")

	twintest.WantAppended(t, f.tw, func() { resolve(world.Bob, "unresolveReviewThread") },
		twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewThreadUnresolved{Repo: "acme/api", Number: 7, Thread: threadID}})
	r.want(t, fmt.Sprintf(`{"unresolveReviewThread":{"clientMutationId":"c","thread":{"id":%q,"isResolved":false,"resolvedBy":null}}}`, thread))
	twintest.WantNothingAppended(t, f.tw, func() { resolve(world.Bob, "unresolveReviewThread") })
	wantNotImplemented(t, r, "unresolveReviewThread")

	for _, c := range []struct{ mutation, query string }{
		{"resolveReviewThread", fmt.Sprintf(`resolveReviewThread(input: {threadId: %q, resolutionReason: ADDRESSED}) { clientMutationId }`, thread)},
		{"resolveReviewThread", fmt.Sprintf(`resolveReviewThread(input: {threadId: %q}) { clientMutationId }`, root)},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Alice, "mutation { "+c.query+" }") })
		wantNotImplemented(t, r, c.mutation)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Alice, `mutation { unresolveReviewThread(input: {threadId: "nope"}) { clientMutationId } }`)
	})
	r.wantError(t, typeNotFound, `["unresolveReviewThread"]`, "Could not resolve to a node with the global id of 'nope'")
}

// TestReviewCommentMutationsGraphQL: updatePullRequestReviewComment and
// deletePullRequestReviewComment (card 125, believed): the author edits, a
// reply's author or someone with write deletes, and what is refused appends
// nothing.
func TestReviewCommentMutationsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	thread, root := danaThread(t, f)
	rootID, err := entityIDOf(root, ids.ReviewComment)
	if err != nil {
		t.Fatal(err)
	}
	var r reply
	edit := func(who, id, body string) {
		r = f.ask(who, fmt.Sprintf(`mutation { updatePullRequestReviewComment(input: {pullRequestReviewCommentId: %q, body: %q}) { pullRequestReviewComment { id body lastEditedAt editor { login } } } }`, id, body))
	}

	twintest.WantAppended(t, f.tw, func() { edit(world.Dana, root, "Use slog here.") },
		twintest.Want{Actor: world.Dana, Payload: prdomain.ReviewCommentEdited{Repo: "acme/api", Number: 7, Comment: rootID, Body: "Use slog here."}})
	c := field(r, "updatePullRequestReviewComment", "pullRequestReviewComment")
	if c["id"] != root || c["body"] != "Use slog here." || c["lastEditedAt"] == nil || str(obj(c["editor"])["login"]) != world.Dana {
		t.Errorf("the edited comment: %s", r.Raw)
	}
	// Bob has write but didn't write it: refused (believed, as issue comments).
	twintest.WantNothingAppended(t, f.tw, func() { edit(world.Bob, root, "Mine now.") })
	r.wantError(t, typeForbidden, `["updatePullRequestReviewComment"]`, "bob does not have the correct permissions to execute `UpdatePullRequestReviewComment`")
	for _, c := range []struct{ who, body string }{{world.Dana, " "}, {world.Owner, "An admin's edit."}} {
		twintest.WantNothingAppended(t, f.tw, func() { edit(c.who, root, c.body) })
		wantNotImplemented(t, r, "updatePullRequestReviewComment")
	}

	// Bob replies, published at once; the thread's first comment can't go
	// while it has the reply, and erin, with read, can't delete bob's.
	evs := twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: %q, body: "Agreed."}) { comment { id } } }`, thread))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{Repo: "acme/api", Number: 7, State: prdomain.Commented,
		Comments: []prdomain.InlineComment{{ReplyTo: rootID, Body: "Agreed."}}}})
	reply := str(field(r, "addPullRequestReviewThreadReply", "comment")["id"])
	del := func(who, id string) {
		r = f.ask(who, fmt.Sprintf(`mutation { deletePullRequestReviewComment(input: {id: %q}) { pullRequestReview { id state } pullRequestReviewComment { id body } } }`, id))
	}
	twintest.WantNothingAppended(t, f.tw, func() { del(world.Dana, root) })
	wantNotImplemented(t, r, "deletePullRequestReviewComment")
	twintest.WantNothingAppended(t, f.tw, func() { del(world.Erin, reply) })
	r.wantError(t, typeForbidden, `["deletePullRequestReviewComment"]`, "erin does not have the correct permissions to execute `DeletePullRequestReviewComment`")

	// Bob deletes his reply: its review had only it, so the payload's review
	// is as it was.
	replyID, err := entityIDOf(reply, ids.ReviewComment)
	if err != nil {
		t.Fatal(err)
	}
	twintest.WantAppended(t, f.tw, func() { del(world.Bob, reply) },
		twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewCommentDeleted{Repo: "acme/api", Number: 7, Comment: replyID}})
	r.want(t, fmt.Sprintf(`{"deletePullRequestReviewComment":{"pullRequestReview":{"id":%q,"state":"COMMENTED"},"pullRequestReviewComment":{"id":%q,"body":"Agreed."}}}`,
		ids.NodeInRepo(ids.PullRequestReview, repoIDOfNode(t, root), evs[0].Seq), reply))
	twintest.WantNothingAppended(t, f.tw, func() { del(world.Bob, reply) })
	r.wantError(t, typeNotFound, `["deletePullRequestReviewComment"]`, "Could not resolve to a node with the global id of '"+reply+"'.")
}

// repoIDOfNode is the repository a repository-scoped node ID names.
func repoIDOfNode(t *testing.T, id string) int64 {
	t.Helper()
	_, repoID, _, err := ids.ParseRepoNode(id)
	if err != nil {
		t.Fatal(err)
	}
	return repoID
}

// TestFileViewMutationsGraphQL: markFileAsViewed and unmarkFileAsViewed are
// the viewer's own state, read as viewerViewedState (card 125, believed),
// and the archive pair and disablePullRequestAutoMerge refuse every case.
func TestFileViewMutationsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr7 := pullNodeID(t, f, "api", 7)
	var r reply
	states := func(who string) string {
		r := f.ask(who, fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { files(first: 10) { nodes { path viewerViewedState } } } } }`, pr7))
		return jsonString(t, obj(obj(r.Data)["node"])["files"])
	}
	before := states(world.Dana)
	mark := func(who, mutation, path string) {
		r = f.ask(who, fmt.Sprintf(`mutation { %s(input: {pullRequestId: %q, path: %q}) { pullRequest { files(first: 10) { nodes { path viewerViewedState } } } } }`, mutation, pr7, path))
	}

	twintest.WantAppended(t, f.tw, func() { mark(world.Dana, "markFileAsViewed", "middleware.go") },
		twintest.Want{Actor: world.Dana, Payload: prdomain.PRFileViewed{Repo: "acme/api", Number: 7, Path: "middleware.go"}})
	if got := jsonString(t, obj(field(r, "markFileAsViewed", "pullRequest")["files"])); got == before || got != states(world.Dana) ||
		states(world.Alice) != before {
		t.Errorf("after dana's mark: %s (before %s; alice's %s)", got, before, states(world.Alice))
	}
	if after := states(world.Dana); !containsState(after, "middleware.go", "VIEWED") {
		t.Errorf("dana's files: %s", after)
	}
	twintest.WantNothingAppended(t, f.tw, func() { mark(world.Dana, "markFileAsViewed", "middleware.go") })
	wantNotImplemented(t, r, "markFileAsViewed")
	twintest.WantNothingAppended(t, f.tw, func() { mark(world.Dana, "markFileAsViewed", "nope.go") })
	wantNotImplemented(t, r, "markFileAsViewed")

	twintest.WantAppended(t, f.tw, func() { mark(world.Dana, "unmarkFileAsViewed", "middleware.go") },
		twintest.Want{Actor: world.Dana, Payload: prdomain.PRFileUnviewed{Repo: "acme/api", Number: 7, Path: "middleware.go"}})
	if got := states(world.Dana); got != before {
		t.Errorf("after dana's unmark: %s, want %s", got, before)
	}
	twintest.WantNothingAppended(t, f.tw, func() { mark(world.Dana, "unmarkFileAsViewed", "middleware.go") })
	wantNotImplemented(t, r, "unmarkFileAsViewed")

	// The archive pair: below triage FORBIDDEN (documented), else not
	// implemented; disablePullRequestAutoMerge never has an auto-merge.
	for _, m := range []string{"archivePullRequest", "unarchivePullRequest"} {
		q := fmt.Sprintf(`mutation { %s(input: {pullRequestId: %q}) { pullRequest { id } } }`, m, pr7)
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Dana, q) })
		r.wantError(t, typeForbidden, `["`+m+`"]`, "dana does not have the correct permissions to execute `"+lowerFirstUpper(m)+"`")
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Bob, q) })
		wantNotImplemented(t, r, m)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { disablePullRequestAutoMerge(input: {pullRequestId: %q}) { pullRequest { id } } }`, pr7))
	})
	wantNotImplemented(t, r, "disablePullRequestAutoMerge")
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Bob, `mutation { archivePullRequest(input: {pullRequestId: "nope"}) { pullRequest { id } } }`)
	})
	r.wantError(t, typeNotFound, `["archivePullRequest"]`, "Could not resolve to a node with the global id of 'nope'")
}

// containsState reports whether a files connection's JSON lists path in state.
func containsState(files, path, state string) bool {
	return strings.Contains(files, fmt.Sprintf(`{"path":%q,"viewerViewedState":%q}`, path, state))
}

// lowerFirstUpper is a mutation's field name as its type-style name
// (archivePullRequest: ArchivePullRequest).
func lowerFirstUpper(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
