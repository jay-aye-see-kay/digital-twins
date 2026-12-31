package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Issue comment mutations and fields (card 094), on the base world's
// acme/api: #14 is dana's open plain issue and #3 alice's pull request;
// owen is the owner (admin), alice and bob have write, dana read, erin isn't
// in acme.

const commentFields = `id databaseId fullDatabaseId body bodyText bodyHTML author { login } authorAssociation
	isMinimized minimizedReason isPinned pinnedAt pinnedBy { login } editor { login } createdViaEmail includesCreatedEdit
	viewerCanDelete viewerCanMinimize viewerCanUnminimize viewerCanPin viewerCanUnpin viewerCanReact viewerCanUpdate viewerCannotUpdateReasons
	issue { number } repository { nameWithOwner } pullRequest { number }`

func TestAddComment(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	issue := issueID(t, f, "api", 14)
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "Same here.", clientMutationId: "c"}) {
			clientMutationId commentEdge { cursor node { `+commentFields+` } } subject { ... on Issue { number comments { totalCount } } } } }`, issue))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.IssueCommentPosted{Repo: "acme/api", Number: 14, Body: "Same here."}})
	got := obj(obj(obj(r.Data)["addComment"])["commentEdge"])
	node := obj(got["node"])
	if got["cursor"] == "" || node["body"] != "Same here." || node["bodyText"] != "Same here." || node["bodyHTML"] != `<p dir="auto">Same here.</p>` ||
		node["isPinned"] != false || node["isMinimized"] != false || node["minimizedReason"] != nil || node["viewerCanUpdate"] != true ||
		node["viewerCanDelete"] != true || node["viewerCanMinimize"] != true || node["viewerCanUnminimize"] != false || node["viewerCanPin"] != true ||
		node["viewerCanUnpin"] != false || node["viewerCanReact"] != true || node["editor"] != nil || node["pullRequest"] != nil ||
		obj(node["issue"])["number"] != float64(14) || obj(node["repository"])["nameWithOwner"] != "acme/api" || node["createdViaEmail"] != false {
		t.Errorf("the new comment: %s", r.Raw)
	}
	if s := obj(obj(obj(r.Data)["addComment"])["subject"]); s["number"] != float64(14) || num(obj(s["comments"])["totalCount"]) < 1 {
		t.Errorf("the subject: %v", s)
	}

	// A pull request's conversation is the same mutation, and it names the
	// pull request, not an issue (not implemented).
	pr := str(obj(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { id } } }`).Data)["repository"])["pullRequest"])["id"])
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(world.Erin, fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "From outside."}) { commentEdge { node { authorAssociation pullRequest { number } } } subject { ... on PullRequest { number } } } }`, pr))
	}, twintest.Want{Actor: world.Erin, Payload: prdomain.IssueCommentPosted{Repo: "acme/api", Number: 3, Body: "From outside."}})
	r.want(t, `{"addComment":{"commentEdge":{"node":{"authorAssociation":"NONE","pullRequest":{"number":3}}},"subject":{"number":3}}}`)
	// A comment on a pull request has no Issue here.
	r = f.ask(world.Alice, fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "More."}) { commentEdge { node { issue { number } } } } }`, pr))
	if len(r.Errors) == 0 || !strings.Contains(r.Raw, "not implemented") {
		t.Errorf("a pull request comment's issue: %s", r.Raw)
	}
}

func TestAddCommentRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	issue := issueID(t, f, "api", 14)
	f.ask(world.Bob, fmt.Sprintf(`mutation { lockLockable(input: {lockableId: %q}) { clientMutationId } }`, issue)).want(t, `{"lockLockable":{"clientMutationId":null}}`)
	// Captured (issues-graphql 48): a locked conversation, null payload.
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask(world.Dana, fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "x"}) { clientMutationId } }`, issue)).
			wantError(t, "UNPROCESSABLE", `["addComment"]`, "Unable to create comment because issue is locked")
	})
	f.ask(world.Bob, fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "A collaborator."}) { clientMutationId } }`, issue)).want(t, `{"addComment":{"clientMutationId":null}}`)
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask(world.Bob, fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: ""}) { clientMutationId } }`, issue)).
			wantError(t, "UNPROCESSABLE", `["addComment"]`, "Body cannot be blank")
		f.ask(world.Bob, `mutation { addComment(input: {subjectId: "I_nope", body: "x"}) { clientMutationId } }`).
			wantError(t, typeNotFound, `["addComment"]`, "Could not resolve to a node with the global id of 'I_nope'")
	})
}

// commentID posts a comment and returns its node ID.
func commentID(t *testing.T, f *fixture, as, subject, body string) string {
	t.Helper()
	r := f.ask(as, fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: %q}) { commentEdge { node { id } } } }`, subject, body))
	return str(obj(obj(obj(obj(r.Data)["addComment"])["commentEdge"])["node"])["id"])
}

