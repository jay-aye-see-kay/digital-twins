package graphql

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The pull request domain over GraphQL (card 018), against the base world
// (docs/base-world.md): what resolves, in what order, with which cursors, and
// what each viewer sees. Expectations come from docs/domain-pull-requests.md,
// "observed, not yet a recording" where it says so.

const (
	api3   = `repository(owner: "acme", name: "api") { pullRequest(number: 3) `
	apiPRs = `repository(owner: "acme", name: "api") { pullRequests`
)

func numbers(f *fixture, viewer, args string) []string {
	f.t.Helper()
	r := f.ask(viewer, fmt.Sprintf(`{ %s(first: 100%s) { nodes { number } } } }`, apiPRs, args))
	if len(r.Errors) != 0 {
		f.t.Fatalf("%s: %s", args, r.Raw)
	}
	nodes := arr(lookup(r.Data, "repository", "pullRequests", "nodes"))
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, keyString(lookup(n, "number")))
	}
	return out
}

func TestPullRequestsListing(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, tc := range []struct {
		name, args string
		want       []string
	}{
		{"default: oldest first", ``, []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}},
		{"created, descending", `, orderBy: {field: CREATED_AT, direction: DESC}`, []string{"12", "11", "10", "9", "8", "7", "6", "5", "4", "3", "2", "1"}},
		{"created, ascending", `, orderBy: {field: CREATED_AT, direction: ASC}`, []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}},
		{"open", `, states: [OPEN]`, []string{"3", "4", "7", "11"}},
		{"closed", `, states: CLOSED`, []string{"5"}},
		{"merged", `, states: [MERGED]`, []string{"1", "2", "6", "8", "9", "10", "12"}},
		{"closed or merged", `, states: [CLOSED, MERGED]`, []string{"1", "2", "5", "6", "8", "9", "10", "12"}},
		{"every state, listed", `, states: [OPEN, CLOSED, MERGED]`, []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}},
		{"a label", `, labels: ["wip"]`, []string{"4"}},
		// Observed on cli/cli: labels count their union, an empty list none,
		// and an empty list of states every state.
		{"either of two labels", `, labels: ["WIP", "bug"]`, []string{"2", "4", "12"}},
		{"an empty list of labels", `, labels: []`, nil},
		{"an empty list of states", `, states: []`, []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}},
		{"a base branch", `, baseRefName: "release"`, []string{"12"}},
		{"a head branch", `, headRefName: "rework-config"`, []string{"3"}},
		{"a base and a head that don't meet", `, baseRefName: "release", headRefName: "rework-config"`, nil},
		{"null filters", `, states: null, labels: null, baseRefName: null, headRefName: null, orderBy: null`, []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}},
	} {
		if got := numbers(f, "alice", tc.args); !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// By update time, ties broken by ID in the order's direction.
	asc := numbers(f, "alice", `, orderBy: {field: UPDATED_AT, direction: ASC}`)
	desc := numbers(f, "alice", `, orderBy: {field: UPDATED_AT, direction: DESC}`)
	slices.Reverse(desc)
	if !slices.Equal(asc, desc) || len(asc) != 12 {
		t.Errorf("updated ascending %v is not descending %v reversed", asc, desc)
	}
	// totalCount counts the whole listing whatever the page.
	f.ask("alice", `{ `+apiPRs+`(first: 2, states: [OPEN]) { totalCount nodes { number } } } }`).
		want(t, `{"repository":{"pullRequests":{"totalCount":4,"nodes":[{"number":3},{"number":4}]}}}`)
}

func TestPullRequestByNumber(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask("erin", `{ `+api3+`{ number title } } }`).want(t, `{"repository":{"pullRequest":{"number":3,"title":"Rework configuration loading"}}}`)
	// A number nobody has (observed 2026-11-29: NOT_FOUND with this text).
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 999) { title } } }`)
	r.wantData(t, `{"repository":{"pullRequest":null}}`)
	r.wantError(t, "NOT_FOUND", `["repository","pullRequest"]`, "Could not resolve to a PullRequest with the number of 999.")
}

// An Int variable coerces: JSON numbers reach gqlgen as json.Number, not
// float64 (found by the fidelity replay; every capture's Probe query sends
// $number: Int!).
func TestIntVariable(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.askVars("erin", `query($number: Int!) { repository(owner: "acme", name: "api") { pullRequest(number: $number) { number } } }`,
		map[string]any{"number": 3})
	if len(r.Errors) != 0 {
		t.Fatalf("an Int variable failed: %s", r.Raw)
	}
	r.wantData(t, `{"repository":{"pullRequest":{"number":3}}}`)
}

func TestPullRequestScalars(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ ` + api3 + `{
		__typename id databaseId fullDatabaseId number title body state closed merged isDraft locked activeLockReason
		author { __typename login } authorAssociation createdAt updatedAt closedAt mergedAt
		headRefName headRefOid baseRefName baseRefOid isCrossRepository mergeable
		headRepository { nameWithOwner } baseRepository { nameWithOwner } repository { nameWithOwner viewerPermission }
		mergedBy { login } mergeCommit { oid } milestone { number title state closed dueOn closedAt creator { login } url resourcePath }
		additions deletions changedFiles url resourcePath permalink
	} } }`
	r := f.ask("alice", q)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	pr := obj(lookup(r.Data, "repository", "pullRequest"))
	for k, want := range map[string]any{
		"__typename": "PullRequest", "number": 3.0, "title": "Rework configuration loading", "state": "OPEN", "closed": false, "merged": false,
		"isDraft": false, "locked": false, "activeLockReason": nil, "authorAssociation": "MEMBER", "closedAt": nil, "mergedAt": nil,
		"headRefName": "rework-config", "baseRefName": "main", "isCrossRepository": false, "mergeable": "MERGEABLE",
		"mergedBy": nil, "mergeCommit": nil, "additions": 38.0, "deletions": 5.0, "changedFiles": 2.0,
		"url": "https://github.com/acme/api/pull/3", "resourcePath": "/acme/api/pull/3", "permalink": "https://github.com/acme/api/pull/3",
	} {
		if got := pr[k]; got != want {
			t.Errorf("%s = %v, want %v", k, got, want)
		}
	}
	if a := obj(pr["author"]); a["login"] != "alice" || a["__typename"] != "User" {
		t.Errorf("author %v", a)
	}
	for _, k := range []string{"headRepository", "baseRepository", "repository"} {
		if got := lookup(pr, k, "nameWithOwner"); got != "acme/api" {
			t.Errorf("%s = %v", k, got)
		}
	}
	if got := lookup(pr, "repository", "viewerPermission"); got != "WRITE" {
		t.Errorf("viewerPermission %v", got)
	}
	ms := obj(pr["milestone"])
	if ms["title"] != "v1.1" || ms["state"] != "OPEN" || ms["closed"] != false || ms["url"] != "https://github.com/acme/api/milestone/2" || obj(ms["creator"])["login"] == "" {
		t.Errorf("milestone %v", ms)
	}
	// IDs: a node ID with the repository's, a database ID that is the event's
	// sequence, a string BigInt.
	id, dbid := str(pr["id"]), num(pr["databaseId"])
	if !strings.HasPrefix(id, "PR_k") {
		t.Errorf("node ID %q", id)
	}
	if pr["fullDatabaseId"] != strconv.FormatInt(int64(dbid), 10) || dbid < 1 {
		t.Errorf("databaseId %v fullDatabaseId %v", dbid, pr["fullDatabaseId"])
	}
	if str(pr["updatedAt"]) < str(pr["createdAt"]) || !strings.HasSuffix(str(pr["createdAt"]), "Z") {
		t.Errorf("createdAt %v updatedAt %v", pr["createdAt"], pr["updatedAt"])
	}
}

