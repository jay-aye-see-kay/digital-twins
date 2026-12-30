package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// Card 097: sub-issues, dependencies and pins, on the base world's acme/api:
// #13 (erin's, closed late) and #14 (dana's) are plain issues, ops#4 is in
// the private repository; alice has write, dana only reads, erin is outside
// acme.

func newIssue(t *testing.T, f *fixture, title string) (id string, number int) {
	t.Helper()
	repo := str(obj(obj(f.ask("alice", `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])
	r := f.ask("alice", fmt.Sprintf(`mutation { createIssue(input: {repositoryId: %q, title: %q}) { issue { id number } } }`, repo, title))
	is := obj(obj(obj(r.Data)["createIssue"])["issue"])
	return str(is["id"]), int(is["number"].(float64)) //nolint:forcetypeassert // a JSON number
}

func TestSubIssueMutations(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	parent, parentNumber := newIssue(t, f, "Epic")
	a, b, ops := issueID(t, f, "api", 13), issueID(t, f, "api", 14), issueID(t, f, "ops", 4)
	const payload = `issue { number subIssuesSummary { total completed percentCompleted } subIssues(first: 10) { totalCount nodes { number } } } subIssue { number parent { number } }`
	add := func(who, sub string) reply {
		return f.ask(who, fmt.Sprintf(`mutation { addSubIssue(input: {issueId: %q, subIssueId: %q}) { %s } }`, parent, sub, payload))
	}
	// #13 is closed, so it counts as completed (captured: 100); the payload
	// reads the parent and the sub-issue after it.
	add("alice", a).wantData(t, fmt.Sprintf(`{"addSubIssue":{"issue":{"number":%d,"subIssuesSummary":{"total":1,"completed":1,"percentCompleted":100},"subIssues":{"totalCount":1,"nodes":[{"number":13}]}},"subIssue":{"number":13,"parent":{"number":%d}}}}`, parentNumber, parentNumber))
	add("alice", b)
	add("alice", ops)
	// In the order they were added, in another repository too; a reader who
	// can't see ops lists two; reprioritising before or after another.
	const list = `subIssues(first: 10) { nodes { number } }`
	read := func(who string) reply {
		return f.ask(who, fmt.Sprintf(`{ node(id: %q) { ... on Issue { %s subIssuesSummary { total } } } }`, parent, list))
	}
	read("alice").wantData(t, `{"node":{"subIssues":{"nodes":[{"number":13},{"number":14},{"number":4}]},"subIssuesSummary":{"total":3}}}`)
	read("erin").wantData(t, `{"node":{"subIssues":{"nodes":[{"number":13},{"number":14}]},"subIssuesSummary":{"total":3}}}`)
	f.ask("alice", fmt.Sprintf(`mutation { reprioritizeSubIssue(input: {issueId: %q, subIssueId: %q, beforeId: %q}) { issue { %s } } }`, parent, ops, a, list)).
		wantData(t, `{"reprioritizeSubIssue":{"issue":{"subIssues":{"nodes":[{"number":4},{"number":13},{"number":14}]}}}}`)
	f.ask("alice", fmt.Sprintf(`mutation { reprioritizeSubIssue(input: {issueId: %q, subIssueId: %q, afterId: %q}) { issue { %s } } }`, parent, ops, b, list)).
		wantData(t, `{"reprioritizeSubIssue":{"issue":{"subIssues":{"nodes":[{"number":13},{"number":14},{"number":4}]}}}}`)
	// The same twice, or one that has a parent, is VALIDATION with a null
	// payload (captured: 102); replaceParent moves it.
	other, _ := newIssue(t, f, "Another epic")
	dup := "Failed to add sub-issue #13 to parent #%d. Issue may not contain duplicate sub-issues and Sub issue may only have one parent"
	twintest.WantNoWrite(t, f.tw, func() {
		add("alice", a).wantError(t, "VALIDATION", `["addSubIssue"]`, fmt.Sprintf(dup, parentNumber))
		f.ask("alice", fmt.Sprintf(`mutation { addSubIssue(input: {issueId: %q, subIssueId: %q}) { clientMutationId } }`, other, a)).
			wantError(t, "VALIDATION", `["addSubIssue"]`, fmt.Sprintf(dup, parentNumber+1))
		// Someone who can't change the parent is FORBIDDEN (captured: 104), an
		// ID that isn't an issue NOT_FOUND, a subIssueUrl not implemented.
		add("dana", b).wantError(t, "FORBIDDEN", `["addSubIssue"]`, "dana does not have the correct permissions to execute `AddSubIssue`")
		add("alice", "nope").wantError(t, "NOT_FOUND", `["addSubIssue"]`, "Could not resolve to a node with the global id of 'nope'")
		f.ask("alice", fmt.Sprintf(`mutation { addSubIssue(input: {issueId: %q, subIssueUrl: "x"}) { clientMutationId } }`, parent)).
			wantError(t, "NOT_IMPLEMENTED", `["addSubIssue"]`, "not implemented: Mutation.addSubIssue without subIssueId")
		// A cycle isn't implemented.
		f.ask("alice", fmt.Sprintf(`mutation { addSubIssue(input: {issueId: %q, subIssueId: %q}) { clientMutationId } }`, a, parent)).
			wantError(t, "NOT_IMPLEMENTED", `["addSubIssue"]`, "not implemented: Mutation.addSubIssue with what the twin refuses (a cycle, a limit, other owners)")
	})
	f.ask("alice", fmt.Sprintf(`mutation { addSubIssue(input: {issueId: %q, subIssueId: %q, replaceParent: true}) { subIssue { parent { number } } } }`, other, a)).
		wantData(t, fmt.Sprintf(`{"addSubIssue":{"subIssue":{"parent":{"number":%d}}}}`, parentNumber+1))
	// Removed: the payload is after it (captured: 105).
	f.ask("alice", fmt.Sprintf(`mutation { removeSubIssue(input: {issueId: %q, subIssueId: %q}) { issue { subIssuesSummary { total } } subIssue { parent { number } } } }`, parent, b)).
		wantData(t, `{"removeSubIssue":{"issue":{"subIssuesSummary":{"total":1}},"subIssue":{"parent":null}}}`)
}

func TestDependencyMutations(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	a, b := issueID(t, f, "api", 13), issueID(t, f, "api", 14)
	// 14 is blocked by 13 (captured: 107), and both read back; 13 is closed,
	// so it isn't among the open blockers.
	f.ask("alice", fmt.Sprintf(`mutation { addBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { issue { number blockedBy(first: 5) { nodes { number } } issueDependenciesSummary { blockedBy totalBlockedBy blocking totalBlocking } }
		blockingIssue { number blocking(first: 5) { nodes { number } } issueDependenciesSummary { blockedBy totalBlockedBy blocking totalBlocking } } } }`, b, a)).
		wantData(t, `{"addBlockedBy":{"issue":{"number":14,"blockedBy":{"nodes":[{"number":13}]},"issueDependenciesSummary":{"blockedBy":0,"totalBlockedBy":1,"blocking":0,"totalBlocking":0}},
		"blockingIssue":{"number":13,"blocking":{"nodes":[{"number":14}]},"issueDependenciesSummary":{"blockedBy":0,"totalBlockedBy":0,"blocking":1,"totalBlocking":1}}}}`)
	// The same twice is VALIDATION (captured: 108); a reader is FORBIDDEN.
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask("alice", fmt.Sprintf(`mutation { addBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { clientMutationId } }`, b, a)).
			wantError(t, "VALIDATION", `["addBlockedBy"]`, "An error occurred while adding the blocking issue to the issue. Validation failed: Target issue has already been taken")
		f.ask("dana", fmt.Sprintf(`mutation { addBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { clientMutationId } }`, a, b)).
			wantError(t, "FORBIDDEN", `["addBlockedBy"]`, "dana does not have the correct permissions to execute `AddBlockedBy`")
		// A cycle isn't implemented.
		f.ask("alice", fmt.Sprintf(`mutation { addBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { clientMutationId } }`, a, b)).
			wantError(t, "NOT_IMPLEMENTED", `["addBlockedBy"]`, "not implemented: Mutation.addBlockedBy with what the twin refuses (a cycle, a limit, other owners)")
	})
	// Ordered by when added, newest first unless asked otherwise.
	c, _ := newIssue(t, f, "Third")
	f.ask("alice", fmt.Sprintf(`mutation { addBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { clientMutationId } }`, b, c))
	const blockers = `{ node(id: %q) { ... on Issue { newest: blockedBy(first: 5) { nodes { number } } oldest: blockedBy(first: 5, orderBy: {field: DEPENDENCY_ADDED_AT, direction: ASC}) { nodes { number } totalCount } } } }`
	f.ask("alice", fmt.Sprintf(blockers, b)).wantData(t, `{"node":{"newest":{"nodes":[{"number":15},{"number":13}]},"oldest":{"nodes":[{"number":13},{"number":15}],"totalCount":2}}}`)
	// Taken off (captured: 109); one that isn't there changes nothing.
	f.ask("alice", fmt.Sprintf(`mutation { removeBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { issue { number blockedBy(first: 5) { totalCount } } } }`, b, a)).
		wantData(t, `{"removeBlockedBy":{"issue":{"number":14,"blockedBy":{"totalCount":1}}}}`)
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask("alice", fmt.Sprintf(`mutation { removeBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { clientMutationId } }`, b, a)).wantData(t, `{"removeBlockedBy":{"clientMutationId":null}}`)
	})
}

func TestPinnedIssues(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	a, b := issueID(t, f, "api", 13), issueID(t, f, "api", 14)
	// Pinned and unpinned (captured: 110, 111); the unpin answers the pinned
	// issue's ID.
	f.ask("alice", fmt.Sprintf(`mutation { pinIssue(input: {issueId: %q}) { issue { number isPinned } } }`, a)).
		wantData(t, `{"pinIssue":{"issue":{"number":13,"isPinned":true}}}`)
	f.ask("alice", fmt.Sprintf(`mutation { pinIssue(input: {issueId: %q}) { issue { number } } }`, b))
	const pinned = `{ repository(owner: "acme", name: "api") { pinnedIssues(first: 5) { totalCount nodes { id databaseId issue { number } pinnedBy { login } repository { nameWithOwner } } edges { cursor node { issue { number } } } } } }`
	r := f.ask("erin", pinned)
	if r.Errors != nil {
		t.Fatalf("%s", r.Raw)
	}
	pins := obj(obj(obj(r.Data)["repository"])["pinnedIssues"])
	nodes := arr(pins["nodes"])
	if pins["totalCount"] != float64(2) || len(nodes) != 2 || obj(obj(nodes[0])["issue"])["number"] != float64(13) || obj(obj(nodes[1])["issue"])["number"] != float64(14) ||
		obj(obj(nodes[0])["pinnedBy"])["login"] != "alice" || obj(obj(nodes[0])["repository"])["nameWithOwner"] != "acme/api" || len(arr(pins["edges"])) != 2 {
		t.Errorf("pinned issues: %v", pins)
	}
	id := str(obj(nodes[0])["id"])
	r = f.ask("alice", fmt.Sprintf(`mutation { unpinIssue(input: {issueId: %q}) { id issue { isPinned } } }`, a))
	if got := obj(obj(r.Data)["unpinIssue"]); got["id"] != id || obj(got["issue"])["isPinned"] != false {
		t.Errorf("unpin: %v", got)
	}
	// Pinning the pinned or unpinning the unpinned changes nothing
	// (believed); a reader is FORBIDDEN (captured: 112); a fourth pin isn't
	// implemented.
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask("alice", fmt.Sprintf(`mutation { pinIssue(input: {issueId: %q}) { issue { isPinned } } }`, b)).wantData(t, `{"pinIssue":{"issue":{"isPinned":true}}}`)
		f.ask("alice", fmt.Sprintf(`mutation { unpinIssue(input: {issueId: %q}) { id issue { isPinned } } }`, a)).wantData(t, `{"unpinIssue":{"id":null,"issue":{"isPinned":false}}}`)
		f.ask("dana", fmt.Sprintf(`mutation { pinIssue(input: {issueId: %q}) { clientMutationId } }`, a)).
			wantError(t, "FORBIDDEN", `["pinIssue"]`, "dana does not have the correct permissions to execute `PinIssue`")
	})
	for _, title := range []string{"Two", "Three"} {
		id, _ := newIssue(t, f, title)
		f.ask("alice", fmt.Sprintf(`mutation { pinIssue(input: {issueId: %q}) { clientMutationId } }`, id))
	}
	twintest.WantNoWrite(t, f.tw, func() {
		f.ask("alice", fmt.Sprintf(`mutation { pinIssue(input: {issueId: %q}) { clientMutationId } }`, a)).
			wantError(t, "NOT_IMPLEMENTED", `["pinIssue"]`, "not implemented: Mutation.pinIssue with a fourth pinned issue")
	})
}
