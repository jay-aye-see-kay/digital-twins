package agreement

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// TestPullUpdateReadsBackAcrossAPIs (milestone 4, pulls/update): a pull
// request retitled, edited, closed and reopened through REST's pull request
// PATCH reads back the same through both APIs, as the pull request and its
// issue facet compare it for every kind of viewer, and GraphQL's own view of
// it shows each change (title, body, state, closed, closedAt, updatedAt).
func TestPullUpdateReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	const pull = "/repos/acme/api/pulls/3"
	const q = `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { title body state closed closedAt updatedAt } } }`
	graphql := func(step string) map[string]any {
		t.Helper()
		g := w.cl.graphql(w.alice, q)
		if len(g.errors) > 0 {
			t.Fatalf("%s: %s", step, g.raw)
		}
		return obj(obj(g.data["repository"])["pullRequest"])
	}
	check := func(step string, rest map[string]any, state string, closed bool) {
		t.Helper()
		pr := graphql(step)
		if pr["title"] != rest["title"] || pr["body"] != rest["body"] || pr["state"] != state || pr["closed"] != closed {
			t.Errorf("%s: GraphQL %v, REST title %v body %v state %v", step, pr, rest["title"], rest["body"], rest["state"])
		}
		if pr["updatedAt"] != rest["updated_at"] || pr["closedAt"] != rest["closed_at"] {
			t.Errorf("%s: GraphQL updatedAt %v closedAt %v, REST %v %v", step, pr["updatedAt"], pr["closedAt"], rest["updated_at"], rest["closed_at"])
		}
	}

	r := w.send("retitle and edit", http.MethodPatch, pull, `{"title":"Rework config loading","body":"Loads it once, at start."}`, http.StatusOK)
	check("retitle and edit", r, "OPEN", false)
	w.agree()
	r = w.send("close", http.MethodPatch, pull, `{"state":"closed"}`, http.StatusOK)
	check("close", r, "CLOSED", true)
	w.want("close", "/repos/acme/api/issues/3", map[string]any{"state": "closed", "title": "Rework config loading"})
	w.agree()
	r = w.send("reopen", http.MethodPatch, pull, `{"state":"open"}`, http.StatusOK)
	check("reopen", r, "OPEN", false)
	w.agree()
}