// A merged pull request, a closed one and a draft.
func TestMergedClosedAndDraftPullRequests(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	// A merged one: merge commit, merger, closedAt equal to mergedAt (observed), UNKNOWN.
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 1) {
		state closed merged closedAt mergedAt mergedBy { login } mergeable mergeCommit { oid parents(first: 5) { totalCount } } headRefOid baseRefOid
		milestone { title state closed closedAt } } } }`)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	m := obj(lookup(r.Data, "repository", "pullRequest"))
	if m["state"] != "MERGED" || m["closed"] != true || m["merged"] != true || m["closedAt"] != m["mergedAt"] || m["closedAt"] == nil ||
		m["mergeable"] != "UNKNOWN" || obj(m["mergedBy"])["login"] == "" {
		t.Errorf("acme/api#1: %v", m)
	}
	if got := lookup(m, "mergeCommit", "parents", "totalCount"); got != 2.0 {
		t.Errorf("a merge commit has %v parents", got)
	}
	if got := lookup(m, "milestone", "state"); got != "CLOSED" || lookup(m, "milestone", "closedAt") == nil {
		t.Errorf("a closed milestone: %v", m["milestone"])
	}
	// headRefOid after a merge is the last head commit, not the merge commit (observed).
	if m["headRefOid"] == lookup(m, "mergeCommit", "oid") {
		t.Error("headRefOid is the merge commit")
	}

	// A closed one and a draft.
	f.ask("alice", `{ repository(owner: "acme", name: "api") { closed: pullRequest(number: 5) { state closed merged closedAt mergedAt mergedBy { login } mergeCommit { oid } }
		draft: pullRequest(number: 4) { state isDraft labels(first: 1) { nodes { name } } } } }`).
		want(t, `{"repository":{"closed":{"state":"CLOSED","closed":true,"merged":false,"closedAt":"2025-04-24T15:00:00Z","mergedAt":null,"mergedBy":null,"mergeCommit":null},
			"draft":{"state":"OPEN","isDraft":true,"labels":{"nodes":[{"name":"wip"}]}}}}`)
}

func TestLockedPullRequest(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"bob","type":"issue_locked","payload":{"repo":"acme/api","number":3,"reason":"too heated"}}`)
	f.ask("alice", `{ `+api3+`{ locked activeLockReason } } }`).
		want(t, `{"repository":{"pullRequest":{"locked":true,"activeLockReason":"TOO_HEATED"}}}`)
}

