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

// reviewFields is what the review mutations' tests read of a review.
const reviewFields = `databaseId state body author { login } comments(first: 5) { totalCount nodes { body line path } }`

// field is the object at a mutation's payload's key.
func field(r reply, mutation, key string) map[string]any {
	return obj(obj(obj(r.Data)[mutation])[key])
}

// danaThread is acme/api#7's seeded review thread (dana's comment on
// middleware.go, the first): its node ID and its first comment's.
func danaThread(t *testing.T, f *fixture) (thread, comment string) {
	t.Helper()
	r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { reviewThreads(first: 5) { nodes { id comments(first: 1) { nodes { id } } } } } } }`)
	nodes := arr(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["reviewThreads"])["nodes"])
	if len(nodes) == 0 {
		t.Fatalf("acme/api#7's threads: %s", r.Raw)
	}
	n := obj(nodes[0])
	return str(n["id"]), str(obj(arr(obj(n["comments"])["nodes"])[0])["id"])
}

// TestReviewMutationsGraphQL: each review mutation appends the event REST's
// review write of the same kind appends, and answers its payload from the
// projection (believed: no capture sends one).
func TestReviewMutationsGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr7 := pullNodeID(t, f, "api", 7) // alice's; bob has write, dana read
	var r reply

	// Bob starts a pending review with a thread, then submits it.
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, body: "Drafting.", clientMutationId: "c",
			threads: [{path: "middleware.go", line: 14, body: "Use a structured logger."}]}) {
			clientMutationId pullRequestReview { id %s } reviewEdge { cursor node { id } } } }`, pr7, reviewFields))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewStarted{Repo: "acme/api", Number: 7, Body: "Drafting.",
		Comments: []prdomain.InlineComment{{Path: "middleware.go", Line: 14, Side: prdomain.Right, Body: "Use a structured logger."}}}})
	review := field(r, "addPullRequestReview", "pullRequestReview")
	edge := field(r, "addPullRequestReview", "reviewEdge")
	if review["state"] != "PENDING" || review["body"] != "Drafting." || fmt.Sprint(obj(review["comments"])["totalCount"]) != "1" ||
		str(obj(edge["node"])["id"]) != str(review["id"]) || str(edge["cursor"]) == "" || obj(obj(r.Data)["addPullRequestReview"])["clientMutationId"] != "c" {
		t.Fatalf("the pending review: %s", r.Raw)
	}
	id := str(review["id"])
	pendingID := int64(num(review["databaseId"]))

	pendingThreads(t, f, pr7, id, pendingID)

	// Submitted by the pull request's ID: the viewer's pending review, with
	// the comments added to it.
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { submitPullRequestReview(input: {pullRequestId: %q, event: COMMENT, body: "Some notes."}) { pullRequestReview { id state body comments(first: 5) { totalCount } } } }`, pr7))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{Repo: "acme/api", Number: 7, Review: pendingID, State: prdomain.Commented, Body: "Some notes."}})
	r.want(t, fmt.Sprintf(`{"submitPullRequestReview":{"pullRequestReview":{"id":%q,"state":"COMMENTED","body":"Some notes.","comments":{"totalCount":3}}}}`, id))

	// Bob edits it.
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { updatePullRequestReview(input: {pullRequestReviewId: %q, body: "Notes, edited."}) { pullRequestReview { body lastEditedAt } } }`, id))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewEdited{Repo: "acme/api", Number: 7, Review: pendingID, Body: "Notes, edited."}})
	if b := field(r, "updatePullRequestReview", "pullRequestReview"); b["body"] != "Notes, edited." || b["lastEditedAt"] == nil {
		t.Errorf("the edited review: %s", r.Raw)
	}

	// Bob approves at once; alice dismisses the approval.
	var approval string
	evs := twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, event: APPROVE, body: "LGTM"}) { pullRequestReview { id state } } }`, pr7))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{Repo: "acme/api", Number: 7, State: prdomain.Approved, Body: "LGTM", Comments: []prdomain.InlineComment{}}})
	approval = str(field(r, "addPullRequestReview", "pullRequestReview")["id"])
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { dismissPullRequestReview(input: {pullRequestReviewId: %q, message: "Stale."}) { pullRequestReview { state } } }`, approval))
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.ReviewDismissed{Repo: "acme/api", Number: 7, Review: evs[0].Seq, Message: "Stale."}})
	r.want(t, `{"dismissPullRequestReview":{"pullRequestReview":{"state":"DISMISSED"}}}`)

	reviewThreadMutations(t, f, pr7)
	reviewRefusalsGraphQL(t, f, pr7, id)
}

