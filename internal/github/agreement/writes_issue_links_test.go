package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// linkWorld is what the two halves of card 097's writes test share: the
// issue writer, who is compared, and the issues the links are made between.
type linkWorld struct {
	t   *testing.T
	w   *issueWriter
	who []string
}

func (lw linkWorld) agree(subjects ...string) {
	lw.t.Helper()
	for _, s := range subjects {
		for _, name := range []string{"issue", "issue sub-issues", "issue blocked by", "issue blocking"} {
			entityAgrees(lw.t, lw.w.en, entityNamed(lw.t, name), s, lw.who...)
		}
	}
}

// open creates a plain issue and returns its subject, number and database ID.
func (lw linkWorld) open(title string) (subject string, number, id any) {
	is := lw.w.send("create "+title, http.MethodPost, "/repos/acme/api/issues", fmt.Sprintf(`{"title":%q}`, title), http.StatusCreated)
	return fmt.Sprintf("acme/api#%v", is["number"]), is["number"], is["id"]
}

func issuePath(n any) string { return fmt.Sprintf("/repos/acme/api/issues/%v", n) }

// TestSubIssueWritesReadBackAcrossAPIs (card 097): REST's sub-issue and
// dependency writes, and GraphQL's seven mutations, read back the same
// through both APIs: an issue's sub-issues, what blocks it and what it
// blocks (the lists), its summaries, a sub-issue's parent, and the pins,
// as the owner, a writer, a reader, someone outside the organisation and
// anonymously.
func TestSubIssueWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	lw := linkWorld{t: t, w: newIssueWriter(t), who: []string{"owen", "alice", "dana", "erin", ""}}
	parent, parentNumber, _ := lw.open("Parent")
	first, _, firstID := lw.open("First")
	second, _, secondID := lw.open("Second")
	third, _, _ := lw.open("Third")
	lw.agree(parent, first)
	lw.restSubIssues(parent, first, second, parentNumber, firstID, secondID)
	lw.restDependencies(first, second, firstID)
	lw.mutations(parent, third, second)
	lw.pins(parent, third)
}

// restSubIssues is the REST half for sub-issues: two added, the second
// closed first (counted completed), put in order, one taken out, one moved to
// another parent, and the parent read both ways.
func (lw linkWorld) restSubIssues(parent, first, second string, parentNumber, firstID, secondID any) {
	t, w := lw.t, lw.w
	w.send("close the second", http.MethodPatch, issuePath(numberOf(t, second)), `{"state":"closed"}`, http.StatusOK)
	w.send("add first", http.MethodPost, issuePath(parentNumber)+"/sub_issues", fmt.Sprintf(`{"sub_issue_id":%v}`, firstID), http.StatusCreated)
	w.send("add second", http.MethodPost, issuePath(parentNumber)+"/sub_issues", fmt.Sprintf(`{"sub_issue_id":%v}`, secondID), http.StatusCreated)
	lw.agree(parent, first, second)
	w.send("second first", http.MethodPatch, issuePath(parentNumber)+"/sub_issues/priority", fmt.Sprintf(`{"sub_issue_id":%v,"before_id":%v}`, secondID, firstID), http.StatusOK)
	lw.agree(parent)
	w.send("the same again", http.MethodPost, issuePath(parentNumber)+"/sub_issues", fmt.Sprintf(`{"sub_issue_id":%v}`, firstID), http.StatusUnprocessableEntity)
	w.send("remove second", http.MethodDelete, issuePath(parentNumber)+"/sub_issue", fmt.Sprintf(`{"sub_issue_id":%v}`, secondID), http.StatusOK)
	other, otherNumber, _ := lw.open("Other parent")
	w.send("move first", http.MethodPost, issuePath(otherNumber)+"/sub_issues", fmt.Sprintf(`{"sub_issue_id":%v,"replace_parent":true}`, firstID), http.StatusCreated)
	lw.agree(parent, other, first, second)

	number := numberOf(t, first)
	rest := w.send("parent", http.MethodGet, issuePath(number)+"/parent", "", http.StatusOK)
	g := w.cl.graphql(w.alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issue(number: %d) { parent { number } } } }`, number))
	if got := obj(obj(obj(g.data["repository"])["issue"])["parent"])["number"]; fmt.Sprint(got) != fmt.Sprint(rest["number"]) || fmt.Sprint(got) != fmt.Sprint(otherNumber) {
		t.Errorf("the parent: REST %v, GraphQL %v, want %v", rest["number"], got, otherNumber)
	}
	w.send("no parent", http.MethodGet, issuePath(parentNumber)+"/parent", "", http.StatusNotFound)
}

// restDependencies is the REST half for dependencies: second is blocked by
// first, then taken off, twice.
func (lw linkWorld) restDependencies(first, second string, firstID any) {
	w := lw.w
	blocked := issuePath(numberOf(w.en.t, second)) + "/dependencies/blocked_by"
	w.send("block", http.MethodPost, blocked, fmt.Sprintf(`{"issue_id":%v}`, firstID), http.StatusCreated)
	w.send("block again", http.MethodPost, blocked, fmt.Sprintf(`{"issue_id":%v}`, firstID), http.StatusUnprocessableEntity)
	lw.agree(first, second)
	w.send("unblock", http.MethodDelete, fmt.Sprintf("%s/%v", blocked, firstID), "", http.StatusOK)
	w.send("unblock again", http.MethodDelete, fmt.Sprintf("%s/%v", blocked, firstID), "", http.StatusOK)
	lw.agree(first, second)
}

// node is an issue's node ID.
func (lw linkWorld) node(subject string) string {
	g := lw.w.cl.graphql(lw.w.alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issue(number: %d) { id } } }`, numberOf(lw.w.en.t, subject)))
	return str(obj(obj(g.data["repository"])["issue"])["id"])
}

