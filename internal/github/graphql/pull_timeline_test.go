package graphql

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// pullTimelineStory opens a pull request in acme/api and takes it through
// every pull request event the twin causes, returning its number.
func pullTimelineStory(t *testing.T, f *fixture) int {
	t.Helper()
	f.append(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl-base", From: "main", Commits: []prdomain.PushedCommit{{Message: "Change base.txt", Files: []prdomain.File{{Path: "base.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl", From: "main", Commits: []prdomain.PushedCommit{{Message: "Change one.txt", Files: []prdomain.File{{Path: "one.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Timeline", Base: "main", Head: "tl"}))
	n := int(num(lookup(f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequests(last: 1) { nodes { number } } } }`).Data,
		"repository", "pullRequests", "nodes", 0, "number")))
	f.append(eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: n, Reviewer: "bob"}),
		eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: n, Team: "engineering"}),
		eventlog.By("alice", prdomain.PRReviewRequestRemoved{Repo: "acme/api", Number: n, Team: "engineering"}),
		eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: n, State: prdomain.Approved, Body: "ok"}),
		eventlog.By("bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: n, Body: "a comment"}))
	f.append(eventlog.By("alice", prdomain.ReviewDismissed{Repo: "acme/api", Number: n, Review: f.lastReview(t, n), Message: "stale"}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl", Commits: []prdomain.PushedCommit{{Message: "Change two.txt", Files: []prdomain.File{{Path: "two.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl", From: "main", Force: true, Commits: []prdomain.PushedCommit{{Message: "Change three.txt", Files: []prdomain.File{{Path: "three.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.PREdited{Repo: "acme/api", Number: n, Base: new("tl-base")}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl-base", Commits: []prdomain.PushedCommit{{Message: "Change four.txt", Files: []prdomain.File{{Path: "four.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "tl-base", From: "main", Force: true, Commits: []prdomain.PushedCommit{{Message: "Change five.txt", Files: []prdomain.File{{Path: "five.txt", Content: "x\n"}}}}}),
		eventlog.By("alice", prdomain.PRConvertedToDraft{Repo: "acme/api", Number: n}),
		eventlog.By("alice", prdomain.PRReadyForReview{Repo: "acme/api", Number: n}),
		eventlog.By("alice", prdomain.PRMerged{Repo: "acme/api", Number: n, Method: gitmodel.MergeCommit}),
		eventlog.By("alice", prdomain.HeadRefDeleted{Repo: "acme/api", Number: n}))
	return n
}

// lastReview is the database ID of a pull request's latest review.
func (f *fixture) lastReview(t *testing.T, n int) int64 {
	t.Helper()
	r := f.ask("alice", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { reviews(last: 1) { nodes { databaseId } } } } }`, n))
	return int64(num(lookup(r.Data, "repository", "pullRequest", "reviews", "nodes", 0, "databaseId")))
}