// A bot's login has no [bot] on GraphQL (observed 2026-11-29: dependabot), and
// it is a Bot, not a User.
func TestABotReviews(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.ask("alice", `{ `+api3+`{ reviews(first: 10, author: "acme-reader[bot]") { nodes { author { __typename login url } authorAssociation } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	nodes := arr(lookup(r.Data, "repository", "pullRequest", "reviews", "nodes"))
	if len(nodes) != 1 {
		t.Fatalf("the bot's reviews: %s", r.Raw)
	}
	a := obj(lookup(nodes[0], "author"))
	if a["__typename"] != "Bot" || a["login"] != "acme-reader" || a["url"] != "https://github.com/apps/acme-reader" {
		t.Errorf("the bot: %v", a)
	}
}

// Every connection of a pull request, as the base world has them. bob was
// asked to review #3 and then reviewed it, which ended the request.
func TestPullRequestConnections(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.ask("alice", `{ `+api3+`{
		labels(first: 10) { totalCount nodes { name color description isDefault createdAt url resourcePath } }
		assignees(first: 10) { totalCount }
		reviewRequests(first: 10) { totalCount }
		files(first: 10) { totalCount nodes { path changeType additions deletions } }
		commits(first: 10) { totalCount nodes { id url resourcePath commit { oid abbreviatedOid message messageHeadline author { name email date user { login } } committer { name date } authoredDate committedDate url } } }
		comments(first: 10) { totalCount nodes { databaseId body author { login } authorAssociation createdAt updatedAt url resourcePath pullRequest { number } } }
		reviews(first: 10) { totalCount nodes { databaseId state body author { login } authorAssociation submittedAt createdAt updatedAt publishedAt url commit { oid } pullRequest { number } comments(first: 10) { totalCount } } }
		reviewThreads(first: 10) { totalCount nodes { isResolved isOutdated isCollapsed path line startLine originalLine originalStartLine diffSide startDiffSide subjectType resolvedBy { login } pullRequest { number } comments(first: 10) { totalCount nodes { replyTo { databaseId } } } } }
		reactions(first: 10) { totalCount nodes { content createdAt user { login } } }
	} } }`)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	pr := obj(lookup(r.Data, "repository", "pullRequest"))
	total := func(k string) float64 { return num(lookup(pr, k, "totalCount")) }
	for k, want := range map[string]float64{"labels": 1, "assignees": 1, "reviewRequests": 0, "files": 2, "commits": 5, "comments": 2, "reviews": 6, "reviewThreads": 4, "reactions": 1} {
		if total(k) != want {
			t.Errorf("%s.totalCount = %v, want %v", k, total(k), want)
		}
	}
	if l := obj(lookup(pr, "labels", "nodes", 0)); l["name"] != "feature" || l["isDefault"] != false || l["url"] != "https://github.com/acme/api/labels/feature" {
		t.Errorf("label %v", l)
	}
	// Files are in path order, and a new file is ADDED.
	if got := []any{lookup(pr, "files", "nodes", 0, "path"), lookup(pr, "files", "nodes", 1, "path"), lookup(pr, "files", "nodes", 1, "changeType")}; !slices.Equal(got, []any{"config.go", "config_test.go", "ADDED"}) {
		t.Errorf("files %v", got)
	}
	checkPullCommitsAndComments(t, pr)
	checkPullReviews(t, pr)
	checkPullThreads(t, pr)
	if rx := obj(lookup(pr, "reactions", "nodes", 0)); rx["content"] != "EYES" || rx["user"] != nil {
		t.Errorf("a bot's reaction has no user: %v", rx)
	}
}

// checkPullCommitsAndComments checks acme/api#3's first commit and comment.
func checkPullCommitsAndComments(t *testing.T, pr map[string]any) {
	t.Helper()
	// Commits: oldest first, the headline, the author mapped to an account.
	c := obj(lookup(pr, "commits", "nodes", 0, "commit"))
	if c["messageHeadline"] != "Read the configuration from a file" || lookup(c, "author", "user", "login") != "alice" ||
		!strings.HasSuffix(str(lookup(c, "author", "email")), "+alice@users.noreply.github.com") ||
		len(str(c["oid"])) != 40 || c["abbreviatedOid"] != str(c["oid"])[:7] {
		t.Errorf("first commit %v", c)
	}
	if got := obj(lookup(pr, "commits", "nodes", 0)); !strings.HasPrefix(str(got["id"]), "PURC_") ||
		got["url"] != "https://github.com/acme/api/pull/3/commits/"+str(c["oid"]) || str(obj(got["commit"])["url"]) != "https://github.com/acme/api/commit/"+str(c["oid"]) {
		t.Errorf("pull request commit %v", got)
	}
	// Comments, in ID order, with their pull request back again.
	cm := obj(lookup(pr, "comments", "nodes", 0))
	if lookup(cm, "author", "login") != "dana" || cm["authorAssociation"] != "MEMBER" || lookup(cm, "pullRequest", "number") != 3.0 ||
		!strings.HasPrefix(str(cm["url"]), "https://github.com/acme/api/pull/3#issuecomment-") {
		t.Errorf("comment %v", cm)
	}
}

// checkPullReviews checks acme/api#3's reviews.
func checkPullReviews(t *testing.T, pr map[string]any) {
	t.Helper()
	// Reviews: chronological, the dismissal states, equal times but for the
	// stale approval's updatedAt, which is the push's.
	nodes := arr(lookup(pr, "reviews", "nodes"))
	states := make([]string, 0, len(nodes))
	for _, n := range nodes {
		rv := obj(n)
		states = append(states, str(rv["state"]))
		if rv["submittedAt"] != rv["createdAt"] || rv["createdAt"] != rv["publishedAt"] {
			t.Errorf("review times differ: %v", rv)
		}
		if stale := rv["state"] == "DISMISSED"; stale == (rv["updatedAt"] == rv["createdAt"]) {
			t.Errorf("review updatedAt %v (dismissed: %v), created %v", rv["updatedAt"], stale, rv["createdAt"])
		}
		if lookup(rv, "pullRequest", "number") != 3.0 || len(str(lookup(rv, "commit", "oid"))) != 40 {
			t.Errorf("review %v", rv)
		}
	}
	// Bob's, the bot's, Alice's two replies (each its own review), Bob's
	// approval (dismissed as stale by the push after it) and Dana's.
	if want := []string{"COMMENTED", "COMMENTED", "COMMENTED", "COMMENTED", "DISMISSED", "APPROVED"}; !slices.Equal(states, want) {
		t.Errorf("review states %v, want %v", states, want)
	}
}

// checkThreadLines checks a thread's lines: none when outdated, a line and a
// start line when current.
func checkThreadLines(t *testing.T, th map[string]any) {
	t.Helper()
	if th["isOutdated"] == true && (th["line"] != nil || th["startLine"] != nil) {
		t.Errorf("an outdated thread has no line: %v", th)
	}
	if th["isOutdated"] == false && (th["line"] == nil || th["startLine"] == nil) {
		t.Errorf("a current thread reports a line and a start line: %v", th)
	}
}

// checkPullThreads checks acme/api#3's review threads.
func checkPullThreads(t *testing.T, pr map[string]any) {
	t.Helper()
	// Threads: resolved and outdated, a range, a start side.
	var rangeSeen, collapsedUnresolved bool
	for _, n := range arr(lookup(pr, "reviewThreads", "nodes")) {
		th := obj(n)
		if th["isCollapsed"] != th["isResolved"] {
			t.Errorf("isCollapsed must equal isResolved: %v", th)
		}
		if th["isOutdated"] == true && th["isResolved"] == false {
			collapsedUnresolved = th["isCollapsed"] == false
		}
		checkThreadLines(t, th)
		if th["originalStartLine"] != nil {
			rangeSeen = true
			if th["startDiffSide"] != "RIGHT" || th["startLine"] == th["line"] {
				t.Errorf("range thread %v", th)
			}
		} else if th["startDiffSide"] != nil {
			t.Errorf("a one-line thread names no start side: %v", th)
		}
		if th["subjectType"] != "LINE" || th["diffSide"] != "RIGHT" || lookup(th, "pullRequest", "number") != 3.0 {
			t.Errorf("thread %v", th)
		}
		if th["isResolved"] == true && str(lookup(th, "resolvedBy", "login")) == "" || th["isResolved"] == false && th["resolvedBy"] != nil {
			t.Errorf("resolvedBy is set exactly when resolved: %v", th)
		}
	}
	if !rangeSeen || !collapsedUnresolved {
		t.Errorf("acme/api#3 has a range thread (%v) and an outdated thread that is not resolved, so not collapsed (%v)", rangeSeen, collapsedUnresolved)
	}
}

func TestReviewCommentFields(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.ask("alice", `{ `+api3+`{ reviewThreads(first: 10) { nodes { comments(first: 10) { nodes {
		id databaseId body path line originalLine startLine originalStartLine position originalPosition outdated diffHunk
		replyTo { databaseId } pullRequestReview { databaseId state } commit { oid } originalCommit { oid } pullRequest { number }
		author { login } authorAssociation createdAt updatedAt url resourcePath
	} } } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	var seen, replies int
	for _, tn := range arr(lookup(r.Data, "repository", "pullRequest", "reviewThreads", "nodes")) {
		var root any
		for i, cn := range arr(lookup(tn, "comments", "nodes")) {
			c := obj(cn)
			seen++
			if !strings.HasPrefix(str(c["id"]), "PRRC_") || !strings.HasPrefix(str(c["diffHunk"]), "@@ ") || num(c["originalPosition"]) < 1 {
				t.Errorf("comment %v", c)
			}
			if c["outdated"] == true && (c["position"] != 1.0 || c["line"] != nil || c["commit"] != nil && lookup(c, "commit", "oid") != lookup(c, "originalCommit", "oid")) {
				t.Errorf("an outdated comment reads position 1, no line and its original commit (observed): %v", c)
			}
			if i == 0 {
				root = c["databaseId"]
				if c["replyTo"] != nil {
					t.Errorf("a thread's root replies to nothing: %v", c)
				}
				continue
			}
			replies++
			// Replies all point at the root (observed).
			if lookup(c, "replyTo", "databaseId") != root {
				t.Errorf("a reply points at %v, want the root %v", lookup(c, "replyTo", "databaseId"), root)
			}
			if lookup(c, "pullRequestReview", "state") != "COMMENTED" {
				t.Errorf("a reply is a COMMENTED review (observed): %v", c)
			}
		}
	}
	if seen < 6 || replies < 2 {
		t.Errorf("%d comments, %d replies in acme/api#3", seen, replies)
	}
}

// The nine ways a client can get the arguments of a connection of this domain
// wrong, with the text GitHub gave on `files` (observed 2026-11-29).
func TestPullRequestConnectionArgumentErrors(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	files := func(args string) string {
		return `{ ` + api3 + `{ number files(` + args + `) { totalCount nodes { path } } } } }`
	}
	for _, tc := range []struct {
		name, query, typ, message string
	}{
		{"first over the cap", files(`first: 101`), "EXCESSIVE_PAGINATION", "Requesting 101 records on the `files` connection exceeds the `first` limit of 100 records."},
		{"last over the cap", files(`last: 101`), "EXCESSIVE_PAGINATION", "Requesting 101 records on the `files` connection exceeds the `last` limit of 100 records."},
		{"below zero", files(`first: -1`), "INVALID_PAGINATION", "`first` on the `files` connection cannot be less than zero."},
		{"first and last", files(`first: 1, last: 1`), "", "Passing both `first` and `last` to paginate the `files` connection is not supported."},
		{"no page size", `{ ` + api3 + `{ number files { nodes { path } } } } }`, "MISSING_PAGINATION_BOUNDARIES", "You must provide a `first` or `last` value to properly paginate the `files` connection."},
	} {
		r := f.ask("alice", tc.query)
		// files is nullable: the pull request survives.
		r.wantData(t, `{"repository":{"pullRequest":{"number":3,"files":null}}}`)
		r.wantError(t, tc.typ, `["repository","pullRequest","files"]`, tc.message)
		if t.Failed() {
			t.Logf("case %q", tc.name)
		}
	}
	// 100 is allowed, whatever the data holds, and the cap is per connection:
	// 100 nested in 100 is accepted. Three levels of 100 are over the node
	// limit (cost_test.go).
	f.ask("alice", files(`first: 100`)).want(t, `{"repository":{"pullRequest":{"number":3,"files":{"totalCount":2,"nodes":[{"path":"config.go"},{"path":"config_test.go"}]}}}}`)
	if r := f.ask("alice", `{ `+apiPRs+`(first: 100) { nodes { reviews(first: 100) { nodes { comments(first: 10) { totalCount } } } reviewThreads(first: 100) { nodes { comments(first: 10) { totalCount } } } commits(first: 100) { totalCount } } } } }`); len(r.Errors) != 0 {
		t.Errorf("100 at every level: %s", r.Raw)
	}
	// Only totalCount needs no page size.
	f.ask("alice", `{ `+api3+`{ files { totalCount } commits { totalCount } reviews { totalCount } reviewThreads { totalCount } comments { totalCount } } } }`).
		want(t, `{"repository":{"pullRequest":{"files":{"totalCount":2},"commits":{"totalCount":5},"reviews":{"totalCount":6},"reviewThreads":{"totalCount":4},"comments":{"totalCount":2}}}}`)
	// first: 0 is a page with nothing in it that knows there would have been more.
	f.ask("alice", `{ `+api3+`{ files(first: 0) { totalCount pageInfo { hasNextPage hasPreviousPage startCursor endCursor } nodes { path } } } } }`).
		want(t, `{"repository":{"pullRequest":{"files":{"totalCount":2,"pageInfo":{"hasNextPage":true,"hasPreviousPage":false,"startCursor":null,"endCursor":null},"nodes":[]}}}}`)
}

// Cursors that can't be read fail only the parts that need them (observed
// 2026-11-29 on files, commits, reviews and pullRequests): totalCount still
// answers, and edges is null with the error at its own path.
func TestCursorsAreDecodedLazily(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.ask("alice", `{ `+api3+`{ files(first: 1, after: "garbage!") { totalCount edges { cursor } } reviews(first: 1, after: "garbage") { totalCount edges { cursor } } } } }`)
	r.wantData(t, `{"repository":{"pullRequest":{"files":{"totalCount":2,"edges":null},"reviews":{"totalCount":6,"edges":null}}}}`)
	if len(r.Errors) != 2 {
		t.Fatalf("errors: %s", r.Raw)
	}
	for i, want := range []struct{ typ, path, message string }{
		{"", `["repository","pullRequest","files","edges"]`, `Invalid input: "garbage!"`},
		{"INVALID_CURSOR_ARGUMENTS", `["repository","pullRequest","reviews","edges"]`, "`garbage` does not appear to be a valid cursor."},
	} {
		e := r.Errors[i]
		if str(e["type"]) != want.typ || jsonString(t, e["path"]) != want.path || e["message"] != want.message || e["locations"] == nil {
			t.Errorf("error %d: %v, want %+v", i, e, want)
		}
	}
	// With only totalCount selected nothing reads the cursor.
	f.ask("alice", `{ `+apiPRs+`(first: 1, after: "garbage") { totalCount } } }`).want(t, `{"repository":{"pullRequests":{"totalCount":12}}}`)
	// A negative or text-valued position is invalid; zero and the padded form are not.
	for cursor, ok := range map[string]bool{"MA": true, "MQ==": true, "LTE": false, "YWJj": false} {
		r := f.ask("alice", fmt.Sprintf(`{ `+api3+`{ files(first: 1, after: %q) { nodes { path } } } } }`, cursor))
		if (len(r.Errors) == 0) != ok {
			t.Errorf("cursor %q: errors %v, want ok %v", cursor, r.Errors, ok)
		}
	}
	// A cursor of the wrong kind is refused as such, in either direction.
	files := f.ask("alice", `{ `+api3+`{ files(first: 1) { edges { cursor } } reviews(first: 1) { edges { cursor } } } } }`)
	fileCursor := str(lookup(files.Data, "repository", "pullRequest", "files", "edges", 0, "cursor"))
	reviewCursor := str(lookup(files.Data, "repository", "pullRequest", "reviews", "edges", 0, "cursor"))
	if fileCursor != "MQ" {
		t.Errorf("a file's cursor is its position: %q", fileCursor)
	}
	if r := f.ask("alice", fmt.Sprintf(`{ `+api3+`{ files(first: 1, after: %q) { edges { cursor } } } } }`, reviewCursor)); len(r.Errors) != 1 {
		t.Errorf("a review cursor on files: %s", r.Raw)
	}
	if r := f.ask("alice", fmt.Sprintf(`{ `+api3+`{ reviews(first: 1, after: %q) { edges { cursor } } } } }`, fileCursor)); len(r.Errors) != 1 || str(r.Errors[0]["type"]) != "INVALID_CURSOR_ARGUMENTS" {
		t.Errorf("a position on reviews: %s", r.Raw)
	}
}

// What the cursors look like (observed 2026-11-29): positions are the base64
// of "1", "2"; the keyed ones are cursor:v2: and a MessagePack array of the
// keys and the ID, three elements for a review.
func TestPullRequestCursorShapes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	decode := func(c string) string {
		raw, err := base64.URLEncoding.DecodeString(c)
		if err != nil {
			t.Fatalf("cursor %q: %v", c, err)
		}
		return string(raw)
	}
	r := f.ask("alice", `{ `+api3+`{
		labels(first: 1) { edges { cursor } } commits(first: 2) { edges { cursor } } files(first: 1) { edges { cursor } }
		comments(first: 1) { edges { cursor } } reviews(first: 1) { edges { cursor } } reviewThreads(first: 1) { edges { cursor node { comments(first: 1) { edges { cursor } } } } }
		reactions(first: 1) { edges { cursor } }
	} } }`)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	cursor := func(path ...any) string {
		return str(lookup(r.Data, append([]any{"repository", "pullRequest"}, path...)...))
	}
	if got := cursor("labels", "edges", 0, "cursor") + cursor("commits", "edges", 1, "cursor") + cursor("files", "edges", 0, "cursor"); got != "MQ"+"Mg"+"MQ" {
		t.Errorf("positions: %q", got)
	}
	for name, tc := range map[string]struct{ cursor, prefix string }{
		"comments":       {cursor("comments", "edges", 0, "cursor"), "cursor:v2:\x91"},
		"reactions":      {cursor("reactions", "edges", 0, "cursor"), "cursor:v2:\x91"},
		"reviews":        {cursor("reviews", "edges", 0, "cursor"), "cursor:v2:\x93\xb42025-04-22T14:00:00Z\xb42025-04-22T14:00:00Z"},
		"threads":        {cursor("reviewThreads", "edges", 0, "cursor"), "cursor:v2:\x92\xb42025-04-22T14:00:"},
		"thread comment": {cursor("reviewThreads", "edges", 0, "node", "comments", "edges", 0, "cursor"), "cursor:v2:\x92\xb42025-04-22T14:00:"},
	} {
		if got := decode(tc.cursor); !strings.HasPrefix(got, tc.prefix) {
			t.Errorf("%s cursor %q, want it to start %q", name, got, tc.prefix)
		}
	}
	// The pull requests of a repository: [id] by default, [time, id] ordered.
	r = f.ask("alice", `{ `+apiPRs+`(first: 1) { edges { cursor } } byTime: pullRequests(first: 1, orderBy: {field: UPDATED_AT, direction: DESC}) { edges { cursor } } } }`)
	if got := decode(str(lookup(r.Data, "repository", "pullRequests", "edges", 0, "cursor"))); !strings.HasPrefix(got, "cursor:v2:\x91") {
		t.Errorf("pullRequests: %q", got)
	}
	if got := decode(str(lookup(r.Data, "repository", "byTime", "edges", 0, "cursor"))); !strings.HasPrefix(got, "cursor:v2:\x92\xb4") {
		t.Errorf("pullRequests by time: %q", got)
	}
}

// A page of positions, and what moves when the list changes between pages:
// GitHub's files, commits and labels are positional, so a new first file
// shows the old first file again (observed behaviour copied: cursors "MQ",
// "Mg").
func TestPositionalPagingUnderChange(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	p := &pager{t: t, f: f, viewer: "alice", size: 1, key: "name", path: []any{"repository", "pullRequest", "labels"},
		field: `{ ` + api3 + `{ labels(%s) { totalCount nodes { name } pageInfo { hasNextPage endCursor } } } } }`}
	// Give the pull request a second and third label, created before "feature"
	// and after it: bug (42) is older than feature, docs (44) newer.
	f.append(`{"actor":"alice","type":"issue_labeled","payload":{"repo":"acme/api","number":3,"label":"docs"}}`)
	if got := p.next(); !slices.Equal(got, []string{"feature"}) || !p.hasNext || p.cursor != "MQ" {
		t.Fatalf("page 1: %v next %v cursor %q", got, p.hasNext, p.cursor)
	}
	// "bug" was created before "feature": it takes position 1, the rest move
	// down, and the next page after position 1 is "feature" again.
	f.append(`{"actor":"alice","type":"issue_labeled","payload":{"repo":"acme/api","number":3,"label":"bug"}}`)
	var rest []string
	for p.hasNext {
		rest = append(rest, p.next()...)
	}
	if want := []string{"feature", "docs"}; !slices.Equal(rest, want) || p.total != 3 {
		t.Errorf("the rest: %v total %v, want %v (feature twice over: a duplicate) and 3", rest, p.total, want)
	}
}

// pagerOf pages one of acme/api#3's connections, a node at a time, reading
// key from each node.
func pagerOf(t *testing.T, f *fixture, conn, key string) *pager {
	t.Helper()
	return &pager{t: t, f: f, viewer: "alice", size: 1, key: key, path: []any{"repository", "pullRequest", conn},
		field: `{ ` + api3 + `{ ` + conn + `(%s) { totalCount nodes { ` + key + ` } pageInfo { hasNextPage endCursor } } } } }`}
}

// drain reads the rest of the pager's pages after the first.
func drain(p *pager, first []string) []string {
	got := first
	for p.hasNext {
		got = append(got, p.next()...)
	}
	return got
}

// The keyed connections don't shift: a comment, review, thread, reply or
// reaction added between pages is read in its place, with nothing read twice
// or skipped.
func TestKeyedPagingUnderChange(t *testing.T) {
	t.Parallel()

	t.Run("comments", func(t *testing.T) {
		t.Parallel()
		f := newBase(t)
		p := pagerOf(t, f, "comments", "body")
		first := p.next()
		f.append(`{"actor":"erin","type":"issue_comment_posted","payload":{"repo":"acme/api","number":3,"body":"one more"}}`)
		got := drain(p, first)
		if len(got) != 3 || got[2] != "one more" || p.total != 3 {
			t.Errorf("comments %v total %v: want the new comment last, once", got, p.total)
		}
	})
	t.Run("reviews", func(t *testing.T) {
		t.Parallel()
		f := newBase(t)
		p := pagerOf(t, f, "reviews", "databaseId")
		first := p.next()
		f.append(`{"actor":"owen","type":"review_submitted","payload":{"repo":"acme/api","number":3,"state":"commented","body":"late"}}`)
		got := drain(p, first)
		if len(got) != 7 || p.total != 7 {
			t.Errorf("reviews %v total %v: want seven, once each", got, p.total)
		}
		if seen := map[string]bool{}; slices.ContainsFunc(got, func(s string) bool { dup := seen[s]; seen[s] = true; return dup }) {
			t.Errorf("a review was read twice: %v", got)
		}
	})
	t.Run("threads and a reply", func(t *testing.T) {
		t.Parallel()
		f := newBase(t)
		p := pagerOf(t, f, "reviewThreads", "id")
		first := p.next()
		f.append(`{"actor":"owen","type":"review_submitted","payload":{"repo":"acme/api","number":3,"state":"commented","comments":[{"path":"config_test.go","line":3,"body":"a new thread"}]}}`)
		got := drain(p, first)
		if len(got) != 5 || p.total != 5 {
			t.Errorf("threads %v total %v: want the new thread last, once", got, p.total)
		}
	})
	t.Run("reactions", func(t *testing.T) {
		t.Parallel()
		f := newBase(t)
		f.append(`{"actor":"owen","type":"reaction_added","payload":{"repo":"acme/api","number":3,"subject":"issue","content":"heart"}}`)
		p := pagerOf(t, f, "reactions", "content")
		first := p.next()
		f.append(`{"actor":"dana","type":"reaction_added","payload":{"repo":"acme/api","number":3,"subject":"issue","content":"rocket"}}`)
		got := drain(p, first)
		if !slices.Equal(got, []string{"EYES", "HEART", "ROCKET"}) || p.total != 3 {
			t.Errorf("reactions %v total %v", got, p.total)
		}
	})
}

// A nested connection under change: a reply arrives while a consumer is
// between pages of a thread's comments, and is read in its place.
func TestNestedPagingUnderChange(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const q = `{ ` + api3 + `{ reviewThreads(first: 1) { nodes { id comments(%s) { totalCount nodes { databaseId body } pageInfo { hasNextPage endCursor } } } } } } }`
	r := f.ask("alice", fmt.Sprintf(q, "first: 1"))
	conn := lookup(r.Data, "repository", "pullRequest", "reviewThreads", "nodes", 0, "comments")
	root := lookup(conn, "nodes", 0, "databaseId")
	cursor := str(lookup(conn, "pageInfo", "endCursor"))
	if num(lookup(conn, "totalCount")) != 2 || flag(lookup(conn, "pageInfo", "hasNextPage")) != true {
		t.Fatalf("the first thread has two comments: %s", r.Raw)
	}
	// A reply by someone else arrives while the consumer is between pages.
	f.append(fmt.Sprintf(`{"actor":"owen","type":"review_submitted","payload":{"repo":"acme/api","number":3,"state":"commented","comments":[{"reply_to":%v,"body":"third"}]}}`, int64(num(root))))
	r = f.ask("alice", fmt.Sprintf(q, fmt.Sprintf("first: 5, after: %q", cursor)))
	conn = lookup(r.Data, "repository", "pullRequest", "reviewThreads", "nodes", 0, "comments")
	if got := arr(lookup(conn, "nodes")); len(got) != 2 || lookup(got[1], "body") != "third" || num(lookup(conn, "totalCount")) != 3 {
		t.Errorf("the rest of the thread: %s", r.Raw)
	}
}

// syncQuery is the incremental sync of the card (docs/initial-brief.md).
const syncQuery = `query Sync($after: String) {
	repository(owner: "acme", name: "api") {
		pullRequests(first: 5, after: $after, orderBy: {field: UPDATED_AT, direction: DESC}) {
			pageInfo { hasNextPage endCursor }
			nodes {
				id databaseId number title state isDraft createdAt updatedAt closedAt mergedAt author { login } authorAssociation
				baseRefName headRefName headRefOid mergeable labels(first: 20) { nodes { name } } milestone { title }
				additions deletions changedFiles
				reviews(first: 100) { totalCount pageInfo { hasNextPage endCursor } nodes {
					id databaseId state body submittedAt author { login } authorAssociation commit { oid }
					comments(first: 100) { totalCount nodes { id databaseId path line originalLine diffHunk createdAt updatedAt replyTo { databaseId } } } } }
				comments(first: 100) { totalCount pageInfo { hasNextPage endCursor } nodes { id databaseId body createdAt updatedAt author { login } authorAssociation } }
				reviewThreads(first: 100) { totalCount pageInfo { hasNextPage endCursor } nodes {
					id isResolved isOutdated path line originalLine resolvedBy { login }
					comments(first: 100) { totalCount nodes { id databaseId body author { login } createdAt } } } }
				commits(first: 100) { totalCount pageInfo { hasNextPage endCursor } nodes { commit { oid message committedDate authoredDate author { name email date user { login } } committer { name date } parents(first: 10) { totalCount } } } }
				reactions(first: 100) { totalCount nodes { content createdAt user { login } } }
			}
		}
	}
}`

// syncSince reads pages of five until a pull request is not newer than since,
// as a consumer windowing on updatedAt does, and returns the numbers read and
// the newest updatedAt.
func syncSince(t *testing.T, f *fixture, since string) (numbers []float64, windowEnd string) {
	t.Helper()
	after := ""
	for {
		vars := map[string]any{"after": nil}
		if after != "" {
			vars["after"] = after
		}
		r := f.askVars("alice", syncQuery, vars)
		if len(r.Errors) != 0 {
			t.Fatalf("the sync query failed: %s", r.Raw)
		}
		conn := lookup(r.Data, "repository", "pullRequests")
		for _, n := range arr(lookup(conn, "nodes")) {
			updated := str(lookup(n, "updatedAt"))
			if updated <= since {
				return numbers, windowEnd
			}
			if windowEnd == "" {
				windowEnd = updated
			}
			numbers = append(numbers, num(lookup(n, "number")))
		}
		if !flag(lookup(conn, "pageInfo", "hasNextPage")) {
			return numbers, windowEnd
		}
		after = str(lookup(conn, "pageInfo", "endCursor"))
	}
}

// The card's realistic incremental sync (docs/initial-brief.md): pull requests
// ordered by update time, newest first, read until one is older than the last
// run, each with its reviews, comments, review threads and commits. Run twice,
// with events between, the second run finds exactly what changed.
func TestIncrementalSyncQuery(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	all, mark := syncSince(t, f, "")
	if len(all) != 12 || mark == "" {
		t.Fatalf("the first run read %v (newest %q), want all twelve", all, mark)
	}
	// Three things happen: a comment, an approval and a push.
	f.append(`{"actor":"erin","type":"issue_comment_posted","payload":{"repo":"acme/api","number":8,"body":"late question"}}
{"actor":"bob","type":"review_submitted","payload":{"repo":"acme/api","number":11,"state":"approved","body":"ship it"}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"request-logging","commits":[{"message":"Log the status too","files":[{"path":"logging_status.go","content":"package api\n"}]}]}}`)
	changed, _ := syncSince(t, f, mark)
	slices.Sort(changed)
	if want := []float64{7, 8, 11}; !slices.Equal(changed, want) {
		t.Errorf("the second run read %v, want %v", changed, want)
	}
	// Nothing happens: nothing is read.
	_, mark = syncSince(t, f, "")
	if again, _ := syncSince(t, f, mark); len(again) != 0 {
		t.Errorf("an idle run read %v", again)
	}
}

// Visibility: a pull request is visible exactly when its repository is, by
// every route, for every viewer, and the answer for a hidden one is the one
// for a missing one (docs/domain-pull-requests.md "Visibility").
func TestPullRequestVisibilityFollowsTheRepository(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repos := []struct{ owner, name string }{{"acme", "api"}, {"acme", "ops"}, {"acme", "billing"}, {"frank", "dotfiles"}, {"frank", "notes"}}
	// The node ID of the first pull request of each repository, as its owner sees it.
	nodeIDs := map[string]string{}
	for _, repo := range repos {
		viewer := "owen"
		if repo.owner == "frank" {
			viewer = "frank"
		}
		r := f.ask(viewer, fmt.Sprintf(`{ repository(owner: %q, name: %q) { pullRequest(number: 1) { id reviews(first: 1) { nodes { id } } comments(first: 1) { nodes { id } } reviewThreads(first: 1) { nodes { id } } } } }`, repo.owner, repo.name))
		if len(r.Errors) != 0 {
			t.Fatal(r.Raw)
		}
		nodeIDs[repo.owner+"/"+repo.name] = str(lookup(r.Data, "repository", "pullRequest", "id"))
	}
	for _, v := range []string{"owen", "alice", "bob", "dana", "dave", "erin", "carol", "frank", world.AppBot} {
		for _, repo := range repos {
			full := repo.owner + "/" + repo.name
			visible := f.ask(v, fmt.Sprintf(`{ repository(owner: %q, name: %q) { name } }`, repo.owner, repo.name)).Data
			seen := obj(lookup(visible, "repository")) != nil
			r := f.ask(v, fmt.Sprintf(`{ repository(owner: %q, name: %q) { pullRequests(first: 1) { totalCount } pullRequest(number: 1) { number } } }`, repo.owner, repo.name))
			if seen {
				if len(r.Errors) != 0 || num(lookup(r.Data, "repository", "pullRequests", "totalCount")) < 1 || lookup(r.Data, "repository", "pullRequest", "number") != 1.0 {
					t.Errorf("%s can read %s but not its pull requests: %s", v, full, r.Raw)
				}
			} else {
				r.wantData(t, `{"repository":null}`)
				r.wantError(t, "NOT_FOUND", `["repository"]`, fmt.Sprintf("Could not resolve to a Repository with the name '%s'.", full))
			}
			// By node ID: found when the repository is visible, and otherwise
			// the same NOT_FOUND as for a missing node.
			id := nodeIDs[full]
			n := f.ask(v, fmt.Sprintf(`{ node(id: %q) { __typename ... on PullRequest { number repository { nameWithOwner } } } }`, id))
			if seen {
				if len(n.Errors) != 0 || lookup(n.Data, "node", "__typename") != "PullRequest" || lookup(n.Data, "node", "repository", "nameWithOwner") != full {
					t.Errorf("%s: node(%s) of a visible pull request: %s", v, id, n.Raw)
				}
				continue
			}
			n.wantData(t, `{"node":null}`)
			n.wantError(t, "NOT_FOUND", `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", id))
		}
	}
}

// node and nodes find a pull request and what is on it, and the children
// answer from their own IDs with the same visibility.
func TestPullRequestNodes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.ask("alice", `{ `+api3+`{ id number
		comments(first: 1) { nodes { id } } reviews(first: 1) { nodes { id } } reviewThreads(first: 1) { nodes { id comments(first: 1) { nodes { id } } } }
		labels(first: 1) { nodes { id } } } } }`)
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	pr := obj(lookup(r.Data, "repository", "pullRequest"))
	ids := map[string]string{
		"PullRequest": str(pr["id"]), "IssueComment": str(lookup(pr, "comments", "nodes", 0, "id")), "PullRequestReview": str(lookup(pr, "reviews", "nodes", 0, "id")),
		"PullRequestReviewThread": str(lookup(pr, "reviewThreads", "nodes", 0, "id")), "PullRequestReviewComment": str(lookup(pr, "reviewThreads", "nodes", 0, "comments", "nodes", 0, "id")),
	}
	for typ, id := range ids {
		if id == "" {
			t.Fatalf("no ID for %s: %s", typ, r.Raw)
		}
		n := f.ask("alice", fmt.Sprintf(`{ node(id: %q) { __typename id ... on PullRequest { number } ... on IssueComment { c: pullRequest { number } } ... on PullRequestReview { r: pullRequest { number } } ... on PullRequestReviewThread { t: pullRequest { number } } ... on PullRequestReviewComment { rc: pullRequest { number } } } }`, id))
		if len(n.Errors) != 0 || lookup(n.Data, "node", "__typename") != typ || lookup(n.Data, "node", "id") != id {
			t.Errorf("node(%s): %s", id, n.Raw)
			continue
		}
		got := lookup(n.Data, "node", "number")
		if alias := map[string]string{"IssueComment": "c", "PullRequestReview": "r", "PullRequestReviewThread": "t", "PullRequestReviewComment": "rc"}[typ]; alias != "" {
			got = lookup(n.Data, "node", alias, "number")
		}
		if got != 3.0 {
			t.Errorf("%s resolves to pull request %v, want 3", typ, got)
		}
		// The same ID, to someone who can't see the repository, is NOT_FOUND.
		hidden := f.ask("erin", fmt.Sprintf(`{ node(id: %q) { id } }`, id))
		if len(hidden.Errors) != 0 {
			t.Errorf("erin can see a public repository's %s: %s", typ, hidden.Raw)
		}
	}
	// nodes: each in its place, a missing one null with the error at its index.
	missing := "PR_kwDOAAAAAAAAAAEAAQ"
	both := f.ask("alice", fmt.Sprintf(`{ nodes(ids: [%q, %q]) { __typename } }`, ids["PullRequest"], missing))
	both.wantData(t, `{"nodes":[{"__typename":"PullRequest"},null]}`)
	if len(both.Errors) != 1 || str(both.Errors[0]["type"]) != "NOT_FOUND" || jsonString(t, both.Errors[0]["path"]) != `["nodes",1]` {
		t.Errorf("nodes: %s", both.Raw)
	}
	// An ID of a kind the twin knows and doesn't resolve says so.
	f.ask("alice", `{ node(id: "REA_lAHODKw3uc6MOSf5zgvJZPU") { id } }`).
		wantError(t, "NOT_IMPLEMENTED", `["node"]`, "not implemented: node(id:) of a REA")
	// A PR ID with the wrong repository in it is not found.
	r = f.ask("alice", `{ node(id: "`+strings.Replace(ids["PullRequest"], "PR_", "PRR_", 1)+`") { id } }`)
	if len(r.Errors) != 1 {
		t.Errorf("a pull request's ID under a review's prefix: %s", r.Raw)
	}
}

// reviewDecision is what the projection's reviews system computed: under
// acme/api's rule, api#3's approval went stale and dana's doesn't count;
// without a rule, bob's approval of ops#2 is the verdict and billing#1's
// comments leave it null. mergeable is the twin's test merge's (card 031).
func TestReviewDecisionAndMergeability(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.ask("alice", `{ repository(owner: "acme", name: "ops") { pullRequest(number: 2) { reviewDecision mergeable } } }`).
		want(t, `{"repository":{"pullRequest":{"reviewDecision":"APPROVED","mergeable":"MERGEABLE"}}}`)
	f.ask("alice", `{ repository(owner: "acme", name: "billing") { pullRequest(number: 1) { reviewDecision } } }`).
		want(t, `{"repository":{"pullRequest":{"reviewDecision":null}}}`)
	f.ask("alice", `{ `+api3+`{ number reviewDecision } } }`).
		want(t, `{"repository":{"pullRequest":{"number":3,"reviewDecision":"REVIEW_REQUIRED"}}}`)
	f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 5) { reviewDecision } } }`).
		want(t, `{"repository":{"pullRequest":{"reviewDecision":"CHANGES_REQUESTED"}}}`)
}

// mergeStateStatus follows mergeable, the base's rule and reviewDecision
// (prproj.Pull.MergeState).
func TestMergeStateStatus(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, tc := range []struct{ repo, number, want string }{
		{"ops", "2", "CLEAN"},   // approved under a rule
		{"api", "3", "BLOCKED"}, // review required
		{"api", "5", "BLOCKED"}, // closed: keeps its last value (observed)
		{"api", "7", "BLOCKED"}, // no approval yet
	} {
		f.ask("alice", `{ repository(owner: "acme", name: "`+tc.repo+`") { pullRequest(number: `+tc.number+`) { mergeStateStatus } } }`).
			want(t, `{"repository":{"pullRequest":{"mergeStateStatus":"`+tc.want+`"}}}`)
	}
}

// potentialMergeCommit is the twin's test merge (card 031): parents the base's
// tip and the head, and null for a merged pull request.
func TestPotentialMergeCommit(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.ask("alice", `{ repository(owner: "acme", name: "ops") { pullRequest(number: 2) {
		mergeable headRefOid potentialMergeCommit { oid message parents(first: 2) { nodes { oid } } } } } }`)
	type commit struct {
		Oid     string `json:"oid"`
		Message string `json:"message"`
		Parents struct {
			Nodes []struct {
				Oid string `json:"oid"`
			} `json:"nodes"`
		} `json:"parents"`
	}
	var got struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					Mergeable            string  `json:"mergeable"`
					HeadRefOid           string  `json:"headRefOid"`
					PotentialMergeCommit *commit `json:"potentialMergeCommit"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.Raw), &got); err != nil || len(r.Errors) != 0 {
		t.Fatalf("%v: %s", err, r.Raw)
	}
	pr := got.Data.Repository.PullRequest
	pmc := pr.PotentialMergeCommit
	if pr.Mergeable != "MERGEABLE" || pmc == nil {
		t.Fatalf("a mergeable pull request has a potentialMergeCommit: %s", r.Raw)
	}
	if ps := pmc.Parents.Nodes; len(ps) != 2 || ps[1].Oid != pr.HeadRefOid {
		t.Errorf("parents %v, want the base's tip and the head %s", ps, pr.HeadRefOid)
	}
	if !strings.HasPrefix(pmc.Message, "Merge "+pr.HeadRefOid+" into ") {
		t.Errorf("message %q", pmc.Message)
	}
	f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 1) { potentialMergeCommit { oid } } } }`).
		want(t, `{"repository":{"pullRequest":{"potentialMergeCommit":null}}}`)
}

// latestReviews and latestOpinionatedReviews (prproj.LatestReviews), and the
// edit and publish times of reviews and comments.
func TestLatestReviewsAndEdits(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	q := `{ ` + api3 + `{ totalCommentsCount lastEditedAt
		latestReviews(first: 10) { totalCount nodes { author { login } state } }
		latestOpinionatedReviews(first: 10) { nodes { author { login } state } }
		reviews(first: 1) { nodes { publishedAt createdAt lastEditedAt } }
		comments(first: 1) { nodes { publishedAt createdAt lastEditedAt } } } } }`
	// bob's change request was dismissed: it is his latest review, so it is
	// listed, as DISMISSED, and he has no opinion left standing.
	f.ask("alice", q).want(t, `{"repository":{"pullRequest":{"totalCommentsCount":10,"lastEditedAt":null,
		"latestReviews":{"totalCount":3,"nodes":[{"author":{"login":"dana"},"state":"APPROVED"},{"author":{"login":"bob"},"state":"DISMISSED"},{"author":{"login":"acme-reader"},"state":"COMMENTED"}]},
		"latestOpinionatedReviews":{"nodes":[{"author":{"login":"dana"},"state":"APPROVED"}]},
		"reviews":{"nodes":[{"publishedAt":"2025-04-22T14:00:00Z","createdAt":"2025-04-22T14:00:00Z","lastEditedAt":null}]},
		"comments":{"nodes":[{"publishedAt":"2025-04-22T14:30:00Z","createdAt":"2025-04-22T14:30:00Z","lastEditedAt":null}]}}}}`)
	// dana has no write on api (why #3 still needs a review), so writersOnly
	// leaves her out.
	f.ask("alice", `{ `+api3+`{ latestOpinionatedReviews(first: 10, writersOnly: true) { totalCount } } } }`).
		want(t, `{"repository":{"pullRequest":{"latestOpinionatedReviews":{"totalCount":0}}}}`)
	f.ask("alice", `{ repository(owner: "acme", name: "ops") { pullRequest(number: 2) { latestOpinionatedReviews(first: 10, writersOnly: true) { nodes { state } } } } }`).
		want(t, `{"repository":{"pullRequest":{"latestOpinionatedReviews":{"nodes":[{"state":"APPROVED"}]}}}}`)

	// An edit sets lastEditedAt; a title edit doesn't, a body edit does.
	ids := f.ask("alice", `{ `+api3+`{ reviews(first: 1) { nodes { databaseId author { login } } } comments(first: 1) { nodes { databaseId author { login } } } } } }`)
	node := func(conn string) (string, string) {
		n := lookup(ids.Data, "repository", "pullRequest", conn, "nodes", 0)
		return jsonString(t, lookup(n, "databaseId")), str(lookup(n, "author", "login"))
	}
	rid, rby := node("reviews")
	cid, cby := node("comments")
	f.append(`{"actor":"alice","type":"pr_edited","payload":{"repo":"acme/api","number":3,"title":"Renamed"}}`)
	if r := f.ask("alice", `{ `+api3+`{ lastEditedAt } } }`); !strings.Contains(r.Raw, `"lastEditedAt":null`) {
		t.Errorf("a title edit set lastEditedAt: %s", r.Raw)
	}
	f.append(`{"actor":"alice","type":"pr_edited","payload":{"repo":"acme/api","number":3,"body":"New body."}}
{"actor":"` + rby + `","type":"review_edited","payload":{"repo":"acme/api","number":3,"review":` + rid + `,"body":"Edited."}}
{"actor":"` + cby + `","type":"issue_comment_edited","payload":{"repo":"acme/api","number":3,"comment":` + cid + `,"body":"Edited."}}`)
	r := f.ask("alice", `{ `+api3+`{ lastEditedAt reviews(first: 1) { nodes { body lastEditedAt } } comments(first: 1) { nodes { lastEditedAt } } } } }`)
	if len(r.Errors) != 0 || strings.Contains(r.Raw, "null") || !strings.Contains(r.Raw, `"body":"Edited."`) {
		t.Errorf("after the edits: %s", r.Raw)
	}
}

// Fields and arguments the twin doesn't serve say so, by name.
func TestPullRequestNotImplemented(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, tc := range []struct{ name, query, path, message string }{
		{"timelineItems", `{ ` + api3 + `{ timelineItems(first: 1) { totalCount } } } }`, `["repository","pullRequest","timelineItems"]`, "not implemented: PullRequest.timelineItems"},
		{"viewerCanClose", `{ ` + api3 + `{ viewerCanClose } } }`, `["repository","pullRequest","viewerCanClose"]`, "not implemented: PullRequest.viewerCanClose"},
		{"file viewer state", `{ ` + api3 + `{ files(first: 1) { nodes { viewerViewedState } } } } }`, `["repository","pullRequest","files","nodes",0,"viewerViewedState"]`, "not implemented: PullRequestChangedFile.viewerViewedState"},
		{"a commit's checks", `{ ` + api3 + `{ commits(first: 1) { nodes { commit { statusCheckRollup { state } } } } } } }`, `["repository","pullRequest","commits","nodes",0,"commit","statusCheckRollup"]`, "not implemented: Commit.statusCheckRollup"},
		{"the users of a group", `{ ` + api3 + `{ reactionGroups { users(first: 1) { nodes { login } } } } } }`, `["repository","pullRequest","reactionGroups",0,"users","nodes"]`, "not implemented: ReactingUserConnection.nodes"},
		{"ordering labels by issue count", `{ ` + api3 + `{ labels(first: 1, orderBy: {field: ISSUE_COUNT, direction: ASC}) { totalCount } } } }`, `["repository","pullRequest","labels"]`, "not implemented: PullRequest.labels(orderBy: ISSUE_COUNT)"},
		{"skipping comments", `{ ` + api3 + `{ reviewThreads(first: 1) { nodes { comments(first: 1, skip: 1) { totalCount } } } } } }`, `["repository","pullRequest","reviewThreads","nodes",0,"comments"]`, "not implemented: PullRequestReviewThread.comments(skip)"},
	} {
		r := f.ask("alice", tc.query)
		found := false
		for _, e := range r.Errors {
			if str(e["type"]) == "NOT_IMPLEMENTED" && jsonString(t, e["path"]) == tc.path && e["message"] == tc.message {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want NOT_IMPLEMENTED at %s (%q), got %s", tc.name, tc.path, tc.message, r.Raw)
		}
	}
}

// What is true of every pull request the model can produce is derived in one
// place (convert_pr.go), and this test fails when the model grows a cause
// that could make it false.
func TestPullRequestConstants(t *testing.T) {
	t.Parallel()
	forbidden := map[string]string{
		"Default": "a default label: Label.isDefault", "IsDefault": "a default label: Label.isDefault",
		"StartSide": "a start side of its own: startDiffSide",
	}
	for _, payload := range prPayloads() {
		for _, field := range payload.fields {
			if why, bad := forbidden[field]; bad {
				t.Errorf("event %s has a %s field, which is %s: make the constant in convert_pr.go read the projection", payload.typ, field, why)
			}
		}
	}
	// And the constants are what the base world shows.
	f := newBase(t)
	f.ask("alice", `{ `+api3+`{ labels(first: 5) { nodes { isDefault } } reviewThreads(first: 10) { nodes { subjectType } } } } }`).
		want(t, `{"repository":{"pullRequest":{"labels":{"nodes":[{"isDefault":false}]},"reviewThreads":{"nodes":[{"subjectType":"LINE"},{"subjectType":"LINE"},{"subjectType":"LINE"},{"subjectType":"LINE"}]}}}}`)
}

func TestHeadlines(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Add a thing":                 "Add a thing",
		"Add a thing\n\nand the body": "Add a thing",
		"":                            "",
		"Merge pull request #9595 from cli/bdehamer/attest-verify-test-custom-flags": "Merge pull request #9595 from cli/bdehamer/attest-verify-test-custom-…",
		strings.Repeat("x", 70): strings.Repeat("x", 70),
		strings.Repeat("é", 71): strings.Repeat("é", 69) + "…",
	} {
		if got := headline(in); got != want {
			t.Errorf("headline(%q) = %q, want %q", in, got, want)
		}
	}
}

// A moved file is RENAMED at its new path (observed on github/docs,
// 2026-12-01), and a binary file counts no lines.
func TestPullFilesRenamedAndBinary(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"main","commits":[{"message":"Add notes","files":[{"path":"notes.txt","content":"one\ntwo\nthree\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"move-notes","from":"main","commits":[{"message":"Move the notes","files":[{"path":"notes.txt","delete":true},{"path":"docs/notes.txt","content":"one\ntwo\nthree\nfour\n"},{"path":"logo.png","content_base64":"iVBORw0KGgoAAAAA"}]}]}}
{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"Move the notes","base":"main","head":"move-notes"}}`)
	f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 15) { changedFiles files(first: 10) { totalCount nodes { path changeType additions deletions } } } } }`).
		wantData(t, `{"repository":{"pullRequest":{"changedFiles":2,"files":{"totalCount":2,"nodes":[
			{"path":"docs/notes.txt","changeType":"RENAMED","additions":1,"deletions":0},
			{"path":"logo.png","changeType":"ADDED","additions":0,"deletions":0}]}}}}`)
}
