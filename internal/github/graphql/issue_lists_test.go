package graphql

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The issue lists (card 093, docs/domain-issues.md#issue-lists) on the base
// world's plain issues: acme/api#13 (erin's, closed, labelled bug, assigned
// to bob, in milestone v1.1, one comment) and #14 (dana's, open, labelled
// docs), and acme/ops#4 (tom's, in the private repository).

// numbersOf runs a query that selects issues { nodes { number } } and
// returns the numbers.
func (f *fixture) numbersOf(login, query string, path ...string) string {
	f.t.Helper()
	r := f.ask(login, query)
	if len(r.Errors) != 0 {
		f.t.Fatalf("%s: %s", query, r.Raw)
	}
	v := r.Data
	for _, p := range path {
		v = obj(v)[p]
	}
	return numbersIn(obj(v)["nodes"])
}

// items is a list a query selected, or nil for anything else.
func items(v any) []any {
	l, _ := v.([]any)
	return l
}

// numbersIn is "[n n]" for the number of each node in a list.
func numbersIn(nodes any) string {
	out := make([]string, 0, len(items(nodes)))
	for _, n := range items(nodes) {
		out = append(out, fmt.Sprint(obj(n)["number"]))
	}
	return "[" + strings.Join(out, " ") + "]"
}

func TestRepositoryIssues(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	issues := func(args string) string {
		return f.numbersOf(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issues(first: 100%s) { nodes { number } } } }`, args), "repository", "issues")
	}
	for _, c := range []struct{ args, want string }{
		// Every state without an argument (captured: issues-graphql 122), and oldest first.
		{``, "[13 14]"},
		{`, states: [OPEN]`, "[14]"},
		{`, states: [CLOSED]`, "[13]"},
		{`, states: [OPEN, CLOSED]`, "[13 14]"},
		{`, states: []`, "[13 14]"},
		{`, orderBy: {field: CREATED_AT, direction: DESC}`, "[14 13]"},
		{`, orderBy: {field: UPDATED_AT, direction: ASC}`, "[13 14]"},
		{`, orderBy: {field: COMMENTS, direction: DESC}`, "[13 14]"},
		{`, orderBy: {field: COMMENTS, direction: ASC}`, "[14 13]"},
		// Filters (captured: createdBy, assignee, labels, since).
		{`, filterBy: {createdBy: "dana"}`, "[14]"},
		{`, filterBy: {createdBy: "nobody"}`, "[]"},
		{`, filterBy: {assignee: "bob"}`, "[13]"},
		{`, filterBy: {assignee: "*"}`, "[13]"},
		{`, filterBy: {labels: ["docs"]}`, "[14]"},
		{`, filterBy: {labels: ["bug", "docs"]}`, "[]"},
		{`, labels: ["bug", "docs"]`, "[13 14]"},
		{`, labels: []`, "[]"},
		{`, filterBy: {milestoneNumber: "2"}`, "[13]"},
		{`, filterBy: {milestoneNumber: "*"}`, "[13]"},
		{`, filterBy: {since: "2099-01-01T00:00:00Z"}`, "[]"},
		{`, filterBy: {states: [OPEN]}`, "[14]"},
		{`, filterBy: {viewerSubscribed: false}`, "[13 14]"},
	} {
		if got := issues(c.args); got != c.want {
			t.Errorf("issues(first: 100%s): %s, want %s", c.args, got, c.want)
		}
	}
	// Pull requests are never listed here, whatever the number.
	if got := f.numbersOf(world.Alice, `{ repository(owner: "acme", name: "api") { issues(first: 100) { nodes { number } } } }`, "repository", "issues"); strings.Contains(got, "3") && !strings.Contains(got, "13") {
		t.Errorf("a pull request among the issues: %s", got)
	}
}

// TestRepositoryIssuesNotImplemented: what the twin doesn't model is said so.
func TestRepositoryIssuesNotImplemented(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for arg, what := range map[string]string{
		`filterBy: {viewerSubscribed: true}`:                                        "viewerSubscribed",
		`filterBy: {issueFieldValues: [{fieldName: "x", dateValue: "2025-01-01"}]}`: "issueFieldValues",
		`filterBy: {milestoneNumber: "one"}`:                                        "milestoneNumber",
	} {
		r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issues(first: 5, %s) { totalCount } } }`, arg))
		if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" || !strings.Contains(fmt.Sprint(r.Errors[0]["message"]), what) {
			t.Errorf("%s: %s", arg, r.Raw)
		}
	}
}

// cursorBytes is what a connection cursor decodes to after "cursor:v2:".
func cursorBytes(t *testing.T, cursor string) []byte {
	t.Helper()
	raw, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil || !strings.HasPrefix(string(raw), "cursor:v2:") {
		t.Fatalf("cursor %q", cursor)
	}
	return raw[len("cursor:v2:"):]
}