func pullTimelineQuery2(n int, args, body string) string {
	return fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { timelineItems(%s) { %s } } } }`, n, args, body)
}

const pullTimelineFields = `__typename
	... on PullRequestCommit { commit { message } }
	... on PullRequestReview { state author { login } }
	... on IssueComment { body }
	... on ReviewRequestedEvent { requestedReviewer { __typename ... on User { login } ... on Team { slug } } pullRequest { number } }
	... on ReviewRequestRemovedEvent { requestedReviewer { __typename ... on Team { slug } } }
	... on ReviewDismissedEvent { previousReviewState dismissalMessage review { state } databaseId resourcePath }
	... on HeadRefForcePushedEvent { beforeCommit { message } afterCommit { message } ref { name } }
	... on BaseRefForcePushedEvent { beforeCommit { message } afterCommit { message } ref { name } }
	... on BaseRefChangedEvent { previousRefName currentRefName }
	... on ConvertToDraftEvent { url }
	... on ReadyForReviewEvent { resourcePath }
	... on MergedEvent { mergeRefName mergeRef { name } commit { oid } }
	... on ClosedEvent { closable { ... on PullRequest { number } } }
	... on HeadRefDeletedEvent { headRefName headRef { name } }`

func pullTypenames(t *testing.T, r reply) []string {
	t.Helper()
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %s", r.Raw)
	}
	nodes := lookup(r.Data, "repository", "pullRequest", "timelineItems", "nodes").([]any) //nolint:forcetypeassert // the query's shape
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = str(obj(n)["__typename"])
	}
	return out
}

// TestPullTimelineItems: a pull request's events, comments, reviews and
// commits, in the order their causes came, each with its fields.
func TestPullTimelineItems(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	n := pullTimelineStory(t, f)
	r := f.ask("alice", pullTimelineQuery2(n, "first: 50", "totalCount nodes { "+pullTimelineFields+" }"))
	// The force push took one.txt and two.txt out of the pull request.
	want := []string{
		"ReviewRequestedEvent", "ReviewRequestedEvent", "ReviewRequestRemovedEvent", "PullRequestReview", "IssueComment",
		"ReviewDismissedEvent", "HeadRefForcePushedEvent", "PullRequestCommit", "BaseRefChangedEvent", "BaseRefForcePushedEvent",
		"ConvertToDraftEvent", "ReadyForReviewEvent", "MergedEvent", "ClosedEvent", "HeadRefDeletedEvent",
	}
	if got := pullTypenames(t, r); !slices.Equal(got, want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	nodes := lookup(r.Data, "repository", "pullRequest", "timelineItems", "nodes").([]any) //nolint:forcetypeassert // checked above
	at := func(i int, key string) any { return lookup(nodes[i], anys(strings.Split(key, "."))...) }
	checks := []struct {
		i    int
		key  string
		want any
	}{
		{0, "requestedReviewer.login", "bob"}, {0, "pullRequest.number", float64(n)},
		{1, "requestedReviewer.slug", "engineering"}, {2, "requestedReviewer.slug", "engineering"},
		{3, "state", "DISMISSED"}, {3, "author.login", "bob"}, {4, "body", "a comment"},
		{5, "previousReviewState", "APPROVED"}, {5, "dismissalMessage", "stale"}, {5, "review.state", "DISMISSED"},
		{6, "beforeCommit.message", "Change two.txt"}, {6, "afterCommit.message", "Change three.txt"}, {6, "ref", nil},
		{7, "commit.message", "Change three.txt"},
		{8, "previousRefName", "main"}, {8, "currentRefName", "tl-base"},
		{9, "beforeCommit.message", "Change four.txt"}, {9, "afterCommit.message", "Change five.txt"}, {9, "ref.name", "tl-base"},
		{12, "mergeRefName", "tl-base"}, {12, "mergeRef.name", "tl-base"}, {13, "closable.number", float64(n)},
		{14, "headRefName", "tl"}, {14, "headRef", nil},
	}
	for _, c := range checks {
		if got := at(c.i, c.key); got != c.want {
			t.Errorf("item %d (%s) %s = %v, want %v", c.i, want[c.i], c.key, got, c.want)
		}
	}
	if p := str(at(11, "resourcePath")); !strings.HasPrefix(p, fmt.Sprintf("/acme/api/pull/%d#event-", n)) {
		t.Errorf("ready for review path %q", p)
	}
	if num(lookup(r.Data, "repository", "pullRequest", "timelineItems", "totalCount")) != float64(len(want)) {
		t.Errorf("totalCount: %v", r.Raw)
	}
}

// TestPullTimelineFilters: itemTypes for the pull request's own items, the
// types it can prove never happened, and what isn't modelled.
func TestPullTimelineFilters(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	n := pullTimelineStory(t, f)
	ask := func(args string) reply {
		return f.ask("alice", pullTimelineQuery2(n, args, "totalCount nodes { __typename }"))
	}
	if got := pullTypenames(t, ask("first: 10, itemTypes: [PULL_REQUEST_COMMIT, PULL_REQUEST_REVIEW, MERGED_EVENT]")); !slices.Equal(got, []string{"PullRequestReview", "PullRequestCommit", "MergedEvent"}) {
		t.Errorf("commits, reviews and merge = %v", got)
	}
	if got := pullTypenames(t, ask("first: 10, itemTypes: [CLOSED_EVENT, ISSUE_COMMENT]")); !slices.Equal(got, []string{"IssueComment", "ClosedEvent"}) {
		t.Errorf("an issue's item types = %v", got)
	}
	ask("first: 10, itemTypes: [AUTO_MERGE_ENABLED_EVENT, BASE_REF_DELETED_EVENT, HEAD_REF_RESTORED_EVENT, PULL_REQUEST_REVISION_MARKER]").
		want(t, `{"repository":{"pullRequest":{"timelineItems":{"totalCount":0,"nodes":[]}}}}`)
	ask("first: 10, itemTypes: []").wantError(t, "NOT_IMPLEMENTED", `["repository","pullRequest","timelineItems"]`,
		"not implemented: PullRequest.timelineItems(itemTypes: [])")
	if got := pullTypenames(t, ask(`first: 5, skip: 13`)); !slices.Equal(got, []string{"ClosedEvent", "HeadRefDeletedEvent"}) {
		t.Errorf("skip = %v", got)
	}
}

// reviewedStory opens a pull request in acme/api whose base dismisses stale
// approvals: bob reviews it with two threads and approves, dana starts a
// review with a thread, and alice pushes. It returns the number.
func reviewedStory(t *testing.T, f *fixture) int {
	t.Helper()
	f.append(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "stale", From: "main", Commits: []prdomain.PushedCommit{{Message: "Change one.txt", Files: []prdomain.File{{Path: "one.txt", Content: "x\ny\n"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Stale", Base: "main", Head: "stale"}))
	n := int(num(lookup(f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequests(last: 1) { nodes { number } } } }`).Data,
		"repository", "pullRequests", "nodes", 0, "number")))
	f.append(eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: n, State: prdomain.Commented, Comments: []prdomain.InlineComment{{Path: "one.txt", Line: 1, Body: "first"}, {Path: "one.txt", Line: 2, Body: "second"}}}),
		eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: n, State: prdomain.Approved}),
		eventlog.By("dana", prdomain.ReviewStarted{Repo: "acme/api", Number: n, Comments: []prdomain.InlineComment{{Path: "one.txt", Line: 2, Body: "pending"}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "stale", Commits: []prdomain.PushedCommit{{Message: "Change two.txt", Files: []prdomain.File{{Path: "two.txt", Content: "x\ny\n"}}}}}))
	return n
}