func (lw linkWorld) mutate(step, query string) {
	lw.t.Helper()
	if g := lw.w.cl.graphql(lw.w.alice, query); len(g.errors) > 0 {
		lw.t.Fatalf("%s: %s", step, g.raw)
	}
}

// mutations is the GraphQL half for links: the sub-issue and dependency
// mutations, each read back through both APIs.
func (lw linkWorld) mutations(parent, third, second string) {
	p, th, se := lw.node(parent), lw.node(third), lw.node(second)
	lw.mutate("addSubIssue", fmt.Sprintf(`mutation { addSubIssue(input: {issueId: %q, subIssueId: %q}) { subIssue { parent { number } } } }`, p, th))
	lw.mutate("addSubIssue", fmt.Sprintf(`mutation { addSubIssue(input: {issueId: %q, subIssueId: %q}) { clientMutationId } }`, p, se))
	lw.agree(parent, third, second)
	lw.mutate("reprioritizeSubIssue", fmt.Sprintf(`mutation { reprioritizeSubIssue(input: {issueId: %q, subIssueId: %q, afterId: %q}) { clientMutationId } }`, p, th, se))
	lw.agree(parent)
	lw.mutate("removeSubIssue", fmt.Sprintf(`mutation { removeSubIssue(input: {issueId: %q, subIssueId: %q}) { clientMutationId } }`, p, se))
	lw.agree(parent, second)
	lw.mutate("addBlockedBy", fmt.Sprintf(`mutation { addBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { clientMutationId } }`, th, p))
	lw.agree(parent, third)
	lw.mutate("removeBlockedBy", fmt.Sprintf(`mutation { removeBlockedBy(input: {issueId: %q, blockingIssueId: %q}) { clientMutationId } }`, th, p))
	lw.agree(parent, third)
}

// pins is the pin half, GraphQL only: pinned issues in the order pinned, and
// each issue's own isPinned, as every viewer who can read the repository.
func (lw linkWorld) pins(parent, third string) {
	p, th := lw.node(parent), lw.node(third)
	lw.mutate("pinIssue", fmt.Sprintf(`mutation { pinIssue(input: {issueId: %q}) { issue { isPinned } } }`, th))
	lw.mutate("pinIssue", fmt.Sprintf(`mutation { pinIssue(input: {issueId: %q}) { clientMutationId } }`, p))
	lw.wantPinned(th, p)
	lw.mutate("unpinIssue", fmt.Sprintf(`mutation { unpinIssue(input: {issueId: %q}) { id issue { isPinned } } }`, th))
	lw.wantPinned(p)
}

func (lw linkWorld) wantPinned(want ...string) {
	t := lw.t
	t.Helper()
	for _, v := range lw.who {
		if v == "" {
			continue // GraphQL has no anonymous caller
		}
		g := lw.w.cl.graphql(viewerNamed(v), `{ repository(owner: "acme", name: "api") { pinnedIssues(first: 10) { totalCount nodes { issue { id isPinned } } } } }`)
		conn := obj(obj(g.data["repository"])["pinnedIssues"])
		nodes := list(conn["nodes"])
		if len(nodes) != len(want) || int(num(conn["totalCount"])) != len(want) {
			t.Errorf("%s sees %d pinned issues, want %d: %s", v, len(nodes), len(want), g.raw)
			continue
		}
		for i, id := range want {
			is := obj(obj(nodes[i])["issue"])
			if str(is["id"]) != id || is["isPinned"] != true {
				t.Errorf("%s: pinned issue %d is %v, want %s pinned", v, i, is, id)
			}
		}
	}
}