func TestIssueCommentUpdateDeleteMinimizePin(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	issue := issueID(t, f, "api", 14)
	id := commentID(t, f, world.Dana, issue, "First.")
	const q = `{ node(id: %q) { ... on IssueComment { body isMinimized minimizedReason isPinned pinnedBy { login } editor { login } includesCreatedEdit
		viewerCanUpdate viewerCanDelete viewerCanMinimize viewerCanUnminimize viewerCanPin viewerCanUnpin viewerCannotUpdateReasons } } }`

	// Edit: the author, or an admin; not a reader who didn't write it
	// (captured: charlie, issues-graphql 61).
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask(world.Erin, fmt.Sprintf(`mutation { updateIssueComment(input: {id: %q, body: "Nope."}) { clientMutationId } }`, id)).
			wantError(t, "FORBIDDEN", `["updateIssueComment"]`, "erin does not have the correct permissions to execute `UpdateIssueComment`")
	})
	twintest.WantWrites(t, f.tw, func() {
		f.ask(world.Dana, fmt.Sprintf(`mutation { updateIssueComment(input: {id: %q, body: "Edited."}) { issueComment { body editor { login } } } }`, id)).
			want(t, `{"updateIssueComment":{"issueComment":{"body":"Edited.","editor":{"login":"dana"}}}}`)
	}, twintest.Want{Actor: world.Dana, Payload: prdomain.IssueCommentEdited{Repo: "acme/api", Number: 14, Comment: commentDatabaseID(t, f, id), Body: "Edited."}})
	f.ask(world.Owner, fmt.Sprintf(`mutation { updateIssueComment(input: {id: %q, body: "An admin's edit."}) { issueComment { body editor { login } } } }`, id)).
		want(t, `{"updateIssueComment":{"issueComment":{"body":"An admin's edit.","editor":{"login":"owen"}}}}`)

	// Who can do what, as each viewer.
	f.ask(world.Dana, fmt.Sprintf(q, id)).want(t, `{"node":{"body":"An admin's edit.","isMinimized":false,"minimizedReason":null,"isPinned":false,"pinnedBy":null,"editor":{"login":"owen"},"includesCreatedEdit":true,
		"viewerCanUpdate":true,"viewerCanDelete":true,"viewerCanMinimize":true,"viewerCanUnminimize":false,"viewerCanPin":false,"viewerCanUnpin":false,"viewerCannotUpdateReasons":[]}}`)
	f.ask(world.Erin, fmt.Sprintf(q, id)).want(t, `{"node":{"body":"An admin's edit.","isMinimized":false,"minimizedReason":null,"isPinned":false,"pinnedBy":null,"editor":{"login":"owen"},"includesCreatedEdit":true,
		"viewerCanUpdate":false,"viewerCanDelete":false,"viewerCanMinimize":false,"viewerCanUnminimize":false,"viewerCanPin":false,"viewerCanUnpin":false,"viewerCannotUpdateReasons":["INSUFFICIENT_ACCESS"]}}`)
	if r := f.ask("", fmt.Sprintf(`{ node(id: %q) { ... on IssueComment { viewerCanUpdate viewerCannotUpdateReasons viewerCanReact } } }`, id)); r.Raw == "" {
		t.Error("anonymous")
	}

	// Pin: write only (captured: charlie refused, 67); the pin shows on the
	// comment and on its issue.
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask(world.Dana, fmt.Sprintf(`mutation { pinIssueComment(input: {issueCommentId: %q}) { clientMutationId } }`, id)).
			wantError(t, "FORBIDDEN", `["pinIssueComment"]`, "dana does not have the correct permissions to execute `PinIssueComment`")
	})
	f.ask(world.Bob, fmt.Sprintf(`mutation { pinIssueComment(input: {issueCommentId: %q}) { issueComment { id isPinned pinnedBy { login } viewerCanPin viewerCanUnpin } } }`, id)).
		want(t, fmt.Sprintf(`{"pinIssueComment":{"issueComment":{"id":%q,"isPinned":true,"pinnedBy":{"login":"bob"},"viewerCanPin":false,"viewerCanUnpin":true}}}`, id))
	twintest.WantNoWrite(t, f.tw, func() { // the pinned one again
		f.ask(world.Bob, fmt.Sprintf(`mutation { pinIssueComment(input: {issueCommentId: %q}) { issueComment { isPinned } } }`, id)).want(t, `{"pinIssueComment":{"issueComment":{"isPinned":true}}}`)
	})
	f.ask(world.Dana, `{ repository(owner: "acme", name: "api") { issue(number: 14) { pinnedIssueComment { pinnedBy { login } issueComment { body } issue { number } } } } }`).
		want(t, `{"repository":{"issue":{"pinnedIssueComment":{"pinnedBy":{"login":"bob"},"issueComment":{"body":"An admin's edit."},"issue":{"number":14}}}}}`)
	other := commentID(t, f, world.Dana, issue, "Second.")
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask(world.Bob, fmt.Sprintf(`mutation { pinIssueComment(input: {issueCommentId: %q}) { clientMutationId } }`, other)).
			wantError(t, "NOT_IMPLEMENTED", `["pinIssueComment"]`, "not implemented: Mutation.pinIssueComment on an issue that has another comment pinned")
	})
	f.ask(world.Bob, fmt.Sprintf(`mutation { unpinIssueComment(input: {issueCommentId: %q}) { issueComment { isPinned } } }`, id)).want(t, `{"unpinIssueComment":{"issueComment":{"isPinned":false}}}`)
	f.ask(world.Dana, `{ repository(owner: "acme", name: "api") { issue(number: 14) { pinnedIssueComment { pinnedAt } } } }`).want(t, `{"repository":{"issue":{"pinnedIssueComment":null}}}`)

	minimizeAndDelete(t, f, id)
}

