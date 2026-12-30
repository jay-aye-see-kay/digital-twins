package graphql

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// timelineStory makes an issue in acme/api with every kind of event a plain
// issue can have, and returns its number, with the base world's #13 and #14
// for the links and the duplicate.
func timelineStory(t *testing.T, f *fixture) int {
	t.Helper()
	_, n := newIssue(t, f, "Timeline")
	const api = world.RepoAPI
	f.append(eventlog.By("alice", prdomain.IssueLabeled{Repo: api, Number: n, Label: "bug"}),
		eventlog.By("alice", prdomain.IssueAssigned{Repo: api, Number: n, User: "bob"}),
		eventlog.By("alice", prdomain.IssueMilestoned{Repo: api, Number: n, Milestone: 1}),
		eventlog.By("alice", prdomain.IssueEdited{Repo: api, Number: n, Title: new("Timeline, retitled")}),
		eventlog.By("alice", prdomain.IssueLocked{Repo: api, Number: n, Reason: "off-topic"}),
		eventlog.By("alice", prdomain.IssueUnlocked{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueLocked{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueUnlocked{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueTypeChanged{Repo: api, Number: n, Type: "Bug"}),
		eventlog.By("alice", prdomain.IssueTypeChanged{Repo: api, Number: n, Type: "Feature"}),
		eventlog.By("alice", prdomain.IssueTypeChanged{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueClosed{Repo: api, Number: n, Reason: "not_planned"}),
		eventlog.By("alice", prdomain.IssueReopened{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueClosed{Repo: api, Number: n, Reason: "duplicate", DuplicateOf: 13}),
		eventlog.By("alice", prdomain.IssueReopened{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueClosed{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueReopened{Repo: api, Number: n}),
		eventlog.By("bob", prdomain.IssueCommentPosted{Repo: api, Number: n, Body: "bob's comment"}),
		eventlog.By("alice", prdomain.IssuePinned{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueUnpinned{Repo: api, Number: n}),
		eventlog.By("alice", prdomain.IssueUnassigned{Repo: api, Number: n, User: "bob"}),
		eventlog.By("alice", prdomain.IssueUnlabeled{Repo: api, Number: n, Label: "bug"}),
		eventlog.By("alice", prdomain.IssueDemilestoned{Repo: api, Number: n}))
	return n
}

const timelineFields = `__typename
	... on LabeledEvent { id actor { login } label { name color } labelable { ... on Issue { number } } }
	... on UnlabeledEvent { label { name } labelable { ... on Issue { number } } }
	... on AssignedEvent { assignee { ... on User { login } } actor { login } assignable { ... on Issue { number } } }
	... on UnassignedEvent { assignee { ... on User { login } } assignable { ... on Issue { number } } }
	... on MilestonedEvent { milestoneTitle subject { ... on Issue { number } } }
	... on DemilestonedEvent { milestoneTitle subject { ... on Issue { number } } }
	... on RenamedTitleEvent { previousTitle currentTitle subject { ... on Issue { number } } }
	... on LockedEvent { lockReason lockable { ... on Issue { number } } }
	... on UnlockedEvent { lockable { ... on Issue { number } } }
	... on IssueTypeAddedEvent { issueType { name } }
	... on IssueTypeChangedEvent { issueType { name } prevIssueType { name } }
	... on IssueTypeRemovedEvent { issueType { name } }
	... on ClosedEvent { stateReason url resourcePath closer { __typename } duplicateOf { ... on Issue { number } } closable { ... on Issue { number } } }
	... on ReopenedEvent { stateReason closable { ... on Issue { number } } }
	... on IssueComment { databaseId body author { login } }
	... on PinnedEvent { issue { number } }
	... on UnpinnedEvent { issue { number } }`

func timelineQuery2(n int, args, body string) string {
	return fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issue(number: %d) { timelineItems(%s) { %s } } } }`, n, args, body)
}

// typenames are the __typename of each node of a reply's timeline.
func typenames(t *testing.T, r reply) []string {
	t.Helper()
	if len(r.Errors) != 0 {
		t.Fatalf("errors: %s", r.Raw)
	}
	nodes := lookup(r.Data, "repository", "issue", "timelineItems", "nodes").([]any) //nolint:forcetypeassert // the query's shape
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = str(obj(n)["__typename"])
	}
	return out
}

// TestTimelineItems: every kind of event a plain issue has, in the order
// they happened with the comments, each with its own fields.
func TestTimelineItems(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	n := timelineStory(t, f)
	r := f.ask("alice", timelineQuery2(n, "first: 50", "totalCount filteredCount pageCount pageInfo { hasNextPage hasPreviousPage } nodes { "+timelineFields+" }"))
	want := []string{"LabeledEvent", "AssignedEvent", "MilestonedEvent", "RenamedTitleEvent", "LockedEvent", "UnlockedEvent", "LockedEvent", "UnlockedEvent",
		"IssueTypeAddedEvent", "IssueTypeChangedEvent", "IssueTypeRemovedEvent", "ClosedEvent", "ReopenedEvent", "ClosedEvent", "ReopenedEvent", "ClosedEvent", "ReopenedEvent",
		"IssueComment", "PinnedEvent", "UnpinnedEvent", "UnassignedEvent", "UnlabeledEvent", "DemilestonedEvent"}
	if got := typenames(t, r); !slices.Equal(got, want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	nodes := lookup(r.Data, "repository", "issue", "timelineItems", "nodes").([]any) //nolint:forcetypeassert // checked above
	at := func(i int, keys ...string) any { return lookup(nodes[i], anys(keys)...) }
	checks := []struct {
		i    int
		key  string
		want any
	}{
		{0, "label.name", "bug"}, {0, "label.color", "d73a4a"}, {0, "actor.login", "alice"}, {0, "labelable.number", float64(n)},
		{1, "assignee.login", "bob"}, {1, "actor.login", "alice"}, {1, "assignable.number", float64(n)},
		{2, "milestoneTitle", "v1.0"}, {3, "previousTitle", "Timeline"}, {3, "currentTitle", "Timeline, retitled"},
		{4, "lockReason", "OFF_TOPIC"}, {6, "lockReason", nil}, {5, "lockable.number", float64(n)},
		{8, "issueType.name", "Bug"}, {9, "issueType.name", "Feature"}, {9, "prevIssueType.name", "Bug"}, {10, "issueType.name", "Feature"},
		{11, "stateReason", "NOT_PLANNED"}, {11, "closer", nil}, {11, "duplicateOf", nil}, {12, "stateReason", "REOPENED"},
		{13, "stateReason", "DUPLICATE"}, {13, "duplicateOf.number", float64(13)}, {15, "stateReason", "COMPLETED"},
		{17, "body", "bob's comment"}, {17, "author.login", "bob"}, {18, "issue.number", float64(n)}, {19, "issue.number", float64(n)},
		{20, "assignee.login", "bob"}, {21, "label.name", "bug"}, {22, "milestoneTitle", "v1.0"},
	}
	for _, c := range checks {
		if got := at(c.i, strings.Split(c.key, ".")...); got != c.want {
			t.Errorf("item %d (%s) %s = %v, want %v", c.i, want[c.i], c.key, got, c.want)
		}
	}
	if u := str(at(11, "url")); !strings.HasPrefix(u, fmt.Sprintf("https://github.com/acme/api/issues/%d#event-", n)) || str(at(11, "resourcePath")) != strings.TrimPrefix(u, "https://github.com") {
		t.Errorf("closed event url %q, path %q", u, str(at(11, "resourcePath")))
	}
	if c := lookup(r.Data, "repository", "issue", "timelineItems"); num(lookup(c, "totalCount")) != 23 || num(lookup(c, "filteredCount")) != 23 || num(lookup(c, "pageCount")) != 23 {
		t.Errorf("counts: %v", c)
	}
}

func anys(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

// TestTimelineFilters: itemTypes (totalCount counts what it keeps, as
// captured), since, skip, and the item types the twin has no cause for or
// doesn't model.
func TestTimelineFilters(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	n := timelineStory(t, f)
	ask := func(args string) reply {
		return f.ask("alice", timelineQuery2(n, args, "totalCount filteredCount pageCount nodes { __typename }"))
	}
	r := ask("first: 10, itemTypes: [CLOSED_EVENT, REOPENED_EVENT]")
	if got, want := typenames(t, r), []string{"ClosedEvent", "ReopenedEvent", "ClosedEvent", "ReopenedEvent", "ClosedEvent", "ReopenedEvent"}; !slices.Equal(got, want) {
		t.Errorf("itemTypes = %v", got)
	}
	if c := lookup(r.Data, "repository", "issue", "timelineItems"); num(lookup(c, "totalCount")) != 6 {
		t.Errorf("totalCount with itemTypes = %v", c)
	}
	if got := typenames(t, ask("first: 10, itemTypes: [ISSUE_COMMENT, PINNED_EVENT]")); !slices.Equal(got, []string{"IssueComment", "PinnedEvent"}) {
		t.Errorf("comment and pin = %v", got)
	}
	// An item type with no cause yet is none; one the twin doesn't model, and
	// an empty list, are not implemented.
	r = ask("first: 10, itemTypes: [MARKED_AS_DUPLICATE_EVENT, REFERENCED_EVENT, USER_BLOCKED_EVENT]")
	r.want(t, `{"repository":{"issue":{"timelineItems":{"totalCount":0,"filteredCount":0,"pageCount":0,"nodes":[]}}}}`)
	ask("first: 10, itemTypes: [ADDED_TO_PROJECT_EVENT]").wantError(t, "NOT_IMPLEMENTED", `["repository","issue","timelineItems"]`, "not implemented: Issue.timelineItems(itemTypes: ADDED_TO_PROJECT_EVENT)")
	ask("first: 10, itemTypes: []").wantError(t, "NOT_IMPLEMENTED", `["repository","issue","timelineItems"]`, "not implemented: Issue.timelineItems(itemTypes: [])")
	// since keeps what was made at or after it.
	if got := typenames(t, ask(`first: 50, since: "2000-01-01T00:00:00Z"`)); len(got) != 23 {
		t.Errorf("since the past: %d items", len(got))
	}
	if got := typenames(t, ask(`first: 50, since: "2100-01-01T00:00:00Z"`)); len(got) != 0 {
		t.Errorf("since the future: %v", got)
	}
	// skip drops from the start of the window; the counts say what is left.
	r = ask("first: 3, skip: 2")
	if got := typenames(t, r); !slices.Equal(got, []string{"MilestonedEvent", "RenamedTitleEvent", "LockedEvent"}) {
		t.Errorf("skip 2, first 3 = %v", got)
	}
	if c := lookup(r.Data, "repository", "issue", "timelineItems"); num(lookup(c, "totalCount")) != 23 || num(lookup(c, "filteredCount")) != 23 || num(lookup(c, "pageCount")) != 3 {
		t.Errorf("counts with skip: %v", c)
	}
	if got := typenames(t, ask("last: 2, skip: 22")); !slices.Equal(got, []string{"DemilestonedEvent"}) {
		t.Errorf("skip 22, last 2 = %v", got)
	}
	ask("first: 3, skip: -1").wantError(t, "INVALID_PAGINATION", `["repository","issue","timelineItems"]`, "`skip` on the `timelineItems` connection cannot be less than zero.")
	// The connection's updatedAt is not served.
	f.ask("alice", timelineQuery2(n, "first: 1", "updatedAt")).wantError(t, "NOT_IMPLEMENTED", `["repository","issue","timelineItems","updatedAt"]`, "not implemented: IssueTimelineItemsConnection.updatedAt")
}

// TestTimelinePages: cursors continue where they were, in both directions.
func TestTimelinePages(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	n := timelineStory(t, f)
	var all []string
	after := ""
	for {
		args := "first: 5"
		if after != "" {
			args += fmt.Sprintf(", after: %q", after)
		}
		r := f.ask("alice", timelineQuery2(n, args, "pageInfo { hasNextPage hasPreviousPage endCursor } edges { cursor node { __typename } } nodes { __typename }"))
		all = append(all, typenames(t, r)...)
		info := obj(lookup(r.Data, "repository", "issue", "timelineItems", "pageInfo"))
		if (after != "") != (info["hasPreviousPage"] == true) {
			t.Errorf("hasPreviousPage = %v after %q", info["hasPreviousPage"], after)
		}
		edges := lookup(r.Data, "repository", "issue", "timelineItems", "edges").([]any) //nolint:forcetypeassert // the query's shape
		if len(edges) != len(typenames(t, r)) || str(obj(edges[len(edges)-1])["cursor"]) != str(info["endCursor"]) {
			t.Fatalf("edges: %v", edges)
		}
		if info["hasNextPage"] != true {
			break
		}
		after = str(info["endCursor"])
	}
	if len(all) != 23 {
		t.Errorf("paged items = %d", len(all))
	}
	// Backward from the end, then before the first of that page.
	r := f.ask("alice", timelineQuery2(n, "last: 4", "pageInfo { hasNextPage hasPreviousPage startCursor } nodes { __typename }"))
	if got := typenames(t, r); !slices.Equal(got, all[19:]) {
		t.Errorf("last 4 = %v", got)
	}
	info := obj(lookup(r.Data, "repository", "issue", "timelineItems", "pageInfo"))
	if info["hasPreviousPage"] != true || info["hasNextPage"] != false {
		t.Errorf("last 4 flags: %v", info)
	}
	r = f.ask("alice", timelineQuery2(n, fmt.Sprintf("last: 2, before: %q", str(info["startCursor"])), "nodes { __typename }"))
	if got := typenames(t, r); !slices.Equal(got, all[17:19]) {
		t.Errorf("last 2 before = %v", got)
	}
	// A cursor that isn't one.
	f.ask("alice", timelineQuery2(n, `first: 2, after: "nope"`, "nodes { __typename }")).
		wantError(t, "INVALID_CURSOR_ARGUMENTS", `["repository","issue","timelineItems","nodes"]`, "`nope` does not appear to be a valid cursor.")
}

// TestTimelineOtherEvents: mentions and subscriptions, comments deleted and
// pinned, sub-issues and dependencies, a duplicate whose original is gone,
// and what a viewer who can't read the other issue sees.
func TestTimelineOtherEvents(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	_, n := newIssue(t, f, "Epic")
	f.append(eventlog.By("alice", prdomain.IssueEdited{Repo: "acme/api", Number: n, Body: new("cc @bob")}),
		eventlog.By("bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: n, Body: "first"}),
		eventlog.By("bob", prdomain.IssueCommentPosted{Repo: "acme/api", Number: n, Body: "second"}),
		eventlog.By("alice", prdomain.SubIssueAdded{Repo: "acme/api", Number: n, SubRepo: "acme/api", SubNumber: 13}),
		eventlog.By("alice", prdomain.BlockedByAdded{Repo: "acme/api", Number: n, BlockerRepo: "acme/api", BlockerNumber: 14}),
		eventlog.By("alice", prdomain.SubIssueRemoved{Repo: "acme/api", Number: n, SubRepo: "acme/api", SubNumber: 13}))
	first := f.ask("alice", timelineQuery2(n, "first: 20", "nodes { ... on IssueComment { databaseId body } }")).Data
	var ids []int64
	for _, c := range lookup(first, "repository", "issue", "timelineItems", "nodes").([]any) { //nolint:forcetypeassert // the query's shape
		if id := num(obj(c)["databaseId"]); id != 0 {
			ids = append(ids, int64(id))
		}
	}
	f.append(eventlog.By("alice", prdomain.IssueCommentPinned{Repo: "acme/api", Number: n, Comment: ids[0]}),
		eventlog.By("alice", prdomain.IssueCommentUnpinned{Repo: "acme/api", Number: n, Comment: ids[0]}),
		eventlog.By("alice", prdomain.IssueCommentDeleted{Repo: "acme/api", Number: n, Comment: ids[1]}))
	const body = `nodes { __typename
		... on MentionedEvent { actor { login } databaseId }
		... on SubscribedEvent { actor { login } subscribable { ... on Issue { number } } }
		... on CommentDeletedEvent { actor { login } deletedCommentAuthor { login } databaseId }
		... on IssueCommentPinnedEvent { issueComment { body } }
		... on IssueCommentUnpinnedEvent { issueComment { body } }
		... on SubIssueAddedEvent { subIssue { number } }
		... on SubIssueRemovedEvent { subIssue { number } }
		... on BlockedByAddedEvent { blockingIssue { number } } }`
	r := f.ask("alice", timelineQuery2(n, "first: 30", body))
	got := typenames(t, r)
	want := []string{"MentionedEvent", "SubscribedEvent", "IssueComment", "SubIssueAddedEvent", "BlockedByAddedEvent", "SubIssueRemovedEvent",
		"IssueCommentPinnedEvent", "IssueCommentUnpinnedEvent", "CommentDeletedEvent"}
	if !slices.Equal(got, want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	nodes := lookup(r.Data, "repository", "issue", "timelineItems", "nodes").([]any) //nolint:forcetypeassert // checked above
	for _, c := range []struct {
		i    int
		key  string
		want any
	}{
		{0, "actor.login", "bob"}, {1, "actor.login", "bob"}, {1, "subscribable.number", float64(n)},
		{3, "subIssue.number", float64(13)}, {4, "blockingIssue.number", float64(14)}, {5, "subIssue.number", float64(13)},
		{6, "issueComment.body", "first"}, {7, "issueComment.body", "first"},
		{8, "actor.login", "alice"}, {8, "deletedCommentAuthor.login", "bob"},
	} {
		if got := lookup(nodes[c.i], anys(strings.Split(c.key, "."))...); got != c.want {
			t.Errorf("item %d (%s) %s = %v, want %v", c.i, want[c.i], c.key, got, c.want)
		}
	}
	if num(lookup(nodes[0], "databaseId")) == 0 || num(lookup(nodes[8], "databaseId")) == 0 {
		t.Errorf("databaseId of a mention or a deleted comment: %v, %v", nodes[0], nodes[8])
	}
	// The pin of the comment that was deleted is null now.
	f.append(eventlog.By("alice", prdomain.IssueCommentDeleted{Repo: "acme/api", Number: n, Comment: ids[0]}))
	r = f.ask("alice", timelineQuery2(n, "first: 30", `nodes { ... on IssueCommentPinnedEvent { issueComment { body } } }`))
	if got := lookup(r.Data, "repository", "issue", "timelineItems", "nodes", 6, "issueComment"); got != nil {
		t.Errorf("a pinned comment deleted since = %v", got)
	}
}

// TestTimelineVisibility: the timeline is the issue's, so a reader who can't
// read the repository gets what the issue does; what a label deleted since has beyond its name and colour is not implemented.
func TestTimelineVisibility(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ repository(owner: "acme", name: "ops") { issue(number: 4) { timelineItems(first: 5) { totalCount nodes { __typename } } } } }`
	f.ask("alice", q).want(t, `{"repository":{"issue":{"timelineItems":{"totalCount":2,"nodes":[{"__typename":"IssueComment"},{"__typename":"ClosedEvent"}]}}}}`)
	if r := f.ask("erin", q); len(r.Errors) == 0 || str(obj(r.Errors[0])["type"]) != "NOT_FOUND" {
		t.Errorf("erin reads a private repository's timeline: %s", r.Raw)
	}
	// A label deleted since.
	_, n := newIssue(t, f, "Labelled")
	f.append(eventlog.By("alice", prdomain.IssueLabeled{Repo: "acme/api", Number: n, Label: "bug"}),
		eventlog.By("alice", prdomain.LabelDeleted{Repo: "acme/api", Label: "bug"}))
	r := f.ask("alice", timelineQuery2(n, "first: 5", "nodes { ... on LabeledEvent { label { name color url } } ... on UnlabeledEvent { label { name } } }"))
	if got := lookup(r.Data, "repository", "issue", "timelineItems", "nodes", 0, "label", "name"); got != "bug" || len(r.Errors) != 0 {
		t.Errorf("a label deleted since: %s", r.Raw)
	}
	f.ask("alice", timelineQuery2(n, "first: 5", "nodes { ... on LabeledEvent { label { description } } }")).
		wantError(t, "NOT_IMPLEMENTED", `["repository","issue","timelineItems","nodes",0,"label","description"]`, "not implemented: Label.description of a deleted label")
}

// TestTimelineTransferred: a transferred event is not implemented, as
// REST's (where GitHub puts it is not recorded), unless itemTypes leaves it out.
func TestTimelineTransferred(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	_, n := newIssue(t, f, "Moving")
	f.append(eventlog.By("alice", prdomain.IssueTransferred{Repo: "acme/api", Number: n, To: "acme/ops"}))
	const q = `{ repository(owner: "acme", name: "ops") { issues(first: 1, orderBy: {field: CREATED_AT, direction: DESC}) { nodes { title timelineItems(first: 5%s) { totalCount nodes { __typename } } } } } }`
	r := f.ask("alice", fmt.Sprintf(q, ""))
	if len(r.Errors) == 0 || !strings.Contains(r.Raw, "not implemented: Issue.timelineItems of a transferred event") {
		t.Errorf("transferred: %s", r.Raw)
	}
	r = f.ask("alice", fmt.Sprintf(q, ", itemTypes: [CLOSED_EVENT]"))
	if len(r.Errors) != 0 || !strings.Contains(r.Raw, `"title":"Moving"`) {
		t.Errorf("without the transfer: %s", r.Raw)
	}
}

// TestAddCommentTimelineEdge: the new comment's edge in the issue's timeline
// has the cursor the timeline lists it under.
func TestAddCommentTimelineEdge(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	id, n := newIssue(t, f, "Commented")
	r := f.ask("alice", fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "hello"}) { timelineEdge { cursor node { __typename ... on IssueComment { body } } } } }`, id))
	edge := obj(lookup(r.Data, "addComment", "timelineEdge"))
	if str(lookup(edge, "node", "body")) != "hello" || str(lookup(edge, "node", "__typename")) != "IssueComment" {
		t.Fatalf("edge: %s", r.Raw)
	}
	l := f.ask("alice", timelineQuery2(n, "first: 5", "edges { cursor node { ... on IssueComment { body } } }"))
	if got := lookup(l.Data, "repository", "issue", "timelineItems", "edges", 0, "cursor"); got != edge["cursor"] {
		t.Errorf("timeline cursor %v, edge cursor %v", got, edge["cursor"])
	}
	// A pull request's timeline is milestone 4's.
	pr := str(lookup(f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequests(first: 1) { nodes { id } } } }`).Data, "repository", "pullRequests", "nodes", 0, "id"))
	f.ask("alice", fmt.Sprintf(`mutation { addComment(input: {subjectId: %q, body: "hello"}) { timelineEdge { cursor } } }`, pr)).
		wantError(t, "NOT_IMPLEMENTED", `["addComment","timelineEdge"]`, "not implemented: AddCommentPayload.timelineEdge of a comment on a pull request")
}
