package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 130b: the last of milestone 4's GraphQL fields. Believed throughout
// (no capture reads one); the tests pin each rule as
// docs/graphql-pull-requests.md#the-last-fields states it.

// closingWorld opens a plain issue in acme/api and a pull request whose
// body closes it, #14 and acme/ops#4, names #3 (a pull request) and quotes
// a keyword in code; it returns the issue's and the pull request's numbers.
func closingWorld(t *testing.T, f *fixture) (issue, pull int) {
	t.Helper()
	f.append(`{"actor":"alice","type":"issue_opened","payload":{"repo":"acme/api","title":"Broken"}}`)
	issue = int(num(lookup(f.ask("alice", `{ repository(owner: "acme", name: "api") { issues(last: 1) { nodes { number } } } }`).Data,
		"repository", "issues", "nodes", 0, "number")))
	f.append(`{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"closing-base","from":"main","commits":[{"message":"Base","files":[{"path":"base.txt","content":"x\n"}]}]}}
{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"closing","from":"main","commits":[{"message":"Fix it","files":[{"path":"fix.txt","content":"x\n"}]}]}}
` + fmt.Sprintf(`{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"Fix it","base":"main","head":"closing","body":"Fixes #%d, closes: acme/ops#4\nRESOLVES https://github.com/acme/api/issues/14 and fixes #3; `+"`fixes #%d`"+`"}}`, issue, issue))
	pull = int(num(lookup(f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequests(last: 1) { nodes { number } } } }`).Data,
		"repository", "pullRequests", "nodes", 0, "number")))
	return issue, pull
}

// TestClosingReferences: both directions, by keyword, only the issues the
// viewer can read, only while the base is the default branch, open pull
// requests unless includeClosedPrs, and userLinkedOnly refused.
func TestClosingReferences(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	issue, pull := closingWorld(t, f)
	refs := func(login string) string {
		return f.numbersOf(login, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) {
			closingIssuesReferences(first: 10) { nodes { number } } } } }`, pull), "repository", "pullRequest", "closingIssuesReferences")
	}
	// By ID: #14, acme/ops#4 (older than the new issue), then the new issue.
	if got, want := refs(world.Alice), fmt.Sprintf("[14 4 %d]", issue); got != want {
		t.Errorf("alice: closingIssuesReferences = %s, want %s", got, want)
	}
	if got, want := refs(world.Erin), fmt.Sprintf("[14 %d]", issue); got != want {
		t.Errorf("erin (no acme/ops): closingIssuesReferences = %s, want %s", got, want)
	}
	f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) {
		closingIssuesReferences(first: 1, orderBy: {field: CREATED_AT, direction: DESC}) { totalCount nodes { number } } } } }`, pull)).
		want(t, fmt.Sprintf(`{"repository":{"pullRequest":{"closingIssuesReferences":{"totalCount":3,"nodes":[{"number":%d}]}}}}`, issue))

	byPulls := func(args string) string {
		return f.numbersOf(world.Alice, `{ repository(owner: "acme", name: "api") { issue(number: 14) {
			closedByPullRequestsReferences(first: 10`+args+`) { nodes { number } } } } }`, "repository", "issue", "closedByPullRequestsReferences")
	}
	if got, want := byPulls(""), fmt.Sprintf("[%d]", pull); got != want {
		t.Errorf("closedByPullRequestsReferences = %s, want %s", got, want)
	}
	f.append(fmt.Sprintf(`{"actor":"alice","type":"pr_closed","payload":{"repo":"acme/api","number":%d}}`, pull))
	if got := byPulls(""); got != "[]" {
		t.Errorf("a closed pull request: closedByPullRequestsReferences = %s, want []", got)
	}
	if got, want := byPulls(", includeClosedPrs: true, orderByState: true"), fmt.Sprintf("[%d]", pull); got != want {
		t.Errorf("includeClosedPrs: closedByPullRequestsReferences = %s, want %s", got, want)
	}
	// Against another base it closes nothing; back on main, it does again.
	f.append(fmt.Sprintf(`{"actor":"alice","type":"pr_reopened","payload":{"repo":"acme/api","number":%d}}
{"actor":"alice","type":"pr_edited","payload":{"repo":"acme/api","number":%d,"base":"closing-base"}}`, pull, pull))
	if got := refs(world.Alice); got != "[]" {
		t.Errorf("against closing-base: closingIssuesReferences = %s, want []", got)
	}
	// An edited body is read again.
	f.append(fmt.Sprintf(`{"actor":"alice","type":"pr_edited","payload":{"repo":"acme/api","number":%d,"base":"main","body":"fixed #14"}}`, pull))
	if got := refs(world.Alice); got != "[14]" {
		t.Errorf("after the edit: closingIssuesReferences = %s, want [14]", got)
	}

	r := f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { closingIssuesReferences(first: 1, userLinkedOnly: true) { totalCount } } } }`, pull))
	r.wantError(t, typeNotImplemented, `["repository","pullRequest","closingIssuesReferences"]`,
		"not implemented: PullRequest.closingIssuesReferences(userLinkedOnly: true)"+manualLinks)
	r = f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issue(number: 14) { closedByPullRequestsReferences(first: 1, userLinkedOnly: true) { totalCount } } } }`)
	r.wantError(t, typeNotImplemented, `["repository","issue","closedByPullRequestsReferences"]`,
		"not implemented: Issue.closedByPullRequestsReferences(userLinkedOnly: true)"+manualLinks)
}

// TestReviewOnBehalfOf: a review is for the asked teams its author is in,
// directly or through a child team; a review with no team asked is for none.
func TestReviewOnBehalfOf(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	_, pull := closingWorld(t, f)
	ev := func(actor, typ, payload string) string {
		return fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":"acme/api","number":%d%s}}`+"\n", actor, typ, pull, payload)
	}
	f.append(ev("owen", "review_submitted", `,"state":"commented","body":"before"`) +
		ev("alice", "pr_review_requested", `,"team":"engineering"`) +
		ev("mia", "review_submitted", `,"state":"commented","body":"platform"`) +
		ev("dana", "review_submitted", `,"state":"commented","body":"outside"`))
	r := f.ask(world.Mia, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) {
		reviews(first: 10) { nodes { author { login } onBehalfOf(first: 5) { totalCount nodes { slug } } } } } } }`, pull))
	r.want(t, `{"repository":{"pullRequest":{"reviews":{"nodes":[
		{"author":{"login":"owen"},"onBehalfOf":{"totalCount":0,"nodes":[]}},
		{"author":{"login":"mia"},"onBehalfOf":{"totalCount":1,"nodes":[{"slug":"engineering"}]}},
		{"author":{"login":"dana"},"onBehalfOf":{"totalCount":0,"nodes":[]}}]}}}}`)
}

// TestRequestedReviewersEdge: the one user asked, with a user cursor; null
// for teams alone; NOT_IMPLEMENTED for several users.
func TestRequestedReviewersEdge(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr3 := pullNodeID(t, f, "api", 3)
	dana := f.id(`{ user(login: "dana") { id } }`, "user", "id")
	danaID := int64(num(lookup(f.ask(world.Alice, `{ user(login: "dana") { databaseId } }`).Data, "user", "databaseId")))
	f.ask(world.Alice, fmt.Sprintf(`mutation { requestReviews(input: {pullRequestId: %q, userIds: [%q], union: true}) { requestedReviewersEdge { cursor node { login } } } }`, pr3, dana)).
		want(t, fmt.Sprintf(`{"requestReviews":{"requestedReviewersEdge":{"cursor":%q,"node":{"login":"dana"}}}}`, projection.Cursor{ID: danaID}.Encode()))
	f.ask(world.Alice, fmt.Sprintf(`mutation { requestReviewsByLogin(input: {pullRequestId: %q, teamSlugs: ["acme/engineering"], union: true}) { requestedReviewersEdge { cursor } } }`, pr3)).
		want(t, `{"requestReviewsByLogin":{"requestedReviewersEdge":null}}`)
	r := f.ask(world.Alice, fmt.Sprintf(`mutation { requestReviewsByLogin(input: {pullRequestId: %q, userLogins: ["owen", "erin"], union: true}) { requestedReviewersEdge { cursor } } }`, pr3))
	r.wantError(t, typeNotImplemented, `["requestReviewsByLogin","requestedReviewersEdge"]`,
		"not implemented: RequestReviewsByLoginPayload.requestedReviewersEdge of a request naming several users (which user's edge GitHub returns isn't recorded)")
}