// TestPullDraftWritesReadBackAcrossAPIs checks each GraphQL transition
// against REST and the agreement suite's pull request and issue reads.
func TestPullDraftWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	g := w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { id } } }`)
	if len(g.errors) > 0 {
		t.Fatalf("pull ID: %s", g.raw)
	}
	id := str(obj(obj(g.data["repository"])["pullRequest"])["id"])
	for _, step := range []struct {
		field string
		draft bool
	}{
		{"convertPullRequestToDraft", true},
		{"markPullRequestReadyForReview", false},
	} {
		q := fmt.Sprintf(`mutation { %s(input: {pullRequestId: %q}) { pullRequest { isDraft updatedAt } } }`, step.field, id)
		g := w.cl.graphql(w.alice, q)
		if len(g.errors) > 0 {
			t.Fatalf("%s: %s", step.field, g.raw)
		}
		pr := obj(obj(g.data[step.field])["pullRequest"])
		rest := w.send(step.field, http.MethodGet, "/repos/acme/api/pulls/3", "", http.StatusOK)
		if pr["isDraft"] != step.draft || rest["draft"] != step.draft || pr["updatedAt"] != rest["updated_at"] {
			t.Errorf("%s: GraphQL %v, REST draft %v updated_at %v", step.field, pr, rest["draft"], rest["updated_at"])
		}
		w.agree()
	}
}

// TestReviewRequestsReadBackAcrossAPIs checks user review requests after
// both REST writes with the same comparison used for seeded pull requests.
func TestReviewRequestsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	const path = "/repos/acme/api/pulls/7/requested_reviewers"
	check := func() {
		t.Helper()
		entityAgrees(t, w.en, entityNamed(t, "pull request review requests"), "acme/api#7", "owen", "alice", "dana", "erin", "")
	}
	w.send("request review", http.MethodPost, path, `{"reviewers":["bob"]}`, http.StatusCreated)
	check()
	w.send("remove review request", http.MethodDelete, path, `{"reviewers":["bob"]}`, http.StatusOK)
	check()
	// pulls/rerequest-reviewers (card 127): dana reviewed #7, so she can be
	// asked again.
	w.send("rerequest review", http.MethodPost, path+"/rerequest", `{"reviewers":["dana"]}`, http.StatusCreated)
	check()
}

// TestPullCreateReadsBackAcrossAPIs (milestone 4, pulls/create): a pull
// request alice opens over REST, from a branch she makes and commits to
// through the API, reads back the same through both APIs: the pull request,
// its issue facet, its files and the repository's pull requests compare it
// for every kind of viewer, and GraphQL's own view of it has the 201's
// number, title, body, draft, branches, head commit, author and times.
func TestPullCreateReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	main := obj(w.send("main", http.MethodGet, "/repos/acme/api/git/ref/heads/main", "", http.StatusOK)["object"])
	w.send("branch", http.MethodPost, "/repos/acme/api/git/refs", `{"ref":"refs/heads/agreement-open","sha":"`+fmt.Sprint(main["sha"])+`"}`, http.StatusCreated)
	w.send("commit", http.MethodPut, "/repos/acme/api/contents/agreement.txt", `{"message":"Add agreement.txt","content":"YWdyZWVtZW50Cg==","branch":"agreement-open"}`, http.StatusCreated)
	r := w.send("open", http.MethodPost, "/repos/acme/api/pulls", `{"title":"Agree on opening","head":"agreement-open","base":"main","body":"Opened over REST.","draft":true}`, http.StatusCreated)
	n := fmt.Sprint(r["number"])
	q := `{ repository(owner: "acme", name: "api") { pullRequest(number: ` + n + `) { number title body isDraft state baseRefName headRefName headRefOid author { login } createdAt updatedAt } } }`
	g := w.cl.graphql(w.alice, q)
	if len(g.errors) > 0 {
		t.Fatalf("GraphQL: %s", g.raw)
	}
	pr := obj(obj(g.data["repository"])["pullRequest"])
	head, base := obj(r["head"]), obj(r["base"])
	if fmt.Sprint(pr["number"]) != n || pr["title"] != r["title"] || pr["body"] != r["body"] || pr["isDraft"] != true || pr["state"] != "OPEN" {
		t.Errorf("GraphQL %v, REST %v %v %v", pr, r["number"], r["title"], r["body"])
	}
	if pr["baseRefName"] != base["ref"] || pr["headRefName"] != head["ref"] || pr["headRefOid"] != head["sha"] || obj(pr["author"])["login"] != "alice" {
		t.Errorf("GraphQL's branches %v %v %v, REST %v %v %v", pr["baseRefName"], pr["headRefName"], pr["headRefOid"], base["ref"], head["ref"], head["sha"])
	}
	if pr["createdAt"] != r["created_at"] || pr["updatedAt"] != r["updated_at"] {
		t.Errorf("GraphQL's times %v %v, REST %v %v", pr["createdAt"], pr["updatedAt"], r["created_at"], r["updated_at"])
	}
	who := []string{"owen", "alice", "dana", "erin", ""}
	subject := "acme/api#" + n
	entityAgrees(t, w.en, entityNamed(t, "pull request"), subject, who...)
	entityAgrees(t, w.en, entityNamed(t, "pull request as an issue"), subject, who...)
	entityAgrees(t, w.en, entityNamed(t, "pull request files"), subject, who...)
	entityAgrees(t, w.en, entityNamed(t, "repository pull requests"), "acme/api", who...)
}

// TestReviewCreateReadsBackAcrossAPIs (milestone 4, pulls/create-review):
// a review alice submits on acme/api#7 with an inline comment and a range
// reads back the same through both APIs for every kind of viewer: the
// reviews, each by ID, the comments of each review, the pull request's
// review comments and the pull request. A pending review isn't compared:
// the suite declares no difference for one yet (REST leaves out
// submitted_at where GraphQL has null, and lists no pending comment).
func TestReviewCreateReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	who := []string{"owen", "alice", "dana", "erin", ""}
	check := func(subject string) {
		t.Helper()
		for _, e := range []string{"pull request reviews", "pull request reviews by ID", "comments of each review", "pull request review comments", "pull request"} {
			entityAgrees(t, w.en, entityNamed(t, e), subject, who...)
		}
	}
	r := w.send("comment review", http.MethodPost, "/repos/acme/api/pulls/7/reviews", `{"body":"A review.","event":"COMMENT","comments":[`+
		`{"path":"middleware.go","line":14,"body":"On the log line."},{"path":"middleware.go","start_line":11,"line":13,"side":"RIGHT","body":"A range."}]}`, http.StatusOK)
	if r["state"] != "COMMENTED" {
		t.Fatalf("the review: %v", r)
	}
	check("acme/api#7")
}

// TestReviewSubmitReadsBackAcrossAPIs (milestone 4, pulls/submit-review):
// alice starts a pending review on acme/api#7 with an inline comment and
// submits it. While it is pending, every viewer but its author reads the
// same through both APIs (neither shows it; the author's view isn't
// compared, as no difference is declared for a pending review). Once
// submitted, the review, each by ID, its comments, the pull request's
// review comments and the pull request read back the same for every kind
// of viewer.
func TestReviewSubmitReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	pending := w.pendingOn7()
	r := w.send("submit", http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/7/reviews/%v/events", pending["id"]), `{"event":"COMMENT","body":"Submitted."}`, http.StatusOK)
	if r["state"] != "COMMENTED" || r["id"] != pending["id"] {
		t.Fatalf("the submitted review: %v", r)
	}
	reviewsAgree(t, w, "owen", "alice", "dana", "erin", "")
}

// reviewsAgree compares acme/api#7's reviews, each by ID, their comments,
// the pull request's review comments and the pull request as each of who.
func reviewsAgree(t *testing.T, w *issueWriter, who ...string) {
	t.Helper()
	const subject = "acme/api#7"
	for _, e := range []string{"pull request reviews", "pull request reviews by ID", "comments of each review", "pull request review comments", "pull request"} {
		entityAgrees(t, w.en, entityNamed(t, e), subject, who...)
	}
}

// pendingOn7 has alice start a pending review on acme/api#7 with an inline
// comment, checks that every viewer but its author reads the same through
// both APIs (neither shows it; the author's view isn't compared, as no
// difference is declared for a pending review), and returns it.
func (w *issueWriter) pendingOn7() map[string]any {
	w.t.Helper()
	pending := w.send("pending review", http.MethodPost, "/repos/acme/api/pulls/7/reviews", `{"body":"Drafting.","comments":[`+
		`{"path":"middleware.go","line":14,"body":"On the log line."}]}`, http.StatusOK)
	if pending["state"] != "PENDING" {
		w.t.Fatalf("the pending review: %v", pending)
	}
	reviewsAgree(w.t, w, "owen", "dana", "erin", "")
	return pending
}

// TestReviewDismissReadsBackAcrossAPIs (milestone 4, pulls/dismiss-review):
// bob approves acme/api#7 with an inline comment and alice dismisses the
// approval. Before and after, the reviews, each by ID, their comments, the
// pull request's review comments and the pull request (whose reviewDecision
// and REST state follow the dismissal) read back the same through both
// APIs for every kind of viewer.
func TestReviewDismissReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	who := []string{"owen", "alice", "bob", "dana", "erin", ""}
	check := func(subject string) {
		t.Helper()
		for _, e := range []string{"pull request reviews", "pull request reviews by ID", "comments of each review", "pull request review comments", "pull request"} {
			entityAgrees(t, w.en, entityNamed(t, e), subject, who...)
		}
	}
	r := w.cl.send(http.MethodPost, "/repos/acme/api/pulls/7/reviews", viewerNamed("bob").Token, "",
		`{"body":"Ship it.","event":"APPROVE","comments":[{"path":"middleware.go","line":14,"body":"Nice log line."}]}`)
	approval := obj(r.body)
	if r.status != http.StatusOK || approval["state"] != "APPROVED" {
		t.Fatalf("bob's approval: %d %s", r.status, r.raw)
	}
	check("acme/api#7")
	d := w.send("dismiss", http.MethodPut, fmt.Sprintf("/repos/acme/api/pulls/7/reviews/%v/dismissals", approval["id"]), `{"message":"Before the logging change.","event":"DISMISS"}`, http.StatusOK)
	if d["state"] != "DISMISSED" || d["id"] != approval["id"] {
		t.Fatalf("the dismissed review: %v", d)
	}
	check("acme/api#7")
}

// TestReviewDeleteReadsBackAcrossAPIs (milestone 4,
// pulls/delete-pending-review): alice starts a pending review on acme/api#7
// with an inline comment and deletes it. While it is pending, every viewer
// but its author reads the same through both APIs (neither shows it); once
// deleted, every kind of viewer, its author too, reads the reviews, each by
// ID, their comments, the pull request's review comments and the pull
// request the same through both.
func TestReviewDeleteReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	pending := w.pendingOn7()
	r := w.send("delete", http.MethodDelete, fmt.Sprintf("/repos/acme/api/pulls/7/reviews/%v", pending["id"]), "", http.StatusOK)
	if r["state"] != "PENDING" || r["id"] != pending["id"] {
		t.Fatalf("the deleted review: %v", r)
	}
	reviewsAgree(t, w, "owen", "alice", "dana", "erin", "")
}

// reviewCommentsAgree compares acme/api#7's reviews, each by ID, their
// comments, the pull request's review comments, each by ID, the
// repository's review comments and the pull request as every kind of
// viewer.
func reviewCommentsAgree(t *testing.T, w *issueWriter) {
	t.Helper()
	const subject = "acme/api#7"
	who := []string{"owen", "alice", "dana", "erin", ""}
	reviewsAgree(t, w, who...)
	entityAgrees(t, w.en, entityNamed(t, "review comments by ID"), subject, who...)
	entityAgrees(t, w.en, entityNamed(t, "repository review comments"), "acme/api", who...)
}

// head7 is acme/api#7's head SHA over REST.
func (w *issueWriter) head7() string {
	w.t.Helper()
	return str(obj(w.send("head", http.MethodGet, "/repos/acme/api/pulls/7", "", http.StatusOK)["head"])["sha"])
}

// TestReviewCommentCreateReadsBackAcrossAPIs (milestone 4,
// pulls/create-review-comment): alice comments on a range and on a line of
// acme/api#7's middleware.go, each a comment on its own, and dana replies
// to the range through in_reply_to. Every kind of viewer reads the reviews
// each makes, each by ID, their comments, the pull request's review
// comments, each by ID, the repository's and the pull request the same
// through both APIs; so do a comment by diff position and a range across
// the sides (card 134). A file-level comment isn't compared: its REST line and
// original_line are 1 where GraphQL's are null (captured: review-extras 038
// and 044), a difference the suite doesn't declare yet.
func TestReviewCommentCreateReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	head := w.head7()
	r := w.send("range", http.MethodPost, "/repos/acme/api/pulls/7/comments", `{"commit_id":"`+head+`","path":"middleware.go","start_line":11,"start_side":"RIGHT","line":13,"side":"RIGHT","body":"A range."}`, http.StatusCreated)
	if r["subject_type"] != "line" || r["pull_request_review_id"] == nil {
		t.Fatalf("the range: %v", r)
	}
	if l := w.send("line", http.MethodPost, "/repos/acme/api/pulls/7/comments", `{"commit_id":"`+head+`","path":"middleware.go","line":4,"body":"One line."}`, http.StatusCreated); l["start_line"] != nil {
		t.Fatalf("the one-line comment: %v", l)
	}
	reply := w.cl.send(http.MethodPost, "/repos/acme/api/pulls/7/comments", viewerNamed("dana").Token, "", fmt.Sprintf(`{"commit_id":"%s","path":"middleware.go","in_reply_to":%v,"body":"Agreed."}`, head, r["id"]))
	if reply.status != http.StatusCreated || obj(reply.body)["in_reply_to_id"] != r["id"] {
		t.Fatalf("dana's reply: %d %s", reply.status, reply.raw)
	}
	// Card 134: a comment by diff position on #7 (middleware.go is an added
	// file, so position 6 is line 6), and a range across the sides on #11
	// (routes.go's old line 6 to its added line 8), read back through the
	// repository's review comments.
	if p := w.send("by position", http.MethodPost, "/repos/acme/api/pulls/7/comments", `{"commit_id":"`+head+`","path":"middleware.go","position":6,"body":"By position."}`, http.StatusCreated); fmt.Sprintf("%v %v", p["line"], p["position"]) != "6 6" {
		t.Fatalf("the comment by position: %v", p)
	}
	head11 := str(obj(w.send("head of #11", http.MethodGet, "/repos/acme/api/pulls/11", "", http.StatusOK)["head"])["sha"])
	if a := w.send("across the sides", http.MethodPost, "/repos/acme/api/pulls/11/comments", `{"commit_id":"`+head11+`","path":"routes.go","start_line":6,"start_side":"LEFT","line":8,"side":"RIGHT","body":"Across."}`, http.StatusCreated); a["start_side"] != "LEFT" {
		t.Fatalf("the range across the sides: %v", a)
	}
	reviewCommentsAgree(t, w)
}

// TestReviewCommentsOnAnEarlierCommitReadBackAcrossAPIs (milestone 4, card
// 134b): alice pushes over acme/api#11's routes.go through the contents
// API, changing the metrics line, then comments with commit_id the earlier
// head: on a line the push didn't change (it follows to the head) and on
// the metrics line (outdated). Every kind of viewer reads the repository's
// review comments, each by ID, the same through both APIs.
func TestReviewCommentsOnAnEarlierCommitReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	head11 := func() string {
		return str(obj(w.send("head of #11", http.MethodGet, "/repos/acme/api/pulls/11", "", http.StatusOK)["head"])["sha"])
	}
	first := head11()
	file := w.send("routes.go", http.MethodGet, "/repos/acme/api/contents/routes.go?ref=rework-routes", "", http.StatusOK)
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(str(file["content"]), "\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	const metrics = "\tmux.Handle(\"/metrics\", Metrics())\n"
	at := strings.Index(string(raw), metrics)
	if at < 0 {
		t.Fatalf("routes.go at #11's head: %q", raw)
	}
	changed := strings.Replace(string(raw), metrics, "\tmux.Handle(\"/metrics\", Metrics(prometheus.DefaultRegisterer))\n", 1)
	w.send("push", http.MethodPut, "/repos/acme/api/contents/routes.go", fmt.Sprintf(`{"message":"Register metrics","content":%q,"sha":%q,"branch":"rework-routes"}`, base64.StdEncoding.EncodeToString([]byte(changed)), str(file["sha"])), http.StatusOK)
	if head11() == first {
		t.Fatal("the push didn't move #11's head")
	}
	line := 1 + strings.Count(string(raw)[:at], "\n")
	if c := w.send("follows", http.MethodPost, "/repos/acme/api/pulls/11/comments", fmt.Sprintf(`{"commit_id":%q,"path":"routes.go","line":%d,"body":"Follows."}`, first, line+1), http.StatusCreated); c["original_commit_id"] != first || c["commit_id"] == first {
		t.Fatalf("the comment that follows: %v", c)
	}
	if c := w.send("outdated", http.MethodPost, "/repos/acme/api/pulls/11/comments", fmt.Sprintf(`{"commit_id":%q,"path":"routes.go","line":%d,"body":"Outdated."}`, first, line), http.StatusCreated); c["commit_id"] != first || c["line"] != nil {
		t.Fatalf("the outdated comment: %v", c)
	}
	who := []string{"owen", "alice", "dana", "erin", ""}
	entityAgrees(t, w.en, entityNamed(t, "repository review comments"), "acme/api", who...)
}

// TestReviewReplyReadsBackAcrossAPIs (milestone 4,
// pulls/create-reply-for-review-comment): alice, the pull request's author,
// replies to dana's comment on acme/api#7 from the base world, and to a
// comment of her own on a range; each reply is a COMMENTED review of its
// own in the comment's thread. Every kind of viewer reads the reviews, each
// by ID, their comments, the pull request's review comments, each by ID,
// the repository's and the pull request the same through both APIs.
func TestReviewReplyReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	var danas any
	list, _ := w.cl.send(http.MethodGet, "/repos/acme/api/pulls/7/comments", w.alice.Token, "", "").body.([]any)
	for _, c := range list {
		if obj(obj(c)["user"])["login"] == "dana" {
			danas = obj(c)["id"]
		}
	}
	if danas == nil {
		t.Fatal("dana has no review comment on acme/api#7")
	}
	if r := w.send("reply to dana", http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/7/comments/%v/replies", danas), `{"body":"Good idea."}`, http.StatusCreated); r["in_reply_to_id"] != danas {
		t.Fatalf("the reply to dana: %v", r)
	}
	own := w.send("range", http.MethodPost, "/repos/acme/api/pulls/7/comments", `{"commit_id":"`+w.head7()+`","path":"middleware.go","start_line":11,"line":13,"body":"A range."}`, http.StatusCreated)
	if r := w.send("reply to the range", http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/7/comments/%v/replies", own["id"]), `{"body":"And another thing."}`, http.StatusCreated); r["in_reply_to_id"] != own["id"] || r["start_line"] != own["start_line"] {
		t.Fatalf("the reply to the range: %v", r)
	}
	reviewCommentsAgree(t, w)
}

// TestReviewCommentEditsReadBackAcrossAPIs (milestone 4, card 126:
// pulls/update-review-comment, pulls/delete-review-comment,
// pulls/update-review): alice comments on a range of acme/api#7 and edits
// it, replies to it and deletes the reply (its comment-only review goes
// with it), and submits a comment-only review with a body and edits that.
// Every kind of viewer reads the reviews, their comments and the review
// comments the same through both APIs.
func TestReviewCommentEditsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	own := w.send("range", http.MethodPost, "/repos/acme/api/pulls/7/comments", `{"commit_id":"`+w.head7()+`","path":"middleware.go","start_line":11,"line":13,"body":"A range."}`, http.StatusCreated)
	if r := w.send("edit the range", http.MethodPatch, fmt.Sprint("/repos/acme/api/pulls/comments/", own["id"]), `{"body":"A range, edited."}`, http.StatusOK); r["body"] != "A range, edited." {
		t.Fatalf("the edit: %v", r)
	}
	reply := w.send("reply", http.MethodPost, fmt.Sprintf("/repos/acme/api/pulls/7/comments/%v/replies", own["id"]), `{"body":"Gone soon."}`, http.StatusCreated)
	w.send("delete the reply", http.MethodDelete, fmt.Sprint("/repos/acme/api/pulls/comments/", reply["id"]), "", http.StatusNoContent)
	review := w.send("review", http.MethodPost, "/repos/acme/api/pulls/7/reviews", `{"event":"COMMENT","body":"Review body."}`, http.StatusOK)
	if r := w.send("edit the review", http.MethodPut, fmt.Sprint("/repos/acme/api/pulls/7/reviews/", review["id"]), `{"body":"Review body, edited."}`, http.StatusOK); r["body"] != "Review body, edited." {
		t.Fatalf("the review's edit: %v", r)
	}
	reviewCommentsAgree(t, w)
}

// TestPullMergeReadsBackAcrossAPIs (milestone 4, pulls/merge): bob approves
// acme/api#7 and alice merges it with a merge commit over REST. Every kind
// of viewer reads the pull request (merged, its merge commit, merged by
// alice), its issue facet, the repository's pull requests, and
// the base branch moved to the merge commit through its refs, branches and
// history the same through both APIs.
func TestPullMergeReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	if r := w.cl.send(http.MethodPost, "/repos/acme/api/pulls/7/reviews", viewerNamed("bob").Token, "", `{"event":"APPROVE"}`); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.raw)
	}
	r := w.send("merge", http.MethodPut, "/repos/acme/api/pulls/7/merge", `{"commit_title":"Add request logging (#7)"}`, http.StatusOK)
	g := w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { merged state mergeCommit { oid } mergedBy { login } } ref(qualifiedName: "refs/heads/main") { target { oid } } } }`)
	if len(g.errors) > 0 {
		t.Fatalf("GraphQL: %s", g.raw)
	}
	repo := obj(g.data["repository"])
	pr := obj(repo["pullRequest"])
	if pr["merged"] != true || pr["state"] != "MERGED" || obj(pr["mergeCommit"])["oid"] != r["sha"] || obj(pr["mergedBy"])["login"] != "alice" ||
		obj(obj(repo["ref"])["target"])["oid"] != r["sha"] {
		t.Errorf("GraphQL after the merge: %v, REST's sha %v", repo, r["sha"])
	}
	who := []string{"owen", "alice", "dana", "erin", ""}
	for _, e := range []string{"pull request", "pull request as an issue"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
	}
	for _, e := range []string{"repository pull requests", "repository refs", "repository branches", "repository commits"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api", who...)
	}
}

