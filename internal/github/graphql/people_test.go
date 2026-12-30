package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 096: an issue's assignees and reactions, who could be assigned, and
// the five mutations, on the base world's acme/api: #14 is dana's open plain
// issue, #3 alice's pull request (alice is assigned to it), owen owns the
// repository, bob has write, dana read, erin is outside acme.

func userNode(t *testing.T, f *fixture, login string) string {
	t.Helper()
	return str(obj(obj(f.ask("owen", fmt.Sprintf(`{ user(login: %q) { id } }`, login)).Data)["user"])["id"])
}

func TestAssigneeMutations(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	issue := issueID(t, f, "api", 14)
	alice, bob, dana, erin := userNode(t, f, "alice"), userNode(t, f, "bob"), userNode(t, f, "dana"), userNode(t, f, "erin")
	logins := `assignees(first: 10) { totalCount nodes { login } }`
	add := func(who string, ids ...string) reply {
		return f.ask(who, fmt.Sprintf(`mutation { addAssigneesToAssignable(input: {assignableId: %q, assigneeIds: %q}) { assignable { ... on Issue { number %s } } } }`, issue, ids, logins))
	}
	// Added together, kept in user ID order whatever order they came in
	// (captured: 085); the payload reads them back.
	add("bob", dana, alice).wantData(t, `{"addAssigneesToAssignable":{"assignable":{"number":14,"assignees":{"totalCount":2,"nodes":[{"login":"alice"},{"login":"dana"}]}}}}`)
	// Adding who is assigned changes nothing (believed).
	twintest.WantNothingAppended(t, f.tw, func() {
		add("bob", alice).wantData(t, `{"addAssigneesToAssignable":{"assignable":{"number":14,"assignees":{"totalCount":2,"nodes":[{"login":"alice"},{"login":"dana"}]}}}}`)
	})
	f.ask("bob", fmt.Sprintf(`mutation { removeAssigneesFromAssignable(input: {assignableId: %q, assigneeIds: [%q, %q]}) { assignable { ... on Issue { %s } } } }`, issue, alice, bob, logins)).
		wantData(t, `{"removeAssigneesFromAssignable":{"assignable":{"assignees":{"totalCount":1,"nodes":[{"login":"dana"}]}}}}`)
	f.ask("bob", fmt.Sprintf(`mutation { replaceActorsForAssignable(input: {assignableId: %q, actorIds: [%q, %q]}) { assignable { ... on Issue { %s } } } }`, issue, bob, alice, logins)).
		wantData(t, `{"replaceActorsForAssignable":{"assignable":{"assignees":{"totalCount":2,"nodes":[{"login":"alice"},{"login":"bob"}]}}}}`)
	f.ask("bob", fmt.Sprintf(`mutation { replaceActorsForAssignable(input: {assignableId: %q, actorLogins: ["dana"]}) { assignable { ... on Issue { %s } } } }`, issue, logins)).
		wantData(t, `{"replaceActorsForAssignable":{"assignable":{"assignees":{"totalCount":1,"nodes":[{"login":"dana"}]}}}}`)

	// Someone without triage is FORBIDDEN, before the users are looked at
	// (captured: charlie, 089); a user who can't be assigned, or who isn't
	// there, is NOT_FOUND (captured for a flagged outsider, 088).
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("dana", fmt.Sprintf(`mutation { addAssigneesToAssignable(input: {assignableId: %q, assigneeIds: [%q]}) { clientMutationId } }`, issue, erin)).
			wantError(t, "FORBIDDEN", `["addAssigneesToAssignable"]`, "dana does not have the correct permissions to execute `AddAssigneesToAssignable`")
		f.ask("bob", fmt.Sprintf(`mutation { addAssigneesToAssignable(input: {assignableId: %q, assigneeIds: [%q]}) { clientMutationId } }`, issue, erin)).
			wantError(t, "NOT_FOUND", `["addAssigneesToAssignable"]`, "Could not resolve to a node with the global id of '"+erin+"'.")
		f.ask("bob", fmt.Sprintf(`mutation { addAssigneesToAssignable(input: {assignableId: %q, assigneeIds: [%q]}) { clientMutationId } }`, issue, issue)).
			wantError(t, "NOT_FOUND", `["addAssigneesToAssignable"]`, "Could not resolve to a node with the global id of '"+issue+"'.")
		f.ask("bob", fmt.Sprintf(`mutation { addAssigneesToAssignable(input: {assignableId: %q, assigneeIds: [%q], assignees: [{actorId: %q}]}) { clientMutationId } }`, issue, bob, bob)).
			wantError(t, "NOT_IMPLEMENTED", `["addAssigneesToAssignable"]`, "not implemented: Mutation.addAssigneesToAssignable with assignees or an agent assignment")
	})
	// A pull request is assignable too, and its assignees read the same.
	pr := str(obj(obj(obj(f.ask("bob", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { id } } }`).Data)["repository"])["pullRequest"])["id"])
	f.ask("bob", fmt.Sprintf(`mutation { addAssigneesToAssignable(input: {assignableId: %q, assigneeIds: [%q]}) { assignable { ... on PullRequest { assignees(first: 5) { nodes { login } } } } } }`, pr, bob)).
		wantData(t, `{"addAssigneesToAssignable":{"assignable":{"assignees":{"nodes":[{"login":"alice"},{"login":"bob"}]}}}}`)
}

func TestIssueAssigneeReads(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// #13 is assigned to bob in the base world. assignedActors is the same
	// people as the union; suggestedActors the repository's assignable
	// users, narrowed by query.
	const q = `{ repository(owner: "acme", name: "api") { issue(number: 13) { assignees(first: 5) { totalCount nodes { login } }
		assignedActors(first: 5) { totalCount nodes { __typename ... on User { login } } edges { cursor node { ... on User { login } } } }
		suggestedActors(first: 3, query: "a") { totalCount nodes { ... on User { login } } } } } }`
	r := f.ask("dana", q)
	if r.Errors != nil {
		t.Fatalf("%s", r.Raw)
	}
	issue := obj(obj(obj(r.Data)["repository"])["issue"])
	if got := str(obj(arr(obj(issue["assignees"])["nodes"])[0])["login"]); got != "bob" {
		t.Errorf("assignees: %v", issue["assignees"])
	}
	if a := obj(issue["assignedActors"]); a["totalCount"] != float64(1) || str(obj(arr(a["nodes"])[0])["__typename"]) != "User" || len(arr(a["edges"])) != 1 {
		t.Errorf("assignedActors: %v", a)
	}
	if s := obj(issue["suggestedActors"]); len(arr(s["nodes"])) != 3 || s["totalCount"] != float64(4) {
		t.Errorf("suggestedActors: %v", s)
	}
}

func TestReactionMutations(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	issue := issueID(t, f, "api", 14)
	const payload = `reaction { content user { login } reactable { ... on Issue { number } } } subject { ... on Issue { number reactions { totalCount viewerHasReacted } } }
		reactionGroups { content viewerHasReacted reactors(first: 5) { totalCount nodes { ... on User { login } } edges { reactedAt node { ... on User { login } } } } }`
	add := func(who, content string) reply {
		return f.ask(who, fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: %s}) { %s } }`, issue, content, payload))
	}
	r := add("alice", "THUMBS_UP")
	if r.Errors != nil {
		t.Fatalf("%s", r.Raw)
	}
	got := obj(obj(r.Data)["addReaction"])
	if obj(got["reaction"])["content"] != "THUMBS_UP" || obj(obj(got["reaction"])["user"])["login"] != "alice" || obj(obj(got["reaction"])["reactable"])["number"] != float64(14) {
		t.Errorf("the reaction: %v", got["reaction"])
	}
	if s := obj(obj(got["subject"])["reactions"]); s["totalCount"] != float64(1) || s["viewerHasReacted"] != true {
		t.Errorf("the subject: %v", got["subject"])
	}
	groups := arr(got["reactionGroups"])
	if len(groups) != 8 || obj(groups[0])["content"] != "THUMBS_UP" || obj(groups[0])["viewerHasReacted"] != true || obj(obj(groups[0])["reactors"])["totalCount"] != float64(1) ||
		obj(groups[1])["content"] != "THUMBS_DOWN" || obj(groups[1])["viewerHasReacted"] != false {
		t.Errorf("the groups: %v", groups)
	}
	if nodes := arr(obj(obj(groups[0])["reactors"])["nodes"]); len(nodes) != 1 || obj(nodes[0])["login"] != "alice" || len(arr(obj(obj(groups[0])["reactors"])["edges"])) != 1 {
		t.Errorf("the reactors: %v", groups[0])
	}
	// The same again changes nothing and answers the first (captured: 092).
	twintest.WantNothingAppended(t, f.tw, func() { add("alice", "THUMBS_UP").wantData(t, r.Raw[len(`{"data":`):len(r.Raw)-1]) })
	// Someone who only reads reacts too (captured: charlie, 093); another
	// viewer hasn't reacted.
	add("erin", "HEART")
	f.ask("bob", `{ repository(owner: "acme", name: "api") { issue(number: 14) { reactions(first: 5) { totalCount viewerHasReacted nodes { content user { login } } }
		reactionGroups { content viewerHasReacted subject { ... on Issue { number } } } } } }`).
		want(t, `{"repository":{"issue":{"reactions":{"totalCount":2,"viewerHasReacted":false,"nodes":[{"content":"THUMBS_UP","user":{"login":"alice"}},{"content":"HEART","user":{"login":"erin"}}]},
		"reactionGroups":[{"content":"THUMBS_UP","viewerHasReacted":false,"subject":{"number":14}},{"content":"THUMBS_DOWN","viewerHasReacted":false,"subject":{"number":14}},
		{"content":"LAUGH","viewerHasReacted":false,"subject":{"number":14}},{"content":"HOORAY","viewerHasReacted":false,"subject":{"number":14}},
		{"content":"CONFUSED","viewerHasReacted":false,"subject":{"number":14}},{"content":"HEART","viewerHasReacted":false,"subject":{"number":14}},
		{"content":"ROCKET","viewerHasReacted":false,"subject":{"number":14}},{"content":"EYES","viewerHasReacted":false,"subject":{"number":14}}]}}}`)
	// A reaction is taken back by its user; one that isn't there is
	// FORBIDDEN (captured: 097).
	f.ask("alice", fmt.Sprintf(`mutation { removeReaction(input: {subjectId: %q, content: THUMBS_UP}) { reaction { content } subject { ... on Issue { reactions { totalCount } } } } }`, issue)).
		wantData(t, `{"removeReaction":{"reaction":{"content":"THUMBS_UP"},"subject":{"reactions":{"totalCount":1}}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("alice", fmt.Sprintf(`mutation { removeReaction(input: {subjectId: %q, content: THUMBS_UP}) { clientMutationId } }`, issue)).
			wantError(t, "FORBIDDEN", `["removeReaction"]`, "alice does not have the correct permissions to execute `RemoveReaction`")
		f.ask("alice", `mutation { addReaction(input: {subjectId: "I_nope", content: EYES}) { clientMutationId } }`).
			wantError(t, "NOT_FOUND", `["addReaction"]`, "Could not resolve to a node with the global id of 'I_nope'")
	})
	// A comment, a pull request and a review comment can be reacted to.
	for _, q := range []string{
		`{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { id } } }`,
		`{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { comments(first: 1) { nodes { id } } } } }`,
		`{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { reviewThreads(first: 1) { nodes { comments(first: 1) { nodes { id } } } } } } }`,
	} {
		id := firstID(f.ask("bob", q).Data)
		if id == "" {
			t.Fatalf("no node for %s", q)
		}
		out := f.ask("dana", fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: ROCKET}) { reaction { content } subject { ... on Reactable { reactions(first: 1) { totalCount } } } } }`, id))
		if out.Errors != nil {
			t.Errorf("%s: %s", q, out.Raw)
		}
	}
}

