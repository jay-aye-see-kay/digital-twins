package graphql

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Reviews and comments on a commit other than the head over GraphQL (card
// 134b; believed: no capture sends one). acme/api#11's one commit adds the
// /metrics line to routes.go as new line 8 (position 4), /healthz at line
// 9 (position 5); a second commit changes the /metrics line and adds a
// /debug line under it, so /healthz is line 10 at the head.

// pushOver11 pushes the second commit and answers the first, the old head.
func pushOver11(t *testing.T, f *fixture) string {
	t.Helper()
	head := func() string {
		r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { headRefOid } } }`)
		return str(obj(obj(obj(r.Data)["repository"])["pullRequest"])["headRefOid"])
	}
	first := head()
	r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { object(expression: "rework-routes:routes.go") { ... on Blob { text } } } }`)
	text := str(obj(obj(obj(r.Data)["repository"])["object"])["text"])
	const metrics = "\tmux.Handle(\"/metrics\", Metrics())\n"
	if !strings.Contains(text, metrics) {
		t.Fatalf("routes.go at #11's head: %s", r.Raw)
	}
	content, err := json.Marshal(strings.Replace(text, metrics, "\tmux.Handle(\"/metrics\", Metrics(prometheus.DefaultRegisterer))\n\tmux.Handle(\"/debug\", Debug())\n", 1))
	if err != nil {
		t.Fatal(err)
	}
	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"rework-routes","commits":[{"message":"Register metrics, serve /debug","files":[{"path":"routes.go","content":` + string(content) + `}]}]}}`)
	if head() == first {
		t.Fatal("the push didn't move #11's head")
	}
	return first
}

const commitFields = `line originalLine position originalPosition outdated commit { oid } originalCommit { oid }`

// TestReviewOnEarlierCommitGraphQL: addPullRequestReview's commitOID is the
// review's commit and the commit its threads are placed on;
// addPullRequestReviewComment's places its comment on its own commit.
// A line the later commit didn't change follows the code to the head; one
// it changed is outdated.
func TestReviewOnEarlierCommitGraphQL(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	first := pushOver11(t, f)
	pr11 := pullNodeID(t, f, "api", 11)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, commitOID: %q, threads: [{path: "routes.go", line: 9, body: "Follows"}]}) {
			pullRequestReview { id databaseId commit { oid } comments(first: 5) { nodes { %s } } } } }`, pr11, first, commitFields))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewStarted{Repo: "acme/api", Number: 11, Commit: first,
		Comments: []prdomain.InlineComment{{Path: "routes.go", Line: 9, Side: prdomain.Right, Body: "Follows"}}}})
	review := field(r, "addPullRequestReview", "pullRequestReview")
	nodes := arr(obj(review["comments"])["nodes"])
	if str(obj(review["commit"])["oid"]) != first || len(nodes) != 1 {
		t.Fatalf("the pending review: %s", r.Raw)
	}
	head := str(obj(obj(nodes[0])["commit"])["oid"])
	if c := obj(nodes[0]); num(c["line"]) != 10 || num(c["originalLine"]) != 9 || num(c["position"]) != 6 || num(c["originalPosition"]) != 5 ||
		c["outdated"] != false || head == first || str(obj(c["originalCommit"])["oid"]) != first {
		t.Errorf("the comment that follows: %s", r.Raw)
	}

	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewComment(input: {pullRequestReviewId: %q, commitOID: %q, path: "routes.go", position: 4, body: "Changed since"}) {
			comment { %s } } }`, str(review["id"]), first, commitFields))
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewCommentDrafted{Repo: "acme/api", Number: 11, Review: int64(num(review["databaseId"])), Commit: first,
		Comment: prdomain.InlineComment{Path: "routes.go", Line: 8, Side: prdomain.Right, Body: "Changed since"}}})
	c := field(r, "addPullRequestReviewComment", "comment")
	if c["line"] != nil || num(c["originalLine"]) != 8 || num(c["position"]) != 1 || num(c["originalPosition"]) != 4 ||
		c["outdated"] != true || str(obj(c["commit"])["oid"]) != first || str(obj(c["originalCommit"])["oid"]) != first {
		t.Errorf("the outdated comment: %s", r.Raw)
	}

	// A commit that isn't one of the pull request's is NOT_IMPLEMENTED.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Bob, fmt.Sprintf(`mutation { addPullRequestReviewComment(input: {pullRequestReviewId: %q, commitOID: "0123456789abcdef0123456789abcdef01234567", path: "routes.go", position: 4, body: "x"}) { clientMutationId } }`, str(review["id"])))
	})
	wantNotImplemented(t, r, "addPullRequestReviewComment")
}