// TestPullMergeDeletingHeadReadsBackAcrossAPIs: under delete_branch_on_merge
// alice merges acme/api#7 (card 133b): its head branch is gone from
// GraphQL's refs, and the pull request, its timeline and the repository's
// refs and branches agree for every viewer.
func TestPullMergeDeletingHeadReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	if r := w.cl.send(http.MethodPatch, "/repos/acme/api", viewerNamed("owen").Token, "", `{"delete_branch_on_merge":true}`); r.status != http.StatusOK {
		t.Fatalf("the setting: %d %s", r.status, r.raw)
	}
	if r := w.cl.send(http.MethodPost, "/repos/acme/api/pulls/7/reviews", viewerNamed("bob").Token, "", `{"event":"APPROVE"}`); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.raw)
	}
	w.send("merge", http.MethodPut, "/repos/acme/api/pulls/7/merge", `{}`, http.StatusOK)
	g := w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { merged headRefName headRef { name } } } }`)
	if len(g.errors) > 0 {
		t.Fatalf("GraphQL: %s", g.raw)
	}
	if pr := obj(obj(g.data["repository"])["pullRequest"]); pr["merged"] != true || pr["headRef"] != nil {
		t.Errorf("GraphQL after the merge: %v", pr)
	}
	who := []string{"owen", "alice", "dana", "erin", ""}
	for _, e := range []string{"pull request", "pull request timeline"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
	}
	for _, e := range []string{"repository refs", "repository branches"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api", who...)
	}
}

// TestPullMergeRetargetingReadsBackAcrossAPIs: under delete_branch_on_merge
// #4 is stacked on acme/api#7's head and alice merges #7 (card 133c): #4
// reads #7's base in GraphQL, and #4, with its
// AutomaticBaseChangeSucceededEvent, and its timeline agree for every
// viewer.
func TestPullMergeRetargetingReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	owen := viewerNamed("owen").Token
	if r := w.cl.send(http.MethodPatch, "/repos/acme/api", owen, "", `{"delete_branch_on_merge":true}`); r.status != http.StatusOK {
		t.Fatalf("the setting: %d %s", r.status, r.raw)
	}
	seven := obj(w.cl.send(http.MethodGet, "/repos/acme/api/pulls/7", w.alice.Token, "", "").body)
	head, base := obj(seven["head"])["ref"], obj(seven["base"])["ref"]
	if r := w.cl.send(http.MethodPatch, "/repos/acme/api/pulls/4", owen, "", fmt.Sprintf(`{"base":%q}`, head)); r.status != http.StatusOK {
		t.Fatalf("stacking #4: %d %s", r.status, r.raw)
	}
	if r := w.cl.send(http.MethodPost, "/repos/acme/api/pulls/7/reviews", viewerNamed("bob").Token, "", `{"event":"APPROVE"}`); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.raw)
	}
	w.send("merge", http.MethodPut, "/repos/acme/api/pulls/7/merge", `{}`, http.StatusOK)
	g := w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 4) { baseRefName
		timelineItems(last: 1) { nodes { __typename ... on AutomaticBaseChangeSucceededEvent { oldBase newBase } } } } } }`)
	if len(g.errors) > 0 {
		t.Fatalf("GraphQL: %s", g.raw)
	}
	pr := obj(obj(g.data["repository"])["pullRequest"])
	nodes, _ := obj(pr["timelineItems"])["nodes"].([]any)
	if pr["baseRefName"] != base || len(nodes) != 1 || obj(nodes[0])["oldBase"] != head || obj(nodes[0])["newBase"] != base {
		t.Errorf("GraphQL after the merge: %v", pr)
	}
	who := []string{"owen", "alice", "dana", "erin", ""}
	for _, e := range []string{"pull request", "pull request timeline"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#4", who...)
	}
}

