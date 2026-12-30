package graphql

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
)

// Card 130: the rest of milestone 4's GraphQL fields. Believed throughout
// (no capture selects one through a pull request); the tests pin each rule
// as docs/graphql-pull-requests.md#the-rest states it.

// TestPullRemainingFields: rendered title, web pages, constants, the
// review request's and commit entry's pull request, repositories, and
// participants that include reviewers.
func TestPullRemainingFields(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) {
		titleHTML checksUrl checksResourcePath revertUrl revertResourcePath isMergeQueueEnabled
		participants(first: 10) { totalCount nodes { login } }
		assignedActors(first: 5) { totalCount nodes { ... on User { login } } }
		commits(first: 1) { nodes { pullRequest { number } } }
		reviews(first: 1) { nodes { isCopilotCodeReview copilotCodeReviewEffort repository { nameWithOwner }
			comments(first: 1) { nodes { isCopilotCodeReview copilotCodeReviewSeverity repository { nameWithOwner } } } } }
		reviewThreads(first: 1) { nodes { resolutionReason repository { nameWithOwner } } } } } }`)
	r.wantData(t, `{"repository":{"pullRequest":{
		"titleHTML":"Rework configuration loading",
		"checksUrl":"https://github.com/acme/api/pull/3/checks","checksResourcePath":"/acme/api/pull/3/checks",
		"revertUrl":"https://github.com/acme/api/pull/3/revert","revertResourcePath":"/acme/api/pull/3/revert",
		"isMergeQueueEnabled":false,
		"participants":{"totalCount":5,"nodes":[{"login":"alice"},{"login":"bob"},{"login":"dana"},{"login":"erin"},{"login":"acme-reader[bot]"}]},
		"assignedActors":{"totalCount":1,"nodes":[{"login":"alice"}]},
		"commits":{"nodes":[{"pullRequest":{"number":3}}]},
		"reviews":{"nodes":[{"isCopilotCodeReview":false,"copilotCodeReviewEffort":null,"repository":{"nameWithOwner":"acme/api"},
			"comments":{"nodes":[{"isCopilotCodeReview":false,"copilotCodeReviewSeverity":null,"repository":{"nameWithOwner":"acme/api"}}]}}]},
		"reviewThreads":{"nodes":[{"resolutionReason":null,"repository":{"nameWithOwner":"acme/api"}}]}}}}`)

	// A review that isn't a comment makes its reviewer a participant.
	f.append(eventlog.By("owen", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 5, State: prdomain.Approved}))
	r = f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 5) { participants(first: 10) { nodes { login } } } } }`)
	found := false
	for _, n := range arr(lookup(r.Data, "repository", "pullRequest", "participants", "nodes")) {
		found = found || obj(n)["login"] == "owen"
	}
	if !found {
		t.Errorf("owen's approval doesn't make him a participant: %s", r.Raw)
	}
	// A body the renderer doesn't know is not implemented, not guessed.
	r = f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { bodyHTML } } }`)
	r.wantError(t, typeNotImplemented, `["repository","pullRequest","bodyHTML"]`, "not implemented: PullRequest.bodyHTML (a body whose rendering the twin doesn't know: internal/github/render)")
}

// TestPullEditHistory: a pull request's, a review's and a review comment's
// body edits are their userContentEdits, newest first.
func TestPullEditHistory(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", prdomain.PREdited{Repo: "acme/api", Number: 3, Body: new("Plain words")}),
		eventlog.By("bob", prdomain.ReviewEdited{Repo: "acme/api", Number: 3, Review: 85, Body: "Changed review"}),
		eventlog.By("bob", prdomain.ReviewCommentEdited{Repo: "acme/api", Number: 3, Comment: 85001, Body: "Changed comment"}))
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) {
		bodyHTML bodyText userContentEdits(first: 5) { totalCount nodes { editor { login } } }
		reviews(first: 20) { nodes { databaseId bodyText userContentEdits(first: 5) { totalCount nodes { editor { login } } }
			comments(first: 10) { nodes { databaseId bodyHTML userContentEdits(first: 5) { totalCount } } } } } } } }`)
	p := obj(lookup(r.Data, "repository", "pullRequest"))
	if p["bodyHTML"] != `<p dir="auto">Plain words</p>` || p["bodyText"] != "Plain words" ||
		num(lookup(p, "userContentEdits", "totalCount")) != 1 || lookup(arr(lookup(p, "userContentEdits", "nodes"))[0], "editor", "login") != "owen" {
		t.Errorf("pull: %v", p)
	}
	var review, comment bool
	for _, n := range arr(lookup(p, "reviews", "nodes")) {
		rv := obj(n)
		if num(rv["databaseId"]) == 85 {
			review = rv["bodyText"] == "Changed review" && num(lookup(rv, "userContentEdits", "totalCount")) == 1
		}
		for _, c := range arr(lookup(rv, "comments", "nodes")) {
			if num(obj(c)["databaseId"]) == 85001 {
				comment = obj(c)["bodyHTML"] == `<p dir="auto">Changed comment</p>` && num(lookup(c, "userContentEdits", "totalCount")) == 1
			}
		}
	}
	if !review || !comment {
		t.Errorf("review %v, comment %v: %s", review, comment, r.Raw)
	}
}