// pendingThreads: a thread and a reply added to bob's pending review id
// (card 122b), the thread found by the pull request, the reply by the
// review; both pending, seen by bob alone.
func pendingThreads(t *testing.T, f *fixture, pr7, id string, pendingID int64) {
	t.Helper()
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewThread(input: {pullRequestId: %q, path: "middleware.go", line: 11, body: "And here."}) {
			thread { path line comments(first: 1) { nodes { body publishedAt pullRequestReview { id state } } } } } }`, pr7))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 7, Review: pendingID,
		Comment: prdomain.InlineComment{Path: "middleware.go", Line: 11, Side: prdomain.Right, Body: "And here."}}})
	r.want(t, fmt.Sprintf(`{"addPullRequestReviewThread":{"thread":{"path":"middleware.go","line":11,"comments":{"nodes":[{"body":"And here.","publishedAt":null,"pullRequestReview":{"id":%q,"state":"PENDING"}}]}}}}`, id))

	thread, root := danaThread(t, f)
	rootID, err := entityIDOf(root, ids.ReviewComment)
	if err != nil {
		t.Fatal(err)
	}
	count := func(who string) int {
		r := f.ask(who, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewThread { comments(first: 1) { totalCount } } } }`, thread))
		return int(num(obj(obj(obj(r.Data)["node"])["comments"])["totalCount"]))
	}
	before := count(world.Alice)
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewThreadReply(input: {pullRequestReviewId: %q, pullRequestReviewThreadId: %q, body: "Pending reply."}) {
			comment { body publishedAt replyTo { id } pullRequestReview { id state } } } }`, id, thread))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 7, Review: pendingID,
		Comment: prdomain.InlineComment{ReplyTo: rootID, Body: "Pending reply."}}})
	r.want(t, fmt.Sprintf(`{"addPullRequestReviewThreadReply":{"comment":{"body":"Pending reply.","publishedAt":null,"replyTo":{"id":%q},"pullRequestReview":{"id":%q,"state":"PENDING"}}}}`, root, id))
	if a, b := count(world.Alice), count(world.Bob); a != before || b != before+1 {
		t.Errorf("dana's thread's comments: alice %d, bob %d; want %d and %d", a, b, before, before+1)
	}
}

// reviewThreadMutations: a thread that starts a pending review, a reply
// joining it (then deleted), and replies in a thread both ways.
func reviewThreadMutations(t *testing.T, f *fixture, pr7 string) {
	t.Helper()
	var r reply
	evs := twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewThread(input: {pullRequestId: %q, path: "middleware.go", line: 13, startLine: 11, body: "This block."}) {
			thread { id path line startLine isResolved comments(first: 2) { nodes { body pullRequestReview { id state } } } } } }`, pr7))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewStarted{Repo: "acme/api", Number: 7,
		Comments: []prdomain.InlineComment{{Path: "middleware.go", Line: 13, StartLine: 11, Side: prdomain.Right, Body: "This block."}}}})
	th := field(r, "addPullRequestReviewThread", "thread")
	cs := arr(obj(th["comments"])["nodes"])
	if th["path"] != "middleware.go" || fmt.Sprint(th["line"]) != "13" || fmt.Sprint(th["startLine"]) != "11" || len(cs) != 1 ||
		str(obj(obj(cs[0])["pullRequestReview"])["state"]) != "PENDING" {
		t.Fatalf("the new thread: %s", r.Raw)
	}
	pending := str(obj(obj(cs[0])["pullRequestReview"])["id"])

	// The deprecated mutation's reply, while bob has a pending review, joins
	// it (card 122b, believed).
	thread, root := danaThread(t, f)
	rootID, err := entityIDOf(root, ids.ReviewComment)
	if err != nil {
		t.Fatal(err)
	}
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewComment(input: {inReplyTo: %q, body: "Drafted."}) {
			comment { id pullRequestReview { id } } commentEdge { node { id } } } }`, root))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 7, Review: evs[0].Seq,
		Comment: prdomain.InlineComment{ReplyTo: rootID, Body: "Drafted."}}})
	if c, e := field(r, "addPullRequestReviewComment", "comment"), field(r, "addPullRequestReviewComment", "commentEdge"); str(obj(c["pullRequestReview"])["id"]) != pending ||
		str(obj(e["node"])["id"]) != str(c["id"]) {
		t.Errorf("the drafted deprecated reply: %s", r.Raw)
	}
	pendingRefusals(t, f, pending, str(th["id"]))

	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { deletePullRequestReview(input: {pullRequestReviewId: %q}) { pullRequestReview { id state } } }`, pending))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewDeleted{Repo: "acme/api", Number: 7, Review: evs[0].Seq}})
	r.want(t, fmt.Sprintf(`{"deletePullRequestReview":{"pullRequestReview":{"id":%q,"state":"PENDING"}}}`, pending))
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: %q, body: "Sampling is planned."}) {
			comment { body path replyTo { id } pullRequestReview { state } } } }`, thread))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{Repo: "acme/api", Number: 7, State: prdomain.Commented,
		Comments: []prdomain.InlineComment{{ReplyTo: rootID, Body: "Sampling is planned."}}}})
	r.want(t, fmt.Sprintf(`{"addPullRequestReviewThreadReply":{"comment":{"body":"Sampling is planned.","path":"middleware.go","replyTo":{"id":%q},"pullRequestReview":{"state":"COMMENTED"}}}}`, root))

	// The deprecated mutation, as a reply.
	twintest.Appended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { addPullRequestReviewComment(input: {inReplyTo: %q, body: "Agreed."}) {
			comment { id body replyTo { id } } commentEdge { cursor node { id } } } }`, root))
	})
	c := field(r, "addPullRequestReviewComment", "comment")
	e := field(r, "addPullRequestReviewComment", "commentEdge")
	if c["body"] != "Agreed." || str(obj(c["replyTo"])["id"]) != root || str(obj(e["node"])["id"]) != str(c["id"]) || str(e["cursor"]) == "" {
		t.Errorf("the deprecated reply: %s", r.Raw)
	}
	// A reply to a reply isn't supported.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { addPullRequestReviewComment(input: {inReplyTo: %q, body: "Again."}) { comment { id } } }`, str(c["id"])))
	})
	wantNotImplemented(t, r, "addPullRequestReviewComment")
}