// TestPullUpdateBranchReadsBackAcrossAPIs: alice updates acme/api#7's
// branch with main (card 121): GraphQL's headRefOid is REST's new head, a
// merge commit with two parents, and the pull request, its commits and
// files, and the repository's refs and commits agree for every viewer.
func TestPullUpdateBranchReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	w.send("update the branch", http.MethodPut, "/repos/acme/api/pulls/7/update-branch", `{}`, http.StatusAccepted)
	head := obj(obj(w.cl.send(http.MethodGet, "/repos/acme/api/pulls/7", w.alice.Token, "", "").body)["head"])["sha"]
	g := w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { headRefOid commits(last: 1) { nodes { commit { oid parents { totalCount } } } } } } }`)
	if len(g.errors) > 0 {
		t.Fatalf("GraphQL: %s", g.raw)
	}
	pr := obj(obj(g.data["repository"])["pullRequest"])
	nodes, _ := obj(pr["commits"])["nodes"].([]any)
	if pr["headRefOid"] != head || len(nodes) != 1 {
		t.Fatalf("GraphQL after the update: %v, REST's head %v", pr, head)
	}
	if c := obj(obj(nodes[0])["commit"]); c["oid"] != head || fmt.Sprint(obj(c["parents"])["totalCount"]) != "2" {
		t.Errorf("GraphQL's last commit: %v, want the merge commit %v with two parents", c, head)
	}
	who := []string{"owen", "alice", "dana", "erin", ""}
	for _, e := range []string{"pull request", "pull request commits", "pull request files"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
	}
	for _, e := range []string{"repository refs", "repository commits"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api", who...)
	}
}

// TestPullMergeAsyncReadsBackAcrossAPIs: bob approves acme/api#7 and alice
// merges it asynchronously (card 121): her result's sha is GraphQL's merge
// commit, and the pull request agrees for every viewer.
func TestPullMergeAsyncReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	if r := w.cl.send(http.MethodPost, "/repos/acme/api/pulls/7/reviews", viewerNamed("bob").Token, "", `{"event":"APPROVE"}`); r.status != http.StatusOK {
		t.Fatalf("bob's approval: %d %s", r.status, r.raw)
	}
	uuid := obj(w.send("merge async", http.MethodPut, "/repos/acme/api/pulls/7/merge-async", `{}`, http.StatusAccepted)["details"])["uuid"]
	result := w.send("the result", http.MethodGet, fmt.Sprint("/repos/acme/api/pulls/7/merge-async/", uuid), "", http.StatusOK)
	g := w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 7) { merged mergeCommit { oid } mergedBy { login } } } }`)
	if len(g.errors) > 0 {
		t.Fatalf("GraphQL: %s", g.raw)
	}
	pr := obj(obj(g.data["repository"])["pullRequest"])
	if sha := obj(result["details"])["sha"]; pr["merged"] != true || obj(pr["mergeCommit"])["oid"] != sha || obj(pr["mergedBy"])["login"] != "alice" {
		t.Errorf("GraphQL after the merge: %v, the result's sha %v", pr, sha)
	}
	who := []string{"owen", "alice", "dana", "erin", ""}
	for _, e := range []string{"pull request", "pull request as an issue"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
	}
}

