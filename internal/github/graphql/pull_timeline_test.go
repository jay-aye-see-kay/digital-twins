package graphql

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// pullTimelineStory opens a pull request in acme/api and takes it through
// every pull request event the twin causes, returning its number.
func pullTimelineStory(t *testing.T, f *fixture) int {
	t.Helper()
	ev := func(actor, typ, payload string) string {
		return fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/api"%s}}`+"\n", actor, typ, payload)
	}
	push := func(branch, extra, file string) string {
		return ev("alice", "commits_pushed", fmt.Sprintf(`,"branch":%q%s,"commits":[{"message":"Change %s","files":[{"path":%q,"content":"x\n"}]}]`, branch, extra, file, file))
	}
	f.append(push("tl-base", `,"from":"main"`, "base.txt") + push("tl", `,"from":"main"`, "one.txt") +
		ev("alice", "pr_opened", `,"title":"Timeline","base":"main","head":"tl"`))
	n := int(num(lookup(f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequests(last: 1) { nodes { number } } } }`).Data,
		"repository", "pullRequests", "nodes", 0, "number")))
	pr := func(actor, typ, payload string) string {
		return ev(actor, typ, fmt.Sprintf(`,"number":%d%s`, n, payload))
	}
	f.append(pr("alice", "pr_review_requested", `,"reviewer":"bob"`) +
		pr("alice", "pr_review_requested", `,"team":"engineering"`) +
		pr("alice", "pr_review_request_removed", `,"team":"engineering"`) +
		pr("bob", "review_submitted", `,"state":"approved","body":"ok"`) +
		pr("bob", "issue_comment_posted", `,"body":"a comment"`))
	f.append(pr("alice", "review_dismissed", fmt.Sprintf(`,"review":%d,"message":"stale"`, f.lastReview(t, n))) +
		push("tl", ``, "two.txt") +
		push("tl", `,"from":"main","force":true`, "three.txt") +
		pr("alice", "pr_edited", `,"base":"tl-base"`) +
		push("tl-base", ``, "four.txt") +
		push("tl-base", `,"from":"main","force":true`, "five.txt") +
		pr("alice", "pr_converted_to_draft", ``) +
		pr("alice", "pr_ready_for_review", ``) +
		pr("alice", "pr_merged", `,"method":"merge"`) +
		pr("alice", "head_ref_deleted", ``))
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
	ask("first: 10, itemTypes: [PULL_REQUEST_REVIEW_THREAD]").wantError(t, "NOT_IMPLEMENTED", `["repository","pullRequest","timelineItems"]`,
		"not implemented: PullRequest.timelineItems(itemTypes: PULL_REQUEST_REVIEW_THREAD)")
	if got := pullTypenames(t, ask(`first: 5, skip: 13`)); !slices.Equal(got, []string{"ClosedEvent", "HeadRefDeletedEvent"}) {
		t.Errorf("skip = %v", got)
	}
}

// TestPullTimelineUnkeyable: a pull request with a review thread, or a
// viewer with a pending review, can't be placed whole.
func TestPullTimelineUnkeyable(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	n := pullTimelineStory(t, f)
	f.append(fmt.Sprintf(`{"actor":"bob","type":"review_started","payload":{"repo":"acme/api","number":%d}}`, n))
	r := f.ask("bob", pullTimelineQuery2(n, "first: 50", "totalCount"))
	r.wantError(t, "NOT_IMPLEMENTED", `["repository","pullRequest","timelineItems"]`,
		"not implemented: PullRequest.timelineItems: not modelled: where the viewer's pending review sits in a pull request's timeline")
	// Another viewer, and a filter without reviews, are served.
	if got := pullTypenames(t, f.ask("alice", pullTimelineQuery2(n, "first: 50", "nodes { __typename }"))); len(got) != 15 {
		t.Errorf("alice's = %v", got)
	}
	if got := pullTypenames(t, f.ask("bob", pullTimelineQuery2(n, "first: 50, itemTypes: [MERGED_EVENT]", "nodes { __typename }"))); len(got) != 1 {
		t.Errorf("bob's merges = %v", got)
	}
}

// TestPullTimelineStaleDismissal: an approval a push dismissed as stale has
// no event in the model, so a timeline that would show it is
// NOT_IMPLEMENTED, and one filtered to other types is served.
func TestPullTimelineStaleDismissal(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	ev := func(actor, typ, payload string) string {
		return fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/api"%s}}`+"\n", actor, typ, payload)
	}
	push := func(file, extra string) string {
		return ev("alice", "commits_pushed", fmt.Sprintf(`,"branch":"stale"%s,"commits":[{"message":"Change %s","files":[{"path":%q,"content":"x\n"}]}]`, extra, file, file))
	}
	f.append(push("one.txt", `,"from":"main"`) + ev("alice", "pr_opened", `,"title":"Stale","base":"main","head":"stale"`))
	n := int(num(lookup(f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequests(last: 1) { nodes { number } } } }`).Data,
		"repository", "pullRequests", "nodes", 0, "number")))
	f.append(ev("bob", "review_submitted", fmt.Sprintf(`,"number":%d,"state":"approved"`, n)) + push("two.txt", ""))
	f.ask("alice", pullTimelineQuery2(n, "first: 50", "totalCount")).wantError(t, "NOT_IMPLEMENTED", `["repository","pullRequest","timelineItems"]`,
		"not implemented: PullRequest.timelineItems: not modelled: the event of an approval a push dismissed as stale")
	if got := pullTypenames(t, f.ask("alice", pullTimelineQuery2(n, "first: 50, itemTypes: [PULL_REQUEST_REVIEW, PULL_REQUEST_COMMIT]", "nodes { __typename }"))); len(got) != 3 {
		t.Errorf("reviews and commits = %v", got)
	}
}