// TestReactionInLockedConversation (card 352): a locked conversation takes
// no reaction and gives none back, from a reader or from someone with write:
// NOT_IMPLEMENTED, by name, as GitHub's docs say they are disabled there and
// nothing shows its answer. viewerCanReact says so on everything in it, and
// a group nobody reacted with has an empty list of reactors, not null.
func TestReactionInLockedConversation(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	issue := issueID(t, f, "api", 14)
	if r := f.ask("erin", fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: HEART}) { clientMutationId } }`, issue)); r.Errors != nil {
		t.Fatalf("%s", r.Raw)
	}
	f.ask("bob", `{ repository(owner: "acme", name: "api") { issue(number: 14) { reactionGroups { reactors(first: 2) { totalCount nodes { __typename } edges { cursor } } } } } }`).
		want(t, `{"repository":{"issue":{"reactionGroups":[`+strings.Repeat(`{"reactors":{"totalCount":0,"nodes":[],"edges":[]}},`, 5)+
			`{"reactors":{"totalCount":1,"nodes":[{"__typename":"User"}],"edges":[{"cursor":"`+firstCursor(t, f)+`"}]}},`+
			`{"reactors":{"totalCount":0,"nodes":[],"edges":[]}},{"reactors":{"totalCount":0,"nodes":[],"edges":[]}}]}}}`)
	pull := firstID(f.ask("bob", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { id } } }`).Data)
	comment := firstID(f.ask("bob", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { comments(first: 1) { nodes { id } } } } }`).Data)
	f.append(eventlog.By(world.Owner, prdomain.IssueLocked{Repo: "acme/api", Number: 14}),
		eventlog.By(world.Owner, prdomain.IssueLocked{Repo: "acme/api", Number: 3}))
	twintest.WantNothingAppended(t, f.tw, func() {
		for _, who := range []string{"erin", "alice", world.Owner} {
			for _, id := range []string{issue, pull, comment} {
				f.ask(who, fmt.Sprintf(`mutation { addReaction(input: {subjectId: %q, content: EYES}) { clientMutationId } }`, id)).
					wantError(t, "NOT_IMPLEMENTED", `["addReaction"]`, "not implemented: Mutation.addReaction: GitHub's answer to a reaction made or taken back in a locked conversation (its docs: reactions are disabled there for all users)")
			}
			f.ask(who, fmt.Sprintf(`{ a: node(id: %q) { ... on Issue { viewerCanReact } } b: node(id: %q) { ... on PullRequest { viewerCanReact } } c: node(id: %q) { ... on IssueComment { viewerCanReact } } }`, issue, pull, comment)).
				want(t, `{"a":{"viewerCanReact":false},"b":{"viewerCanReact":false},"c":{"viewerCanReact":false}}`)
		}
		f.ask("erin", fmt.Sprintf(`mutation { removeReaction(input: {subjectId: %q, content: HEART}) { clientMutationId } }`, issue)).
			wantError(t, "NOT_IMPLEMENTED", `["removeReaction"]`, "not implemented: Mutation.removeReaction: GitHub's answer to a reaction made or taken back in a locked conversation (its docs: reactions are disabled there for all users)")
	})
}

// firstCursor is the cursor of issue #14's first reaction.
func firstCursor(t *testing.T, f *fixture) string {
	t.Helper()
	r := f.ask("bob", `{ repository(owner: "acme", name: "api") { issue(number: 14) { reactions(first: 1) { edges { cursor } } } } }`)
	edges := arr(obj(obj(obj(obj(r.Data)["repository"])["issue"])["reactions"])["edges"])
	if len(edges) != 1 {
		t.Fatalf("no reaction: %s", r.Raw)
	}
	return obj(edges[0])["cursor"].(string) //nolint:forcetypeassert // a test's read
}

// firstID finds the first "id" in a result.
func firstID(v any) string {
	switch x := v.(type) {
	case map[string]any:
		if id, ok := x["id"].(string); ok {
			return id
		}
		for _, e := range x {
			if id := firstID(e); id != "" {
				return id
			}
		}
	case []any:
		for _, e := range x {
			if id := firstID(e); id != "" {
				return id
			}
		}
	}
	return ""
}

// A variable that isn't a reaction content is GitHub's error, which names
// the values in its own order (captured: issues-graphql 95).
func TestReactionContentValidation(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	issue := issueID(t, f, "api", 14)
	r := f.askVars("alice", `mutation AddReaction($i: AddReactionInput!) { addReaction(input: $i) { clientMutationId } }`,
		map[string]any{"i": map[string]any{"content": "BOGUS", "subjectId": issue}})
	want := `Variable $i of type AddReactionInput! was provided invalid value for content (Expected "BOGUS" to be one of: THUMBS_UP, THUMBS_DOWN, LAUGH, HOORAY, CONFUSED, HEART, ROCKET, EYES)`
	if len(r.Errors) != 1 || r.Errors[0]["message"] != want {
		t.Errorf("the error: %s", r.Raw)
	}
}