// pendingRefusals: what the twin refuses of a thread or reply added to bob's
// pending review appends nothing: someone else naming it (NOT_FOUND), a
// pull request other than the review's, and a reply in bob's own pending
// thread.
func pendingRefusals(t *testing.T, f *fixture, pending, ownThread string) {
	t.Helper()
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { addPullRequestReviewThread(input: {pullRequestReviewId: %q, path: "middleware.go", line: 11, body: "x"}) { clientMutationId } }`, pending))
	})
	r.wantError(t, typeNotFound, `["addPullRequestReviewThread"]`, "Could not resolve to a node with the global id of '"+pending+"'.")
	for _, c := range []struct{ mutation, query string }{
		{"addPullRequestReviewThread", fmt.Sprintf(`addPullRequestReviewThread(input: {pullRequestReviewId: %q, pullRequestId: %q, path: "middleware.go", line: 11, body: "x"}) { clientMutationId }`,
			pending, pullNodeID(t, f, "api", 3))},
		{"addPullRequestReviewThreadReply", fmt.Sprintf(`addPullRequestReviewThreadReply(input: {pullRequestReviewThreadId: %q, body: "x"}) { clientMutationId }`, ownThread)},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(world.Bob, "mutation { "+c.query+" }") })
		wantNotImplemented(t, r, c.mutation)
	}
}

// reviewRefusalsGraphQL: what the twin refuses appends nothing.
func reviewRefusalsGraphQL(t *testing.T, f *fixture, pr7, submitted string) {
	t.Helper()
	var r reply
	// The author's verdicts on her own pull request (believed wording).
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, event: APPROVE}) { pullRequestReview { id } } }`, pr7))
	})
	r.wantError(t, typeUnprocessable, `["addPullRequestReview"]`, msgOwnApproval)
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, event: REQUEST_CHANGES, body: "Hm."}) { pullRequestReview { id } } }`, pr7))
	})
	r.wantError(t, typeUnprocessable, `["addPullRequestReview"]`, msgOwnChanges)
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Bob, `mutation { deletePullRequestReview(input: {pullRequestReviewId: "nope"}) { pullRequestReview { id } } }`)
	})
	r.wantError(t, typeNotFound, `["deletePullRequestReview"]`, "Could not resolve to a node with the global id of 'nope'")

	thread, root := danaThread(t, f)
	for _, c := range []struct{ who, mutation, query string }{
		{world.Bob, "addPullRequestReview", fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q, event: DISMISS}) { clientMutationId }`, pr7)},
		{world.Bob, "addPullRequestReview", fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q, event: REQUEST_CHANGES}) { clientMutationId }`, pr7)},
		{world.Bob, "addPullRequestReview", fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q, commitOID: "0000000000000000000000000000000000000000"}) { clientMutationId }`, pr7)},
		{world.Bob, "addPullRequestReview", fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q, comments: [{path: "middleware.go", position: 17, body: "x"}]}) { clientMutationId }`, pr7)},
		{world.Bob, "addPullRequestReview", fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q, comments: [{path: "middleware.go", position: 1, body: "x"}], threads: [{path: "middleware.go", line: 2, body: "y"}]}) { clientMutationId }`, pr7)},
		{world.Bob, "addPullRequestReview", fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q, threads: [{path: "middleware.go", line: 13, startLine: 11, side: LEFT, body: "x"}]}) { clientMutationId }`, pr7)},
		{world.Bob, "addPullRequestReview", fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q, threads: [{path: "middleware.go", body: "x"}]}) { clientMutationId }`, pr7)},
		{world.Bob, "submitPullRequestReview", fmt.Sprintf(`submitPullRequestReview(input: {pullRequestId: %q, event: COMMENT}) { clientMutationId }`, pr7)},
		{world.Bob, "submitPullRequestReview", fmt.Sprintf(`submitPullRequestReview(input: {pullRequestReviewId: %q, event: COMMENT}) { clientMutationId }`, submitted)},
		{world.Bob, "submitPullRequestReview", `submitPullRequestReview(input: {event: COMMENT}) { clientMutationId }`},
		{world.Bob, "deletePullRequestReview", fmt.Sprintf(`deletePullRequestReview(input: {pullRequestReviewId: %q}) { clientMutationId }`, submitted)},
		{world.Alice, "updatePullRequestReview", fmt.Sprintf(`updatePullRequestReview(input: {pullRequestReviewId: %q, body: "Mine now."}) { clientMutationId }`, submitted)},
		{world.Bob, "updatePullRequestReview", fmt.Sprintf(`updatePullRequestReview(input: {pullRequestReviewId: %q, body: " "}) { clientMutationId }`, submitted)},
		{world.Alice, "dismissPullRequestReview", fmt.Sprintf(`dismissPullRequestReview(input: {pullRequestReviewId: %q, message: "No."}) { clientMutationId }`, submitted)},
		{world.Bob, "addPullRequestReviewThread", fmt.Sprintf(`addPullRequestReviewThread(input: {pullRequestReviewId: %q, path: "middleware.go", line: 4, body: "x"}) { clientMutationId }`, submitted)},
		{world.Bob, "addPullRequestReviewThreadReply", fmt.Sprintf(`addPullRequestReviewThreadReply(input: {pullRequestReviewId: %q, pullRequestReviewThreadId: %q, body: "x"}) { clientMutationId }`, submitted, thread)},
		{world.Bob, "addPullRequestReviewComment", fmt.Sprintf(`addPullRequestReviewComment(input: {pullRequestReviewId: %q, inReplyTo: %q, body: "x"}) { clientMutationId }`, submitted, root)},
		{world.Bob, "addPullRequestReviewComment", fmt.Sprintf(`addPullRequestReviewComment(input: {pullRequestId: %q, path: "middleware.go", position: 1, body: "x"}) { clientMutationId }`, pr7)},
		{world.Bob, "addPullRequestReview", fmt.Sprintf(`addPullRequestReview(input: {pullRequestId: %q}) { clientMutationId }`, issueID(t, f, "api", 14))},
	} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(c.who, "mutation { "+c.query+" }") })
		wantNotImplemented(t, r, c.mutation)
	}
}

// wantNotImplemented fails unless r is one NOT_IMPLEMENTED at mutation.
func wantNotImplemented(t *testing.T, r reply, mutation string) {
	t.Helper()
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented || jsonString(t, r.Errors[0]["path"]) != `["`+mutation+`"]` ||
		!strings.HasPrefix(str(r.Errors[0]["message"]), "not implemented: Mutation."+mutation) {
		t.Errorf("want NOT_IMPLEMENTED at %s: %s", mutation, r.Raw)
	}
}