// minimizeAndDelete is the rest of the test above, for the comment id.
func minimizeAndDelete(t *testing.T, f *fixture, id string) {
	t.Helper()
	// Minimize: the author or write; the reason is the classifier in
	// GitHub's spelling (the schema's: off-topic).
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask(world.Erin, fmt.Sprintf(`mutation { minimizeComment(input: {subjectId: %q, classifier: SPAM}) { clientMutationId } }`, id)).
			wantError(t, "FORBIDDEN", `["minimizeComment"]`, "erin does not have the correct permissions to execute `MinimizeComment`")
	})
	f.ask(world.Dana, fmt.Sprintf(`mutation { minimizeComment(input: {subjectId: %q, classifier: OFF_TOPIC}) { minimizedComment { isMinimized minimizedReason ... on IssueComment { viewerCanMinimize viewerCanUnminimize } } } }`, id)).
		want(t, `{"minimizeComment":{"minimizedComment":{"isMinimized":true,"minimizedReason":"off-topic","viewerCanMinimize":false,"viewerCanUnminimize":true}}}`)
	twintest.WantNoWrite(t, f.tw, func() { // already hidden
		f.ask(world.Dana, fmt.Sprintf(`mutation { minimizeComment(input: {subjectId: %q, classifier: SPAM}) { minimizedComment { minimizedReason } } }`, id)).
			want(t, `{"minimizeComment":{"minimizedComment":{"minimizedReason":"off-topic"}}}`)
	})
	f.ask(world.Bob, fmt.Sprintf(`mutation { unminimizeComment(input: {subjectId: %q}) { unminimizedComment { isMinimized minimizedReason } } }`, id)).
		want(t, `{"unminimizeComment":{"unminimizedComment":{"isMinimized":false,"minimizedReason":null}}}`)

	// Delete: the author or write; gone is NOT_FOUND (captured: 68 and 69).
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask(world.Erin, fmt.Sprintf(`mutation { deleteIssueComment(input: {id: %q}) { clientMutationId } }`, id)).
			wantError(t, "FORBIDDEN", `["deleteIssueComment"]`, "erin does not have the correct permissions to execute `DeleteIssueComment`")
	})
	f.ask(world.Bob, fmt.Sprintf(`mutation { deleteIssueComment(input: {id: %q}) { clientMutationId } }`, id)).want(t, `{"deleteIssueComment":{"clientMutationId":null}}`)
	f.ask(world.Bob, fmt.Sprintf(`mutation { deleteIssueComment(input: {id: %q}) { clientMutationId } }`, id)).
		wantError(t, typeNotFound, `["deleteIssueComment"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", id))
}

// commentDatabaseID is a comment's database ID, from its node ID.
func commentDatabaseID(t *testing.T, f *fixture, id string) int64 {
	t.Helper()
	r := f.ask(world.Owner, fmt.Sprintf(`{ node(id: %q) { ... on IssueComment { databaseId } } }`, id))
	return int64(num(obj(obj(r.Data)["node"])["databaseId"]))
}

// The comments of an issue and of a user, the edit history, and the fields
// only a plain-text body can render.
func TestIssueCommentReads(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	issue := issueID(t, f, "api", 14)
	first := commentID(t, f, world.Dana, issue, "A plain comment.")
	commentID(t, f, world.Bob, issue, "Some **bold** text, @dana.")
	f.ask(world.Dana, fmt.Sprintf(`mutation { updateIssueComment(input: {id: %q, body: "An edited comment."}) { clientMutationId } }`, first))
	f.ask(world.Dana, fmt.Sprintf(`mutation { updateIssueComment(input: {id: %q, body: "Edited twice."}) { clientMutationId } }`, first))

	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 14) { comments(first: 5, orderBy: {field: UPDATED_AT, direction: DESC}) { totalCount nodes { body } } } } }`).
		want(t, `{"repository":{"issue":{"comments":{"totalCount":2,"nodes":[{"body":"Edited twice."},{"body":"Some **bold** text, @dana."}]}}}}`)
	f.ask(world.Erin, fmt.Sprintf(`{ node(id: %q) { ... on IssueComment { userContentEdits(first: 5) { totalCount nodes { editor { login } editedAt createdAt updatedAt deletedAt deletedBy { login } } } } } }`, first)).
		want(t, `{"node":{"userContentEdits":{"totalCount":2,"nodes":[
			{"editor":{"login":"dana"},"editedAt":"2026-01-01T00:00:03Z","createdAt":"2026-01-01T00:00:03Z","updatedAt":"2026-01-01T00:00:03Z","deletedAt":null,"deletedBy":null},
			{"editor":{"login":"dana"},"editedAt":"2026-01-01T00:00:02Z","createdAt":"2026-01-01T00:00:02Z","updatedAt":"2026-01-01T00:00:02Z","deletedAt":null,"deletedBy":null}]}}}`)
	f.ask(world.Erin, fmt.Sprintf(`{ node(id: %q) { ... on IssueComment { userContentEdits(first: 1) { nodes { id } } } } }`, first)).
		wantError(t, "NOT_IMPLEMENTED", `["node","userContentEdits","nodes",0,"id"]`, "not implemented: UserContentEdit.id")

	// A body with Markdown, a mention or a link isn't rendered: not
	// implemented, not the raw text.
	md := f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 14) { comments(last: 1) { nodes { bodyHTML } } } } }`)
	if len(md.Errors) == 0 || !strings.Contains(md.Raw, "not implemented") {
		t.Errorf("a Markdown body's bodyHTML: %s", md.Raw)
	}

	f.ask(world.Erin, `{ user(login: "dana") { issueComments(first: 5, orderBy: {field: UPDATED_AT, direction: DESC}) { totalCount nodes { body repository { nameWithOwner } } } } }`).
		wantData(t, `{"user":{"issueComments":{"totalCount":2,"nodes":[{"body":"Edited twice.","repository":{"nameWithOwner":"acme/api"}},{"body":"Can we keep reading \u0060ADDR\u0060 too, for the old deployments?","repository":{"nameWithOwner":"acme/api"}}]}}}`)
	// A private repository's comments aren't the outsider's to see.
	opsIssue := issueID(t, f, "ops", 4)
	commentID(t, f, world.Alice, opsIssue, "Private.")
	f.ask(world.Erin, `{ user(login: "alice") { issueComments(first: 5) { nodes { body } } } }`).
		want(t, `{"user":{"issueComments":{"nodes":[]}}}`)
	f.ask(world.Alice, `{ user(login: "alice") { issueComments(first: 5) { nodes { body } } } }`).
		want(t, `{"user":{"issueComments":{"nodes":[{"body":"The rotation script in ops#3 will cover staging too."},{"body":"Private."}]}}}`)
}