// TestRepositoryIssuesCursors: [createdAt, id] for the time orders and the
// default, [count, id] for COMMENTS (captured: issues-graphql 122 and 127),
// and paging forwards and backwards with them.
func TestRepositoryIssuesCursors(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	cursorOf := func(args string) string {
		r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issues(first: 1%s) { edges { cursor } } } }`, args))
		return str(obj(items(obj(obj(obj(r.Data)["repository"])["issues"])["edges"])[0])["cursor"])
	}
	b := cursorBytes(t, cursorOf(``))
	if b[0] != msgpack.Array2 || b[1] != 0xb4 || string(b[2:22]) != "2025-05-19T10:00:00Z" {
		t.Errorf("the default order's cursor: % x", b)
	}
	if got := cursorBytes(t, cursorOf(`, orderBy: {field: UPDATED_AT, direction: ASC}`)); got[0] != msgpack.Array2 || got[1] != 0xb4 {
		t.Errorf("the updatedAt cursor: % x", got)
	}
	count, rest, err := msgpack.ReadUint(cursorBytes(t, cursorOf(`, orderBy: {field: COMMENTS, direction: DESC}`))[1:])
	if err != nil || count != 1 || len(rest) == 0 {
		t.Errorf("the COMMENTS cursor holds the count: %d %v", count, err)
	}

	// Forward and backward.
	page := func(args string) (nums, info string) {
		r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issues(%s) { totalCount nodes { number } pageInfo { hasNextPage hasPreviousPage endCursor startCursor } } } }`, args))
		if len(r.Errors) != 0 {
			t.Fatalf("%s: %s", args, r.Raw)
		}
		is := obj(obj(r.Data)["repository"])["issues"]
		pi := obj(obj(is)["pageInfo"])
		ns := numbersIn(obj(is)["nodes"])
		return strings.Trim(ns, "[]"), fmt.Sprintf("%v %v", pi["hasNextPage"], pi["hasPreviousPage"])
	}
	if n, info := page(`first: 1`); n != "13" || info != "true false" {
		t.Errorf("first page: %s, %s", n, info)
	}
	if n, info := page(`last: 1`); n != "14" || info != "false true" {
		t.Errorf("last page: %s, %s", n, info)
	}
	after := cursorOf(``)
	if n, info := page(fmt.Sprintf(`first: 5, after: %q`, after)); n != "14" || info != "false true" {
		t.Errorf("after the first: %s, %s", n, info)
	}
	for order, want := range map[string]string{
		`orderBy: {field: COMMENTS, direction: DESC}`:   "14", // 13 has the comment, so 14 follows it
		`orderBy: {field: UPDATED_AT, direction: DESC}`: "13", // 14 was updated last, so 13 follows it
	} {
		c := cursorOf(`, ` + order)
		if n, _ := page(fmt.Sprintf(`first: 5, after: %q, %s`, c, order)); n != want {
			t.Errorf("%s after its first: %q, want %s", order, n, want)
		}
	}
	// A cursor of another order is no cursor of this one.
	r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issues(first: 5, after: %q, orderBy: {field: COMMENTS, direction: DESC}) { totalCount } } }`, after))
	if len(r.Errors) != 0 {
		t.Errorf("totalCount alone ignores a cursor... %s", r.Raw)
	}
	r = f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issues(first: 5, after: %q, orderBy: {field: COMMENTS, direction: DESC}) { pageInfo { hasNextPage } } } }`, after))
	if len(r.Errors) != 1 || r.Errors[0]["type"] != "INVALID_CURSOR_ARGUMENTS" || fmt.Sprint(r.Errors[0]["path"]) != "[repository issues pageInfo]" {
		t.Errorf("a time cursor for COMMENTS: %s", r.Raw)
	}
}