// TestPullBranchRefs: baseRef and headRef are the branches as Refs, null
// once the branch is gone; a branch's associatedPullRequests are the pull
// requests it heads.
func TestPullBranchRefs(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") {
		pr3: pullRequest(number: 3) { baseRef { name prefix } headRef { name associatedPullRequests(first: 5) { totalCount nodes { number } } } }
		main: ref(qualifiedName: "refs/heads/main") { associatedPullRequests(first: 5) { totalCount } }
		pr1: pullRequest(number: 1) { headRefName headRef { name } } } }`)
	r.wantData(t, `{"repository":{
		"pr3":{"baseRef":{"name":"main","prefix":"refs/heads/"},"headRef":{"name":"rework-config","associatedPullRequests":{"totalCount":1,"nodes":[{"number":3}]}}},
		"pr1":{"headRefName":"health-check","headRef":null},
		"main":{"associatedPullRequests":{"totalCount":0}}}}`)
}

// TestPullReverseConnections: the pull requests of a user, a label, a
// milestone and a commit.
func TestPullReverseConnections(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") {
		label(name: "release") { pullRequests(first: 5) { totalCount nodes { number } } }
		milestone(number: 2) { title pullRequests(first: 5, states: OPEN) { totalCount } }
		pullRequest(number: 3) { commits(first: 1) { nodes { commit { associatedPullRequests(first: 5) { totalCount nodes { number state } } } } } }
		defaultBranchRef { target { ... on Commit { associatedPullRequests(first: 5) { totalCount nodes { number state } } } } } }
		user(login: "bob") { pullRequests(first: 3, states: [OPEN], orderBy: {field: CREATED_AT, direction: DESC}) { totalCount nodes { number repository { name } } } } }`)
	r.wantData(t, `{"repository":{
		"label":{"pullRequests":{"totalCount":1,"nodes":[{"number":12}]}},
		"milestone":{"title":"v1.1","pullRequests":{"totalCount":1}},
		"pullRequest":{"commits":{"nodes":[{"commit":{"associatedPullRequests":{"totalCount":1,"nodes":[{"number":3,"state":"OPEN"}]}}}]}},
		"defaultBranchRef":{"target":{"associatedPullRequests":{"totalCount":1,"nodes":[{"number":10,"state":"MERGED"}]}}}},
		"user":{"pullRequests":{"totalCount":2,"nodes":[{"number":3,"repository":{"name":"ops"}},{"number":4,"repository":{"name":"api"}}]}}}`)
}

// TestPullForkRefusals: a fork's branch and commit may lead to pull
// requests on its parent, which the twin doesn't look for.
func TestPullForkRefusals(t *testing.T) {
	t.Parallel()
	w := story.New(time.Date(2025, 1, 5, 9, 0, 0, 0, time.UTC))
	w.User("alice").Token("alice-token", "repo")
	w.User("dave").Token("dave-token", "repo")
	w.Org("acme", "alice").Repo("api").AutoInit()
	w.Do("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"})
	seed := twintest.Of(t, w)
	f := newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
	r := f.ask("token:dave-token", `{ repository(owner: "dave", name: "api") { ref(qualifiedName: "refs/heads/main") { associatedPullRequests(first: 1) { totalCount } } } }`)
	r.wantError(t, typeNotImplemented, `["repository","ref","associatedPullRequests"]`, "not implemented: Ref.associatedPullRequests of a fork's branch (which may head a pull request on its parent)")
	r = f.ask("token:dave-token", `{ repository(owner: "dave", name: "api") { defaultBranchRef { target { ... on Commit { associatedPullRequests(first: 1) { totalCount } } } } } }`)
	r.wantError(t, typeNotImplemented, `["repository","defaultBranchRef","target","associatedPullRequests"]`, "not implemented: Commit.associatedPullRequests of a fork's commit, which GitHub may list from the fork's parent")
}