// TestBranchRenameReadsBackAcrossAPIs: owen renames acme/api's default
// branch and bob renames acme/api#7's head (card 135): GraphQL reads the
// new default branch, #7's new base and head names and its
// BaseRefChangedEvent, and the repository, its branches, #7 and its timeline
// agree for every viewer.
func TestBranchRenameReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	seven := obj(w.cl.send(http.MethodGet, "/repos/acme/api/pulls/7", w.alice.Token, "", "").body)
	base, head := obj(seven["base"])["ref"], obj(seven["head"])["ref"]
	for _, rn := range []struct{ who, from, to string }{{"owen", fmt.Sprint(base), "trunk"}, {"bob", fmt.Sprint(head), "renamed-head"}} {
		if r := w.cl.send(http.MethodPost, "/repos/acme/api/branches/"+rn.from+"/rename", viewerNamed(rn.who).Token, "", fmt.Sprintf(`{"new_name":%q}`, rn.to)); r.status != http.StatusCreated {
			t.Fatalf("renaming %s: %d %s", rn.from, r.status, r.raw)
		}
	}
	g := w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { defaultBranchRef { name } pullRequest(number: 7) { baseRefName headRefName
		timelineItems(last: 1, itemTypes: [BASE_REF_CHANGED_EVENT]) { nodes { ... on BaseRefChangedEvent { previousRefName currentRefName actor { login } } } } } } }`)
	if len(g.errors) > 0 {
		t.Fatalf("GraphQL: %s", g.raw)
	}
	repo := obj(g.data["repository"])
	pr := obj(repo["pullRequest"])
	nodes, _ := obj(pr["timelineItems"])["nodes"].([]any)
	if obj(repo["defaultBranchRef"])["name"] != "trunk" || pr["baseRefName"] != "trunk" || pr["headRefName"] != "renamed-head" || len(nodes) != 1 ||
		obj(nodes[0])["previousRefName"] != base || obj(nodes[0])["currentRefName"] != "trunk" || obj(obj(nodes[0])["actor"])["login"] != "owen" {
		t.Errorf("GraphQL after the renames: %v", repo)
	}
	who := []string{"owen", "alice", "dana", "erin", ""}
	for _, e := range []string{"pull request", "pull request timeline"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api#7", who...)
	}
	for _, e := range []string{"repository", "repository branches"} {
		entityAgrees(t, w.en, entityNamed(t, e), "acme/api", who...)
	}
}
