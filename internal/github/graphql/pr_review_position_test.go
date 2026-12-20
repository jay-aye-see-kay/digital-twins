package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Comments by diff position and threads across the diff's sides over
// GraphQL (card 134; believed: no capture sends either). acme/api#11's
// routes.go diff is one hunk, @@ -5,6 +5,7 @@, adding new line 8 at
// position 4; positions 1 to 3 are lines 5 to 7.

const placeFields = `path line startLine position originalPosition diffHunk`

// TestReviewCommentsByPositionGraphQL: addPullRequestReview's deprecated
// comments, and addPullRequestReviewComment into a pending review, are
// placed at the line their position names, as REST's position is.
func TestReviewCommentsByPositionGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr11 := pullNodeID(t, f, "api", 11)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, comments: [{path: "routes.go", position: 4, body: "Added"}]}) {
			pullRequestReview { id databaseId state comments(first: 5) { nodes { %s } } } } }`, pr11, placeFields))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewStarted{Repo: "acme/api", Number: 11,
		Comments: []prdomain.InlineComment{{Path: "routes.go", Line: 8, Side: prdomain.Right, Body: "Added"}}}})
	review := field(r, "addPullRequestReview", "pullRequestReview")
	nodes := arr(obj(review["comments"])["nodes"])
	if review["state"] != "PENDING" || len(nodes) != 1 {
		t.Fatalf("the pending review: %s", r.Raw)
	}
	c := obj(nodes[0])
	if num(c["line"]) != 8 || c["startLine"] != nil || num(c["position"]) != 4 || num(c["originalPosition"]) != 4 ||
		!strings.HasPrefix(str(c["diffHunk"]), "@@ -5,6 +5,7 @@") || !strings.HasSuffix(str(c["diffHunk"]), "\n+\tmux.Handle(\"/metrics\", Metrics())") {
		t.Errorf("the comment by position: %s", r.Raw)
	}

	// addPullRequestReviewComment adds one to the pending review.
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewComment(input: {pullRequestReviewId: %q, path: "routes.go", position: 2, body: "Context"}) {
			comment { %s pullRequestReview { id } } commentEdge { node { position } } } }`, str(review["id"]), placeFields))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 11, Review: int64(num(review["databaseId"])),
		Comment: prdomain.InlineComment{Path: "routes.go", Line: 6, Side: prdomain.Right, Body: "Context"}}})
	c = field(r, "addPullRequestReviewComment", "comment")
	if num(c["line"]) != 6 || num(c["position"]) != 2 || str(obj(c["pullRequestReview"])["id"]) != str(review["id"]) ||
		num(obj(field(r, "addPullRequestReviewComment", "commentEdge")["node"])["position"]) != 2 {
		t.Errorf("the drafted comment: %s", r.Raw)
	}
	// A position past the diff, or a later hunk's header, names no line.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewComment(input: {pullRequestId: %q, path: "routes.go", position: 8, body: "x"}) { clientMutationId } }`, pr11))
	})
	wantNotImplemented(t, r, "addPullRequestReviewComment")
}

// TestReviewThreadAcrossSidesGraphQL: a thread may start on the old side
// and end on the new; startDiffSide reads the start's side. startSide
// defaults to RIGHT, as the schema says, so side LEFT with a startLine on
// the right is a range across the sides too, refused here as it runs
// backwards.
func TestReviewThreadAcrossSidesGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr11 := pullNodeID(t, f, "api", 11)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, event: COMMENT,
			threads: [{path: "routes.go", startLine: 6, startSide: LEFT, line: 8, side: RIGHT, body: "Both sides"}]}) {
			pullRequestReview { id } } }`, pr11))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{Repo: "acme/api", Number: 11, State: prdomain.Commented,
		Comments: []prdomain.InlineComment{{Path: "routes.go", StartLine: 6, StartSide: prdomain.Left, Line: 8, Side: prdomain.Right, Body: "Both sides"}}}})
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	r = f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { reviewThreads(first: 5) { nodes { startLine startDiffSide line diffSide } } } } }`)
	r.want(t, `{"repository":{"pullRequest":{"reviewThreads":{"nodes":[{"startLine":6,"startDiffSide":"LEFT","line":8,"diffSide":"RIGHT"}]}}}}`)

	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, event: COMMENT,
			threads: [{path: "routes.go", startLine: 8, line: 6, side: LEFT, body: "x"}]}) { clientMutationId } }`, pr11))
	})
	wantNotImplemented(t, r, "addPullRequestReview")
}