const reviewedFields = `__typename
	... on PullRequestCommit { commit { message } }
	... on PullRequestReview { state author { login } }
	... on PullRequestReviewThread { path line comments(first: 5) { nodes { body } } }
	... on ReviewDismissedEvent { actor { login } previousReviewState dismissalMessage dismissalMessageHTML review { state } pullRequestCommit { commit { message } } }`

// TestPullTimelineThreads (card 128b): review threads sit after the review
// their first comment is in, the viewer's own pending review and its
// threads are its author's alone, and a push dismisses a stale approval
// with an event naming the commit.
func TestPullTimelineThreads(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	n := reviewedStory(t, f)
	alice := f.ask("alice", pullTimelineQuery2(n, "first: 50", "totalCount nodes { "+reviewedFields+" }"))
	want := []string{
		"PullRequestCommit", "PullRequestReview", "PullRequestReviewThread", "PullRequestReviewThread", "PullRequestReview",
		"ReviewDismissedEvent", "PullRequestCommit",
	}
	if got := pullTypenames(t, alice); !slices.Equal(got, want) {
		t.Fatalf("alice's items = %v, want %v", got, want)
	}
	nodes := lookup(alice.Data, "repository", "pullRequest", "timelineItems", "nodes").([]any) //nolint:forcetypeassert // checked above
	at := func(i int, key string) any { return lookup(nodes[i], anys(strings.Split(key, "."))...) }
	for _, c := range []struct {
		i    int
		key  string
		want any
	}{
		{3, "line", float64(2)},
		{4, "state", "DISMISSED"}, {5, "actor.login", "alice"}, {5, "previousReviewState", "APPROVED"},
		{5, "dismissalMessage", nil}, {5, "dismissalMessageHTML", nil}, {5, "review.state", "DISMISSED"},
		{5, "pullRequestCommit.commit.message", "Change two.txt"}, {6, "commit.message", "Change two.txt"},
	} {
		if got := at(c.i, c.key); got != c.want {
			t.Errorf("item %d (%s) %s = %v, want %v", c.i, want[c.i], c.key, got, c.want)
		}
	}
	for i, body := range []string{2: "first", 3: "second"} {
		if body == "" {
			continue
		}
		if got := lookup(nodes[i], "comments", "nodes", 0, "body"); got != body {
			t.Errorf("thread %d's comment = %v, want %s", i, got, body)
		}
	}
	dana := pullTypenames(t, f.ask("dana", pullTimelineQuery2(n, "first: 50", "nodes { __typename ... on PullRequestReview { state } }")))
	wantDana := slices.Insert(slices.Clone(want), 5, "PullRequestReview", "PullRequestReviewThread")
	if !slices.Equal(dana, wantDana) {
		t.Errorf("dana's items = %v, want %v", dana, wantDana)
	}
	if got := pullTypenames(t, f.ask("dana", pullTimelineQuery2(n, "first: 10, itemTypes: [PULL_REQUEST_REVIEW_THREAD]", "nodes { __typename }"))); len(got) != 3 {
		t.Errorf("dana's threads = %v", got)
	}
	if got := pullTypenames(t, f.ask("alice", pullTimelineQuery2(n, "first: 10, itemTypes: [REVIEW_DISMISSED_EVENT]", "nodes { __typename }"))); len(got) != 1 {
		t.Errorf("alice's dismissals = %v", got)
	}
}

// TestPullTimelineDismissalMessageHTML: a plain message is rendered, one
// with Markdown is not implemented.
func TestPullTimelineDismissalMessageHTML(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	n := pullTimelineStory(t, f)
	q := pullTimelineQuery2(n, "first: 10, itemTypes: [REVIEW_DISMISSED_EVENT]", "nodes { ... on ReviewDismissedEvent { dismissalMessageHTML } }")
	f.ask("alice", q).want(t, `{"repository":{"pullRequest":{"timelineItems":{"nodes":[{"dismissalMessageHTML":"<p dir=\"auto\">stale</p>"}]}}}}`)
}