// TestRepositoryIssuesErrors: the connection's errors are GitHub's
// (captured: issues-graphql 138 to 140), on the connection or, for a bad
// cursor, on pageInfo.
func TestRepositoryIssuesErrors(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issues(first: 101) { totalCount pageInfo { hasNextPage } } } }`).
		wantError(t, "EXCESSIVE_PAGINATION", `["repository","issues"]`, "Requesting 101 records on the `issues` connection exceeds the `first` limit of 100 records.")
	f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issues { totalCount pageInfo { hasNextPage } } } }`).
		wantError(t, "MISSING_PAGINATION_BOUNDARIES", `["repository","issues"]`, "You must provide a `first` or `last` value to properly paginate the `issues` connection.")
	r := f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issues(first: 2, after: "not-a-cursor") { totalCount pageInfo { hasNextPage } } } }`)
	r.wantError(t, "INVALID_CURSOR_ARGUMENTS", `["repository","issues","pageInfo"]`, "`not-a-cursor` does not appear to be a valid cursor.")
	if loc := fmt.Sprint(r.Errors[0]["locations"]); !strings.Contains(loc, "column:") && !strings.Contains(loc, "map[") {
		t.Errorf("locations %s", loc)
	}
}

func TestUserIssues(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// The issues the user wrote, in repositories the viewer can read.
	if got := f.numbersOf(world.Alice, `{ user(login: "dana") { issues(first: 10) { nodes { number } } } }`, "user", "issues"); got != "[14]" {
		t.Errorf("dana's: %s", got)
	}
	if got := f.numbersOf(world.Alice, `{ user(login: "tom") { issues(first: 10, states: [OPEN]) { nodes { number } } } }`, "user", "issues"); got != "[]" {
		t.Errorf("tom's open: %s", got)
	}
	if got := f.numbersOf(world.Alice, `{ user(login: "tom") { issues(first: 10) { nodes { number } } } }`, "user", "issues"); got != "[4]" {
		t.Errorf("tom's: %s", got)
	}
	// The private repository's issue is not the viewer's to see.
	if got := f.numbersOf(world.Erin, `{ user(login: "tom") { issues(first: 10) { nodes { number } } } }`, "user", "issues"); got != "[]" {
		t.Errorf("tom's, as erin: %s", got)
	}
	if got := f.numbersOf("tom", `{ viewer { issues(first: 10) { nodes { number } } } }`, "viewer", "issues"); got != "[4]" {
		t.Errorf("viewer.issues: %s", got)
	}
	// createdBy would be the connection's own author.
	r := f.ask(world.Alice, `{ user(login: "dana") { issues(first: 10, filterBy: {createdBy: "bob"}) { totalCount } } }`)
	if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("%s", r.Raw)
	}
}

// TestLabelMilestoneAndTypeIssues: the issues a label, a milestone and an
// issue type are on; each is a plain issue's, not a pull request's.
func TestLabelMilestoneAndTypeIssues(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("alice", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 14, Type: "Bug"}))
	// Repository.label isn't implemented: reach the label through the list.
	for states, want := range map[string]string{"[OPEN, CLOSED]": "[13]", "[OPEN]": "[]"} {
		r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { labels(first: 30) { nodes { name issues(first: 5, states: %s) { nodes { number } } } } } }`, states))
		for _, l := range items(obj(obj(obj(r.Data)["repository"])["labels"])["nodes"]) {
			got := numbersIn(obj(obj(l)["issues"])["nodes"])
			if name := obj(l)["name"]; name == "bug" && got != want {
				t.Errorf("the bug label's issues in %s: %v, want %s", states, got, want)
			} else if name == "docs" && states == "[OPEN, CLOSED]" && got != "[14]" {
				t.Errorf("the docs label's issues: %v", got)
			}
		}
	}
	if got := f.numbersOf(world.Alice, `{ repository(owner: "acme", name: "api") { issue(number: 13) { milestone { issues(first: 5) { nodes { number } } } } } }`, "repository", "issue", "milestone", "issues"); got != "[13]" {
		t.Errorf("the milestone's: %s", got)
	}
	repoID := str(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])
	q := fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issueType(name: "Bug") { issues(first: 5, repositoryId: %q) { totalCount nodes { number } } } } }`, repoID)
	f.ask(world.Alice, q).want(t, `{"repository":{"issueType":{"issues":{"totalCount":1,"nodes":[{"number":14}]}}}}`)
	// The repository must be one the viewer can read.
	opsID := str(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "ops") { id } }`).Data)["repository"])["id"])
	r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issueType(name: "Bug") { issues(first: 5, repositoryId: %q) { totalCount } } } }`, opsID))
	if len(r.Errors) != 0 {
		t.Errorf("alice reads ops: %s", r.Raw)
	}
}

// TestMentionedFilter: a mention is kept when the text is edited away
// (captured: issues-graphql 131), and a comment mentions too.
func TestMentionedFilter(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	q := func(login string) string {
		return f.numbersOf(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issues(first: 5, filterBy: {mentioned: %q}) { nodes { number } } } }`, login), "repository", "issues")
	}
	if got := q("bob"); got != "[]" {
		t.Fatalf("nobody mentions bob: %s", got)
	}
	f.append(eventlog.By("dana", prdomain.IssueEdited{Repo: "acme/api", Number: 14, Body: new("ping @bob please")}),
		eventlog.By("dana", prdomain.IssueEdited{Repo: "acme/api", Number: 14, Body: new("nothing to see")}),
		eventlog.By("alice", prdomain.IssueCommentPosted{Repo: "acme/api", Number: 13, Body: "thanks @DANA"}))
	if got := q("bob"); got != "[14]" {
		t.Errorf("bob mentioned in an edited-away body: %s", got)
	}
	if got := q("dana"); got != "[13]" {
		t.Errorf("dana mentioned in a comment, any case: %s", got)
	}
	if got := q("erin"); got != "[]" {
		t.Errorf("erin: %s", got)
	}
}
