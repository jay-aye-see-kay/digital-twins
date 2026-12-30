package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Reviews of a pull request that a team is asked to review (card 193,
// docs/domain-pull-requests.md#a-teams-request), over the public server.
// Offline and believed: no recording has a review while a team is asked.

// teamsAsked checks the users and teams a pull request of acme's asks, which
// REST's two lists and GraphQL must agree on, as an owner sees them.
func teamsAsked(t *testing.T, f *fixture, repo string, number int, users, teams []string) {
	t.Helper()
	c := lifecycleClient{t: t, srv: f.srv, token: world.Token(world.Owner)}
	path := fmt.Sprintf("/repos/%s/pulls/%d", repo, number)
	pull := c.object(c.do(http.MethodGet, path, ""), http.StatusOK)
	listed, listedTeams := c.requested(path)
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewRequests struct {
					Nodes []struct{ RequestedReviewer struct{ Login, Slug string } }
				}
			}
		}
	}
	owner, name, _ := strings.Cut(repo, "/")
	c.graphql(fmt.Sprintf(`{ repository(owner: %q, name: %q) { pullRequest(number: %d) { reviewRequests(first: 10) { nodes { requestedReviewer {
		... on User { login } ... on Team { slug } } } } } } }`, owner, name, number), &data)
	got, gotTeams := []string{}, []string{}
	for _, n := range data.Repository.PullRequest.ReviewRequests.Nodes {
		if r := n.RequestedReviewer; r.Slug != "" {
			gotTeams = append(gotTeams, r.Slug)
		} else {
			got = append(got, r.Login)
		}
	}
	for from, asks := range map[string][2][]string{
		"the pull request":    {logins(pull["requested_reviewers"]), slugs(pull["requested_teams"])},
		"requested_reviewers": {listed, listedTeams},
		"reviewRequests":      {got, gotTeams},
	} {
		if !slices.Equal(asks[0], users) || !slices.Equal(asks[1], teams) {
			t.Errorf("%s asks %v and the teams %v, want %v and %v", from, asks[0], asks[1], users, teams)
		}
	}
}

// TestReviewsWhileATeamIsAsked: while a team is asked to review, a review, a
// review comment and a reply by anyone who is in no team asked are recorded, and
// the team stays asked. By a member of the team each ends its request, but for a
// reply, which is refused by name; and so is everything by a member of a team
// under it. viewerCanReply says so too.
func TestReviewsWhileATeamIsAsked(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		team  string
		tell  []eventlog.Draft
		child string // the team under it, whose members aren't its own
	}{
		{"engineering", askTeam(), "platform"},
		// A parent's member isn't the child's.
		{"platform", []eventlog.Draft{
			eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/shop", Permission: orgdomain.Read}),
			eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/shop", Number: 1, Team: "engineering"}),
			eventlog.By("alice", prdomain.PRReviewRequestRemoved{Repo: "acme/shop", Number: 1, Team: "engineering"}),
			eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/shop", Number: 1, Team: "platform"}),
		}, ""},
	} {
		t.Run(c.team, func(t *testing.T) {
			t.Parallel()
			eachThreadAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api threadAPI) { //nolint:thelper // the test itself, run per API
				w := teamAsked{t: t, f: f, api: api, team: c.team, users: []string{world.Bob}}
				w.thread = inlineTold(t, f, world.Dana, world.RepoShop, 1, prdomain.InlineComment{Path: "price.go", Line: 5})
				f.tell(c.tell...)
				w.stillAsked()
				for _, who := range []struct {
					name, actor, token string
					in                 string // their team
				}{
					{"an App's bot", "mender[bot]", apps.Token(world.Mender, world.Org, apptest.Ask{}).Token, ""},
					{"in no team", world.Dana, world.Token(world.Dana), ""},
					{"in the parent", world.Bob, world.Token(world.Bob), "engineering"},
					{"in the child", world.Mia, world.Token(world.Mia), "platform"},
				} {
					t.Run(who.name, func(t *testing.T) {
						w.t = t
						switch {
						case who.in == c.team:
							w.ends(who.actor, who.token)
						case who.in != "" && who.in == c.child:
							w.refuses(who.token)
						default:
							w.serves(who.actor, who.token)
						}
					})
				}
			})
		})
	}
}

// teamAsked is acme/shop#1 with a team asked to review it, over one API.
type teamAsked struct {
	t     *testing.T
	f     *fixture
	api   threadAPI
	team  string
	users []string // asked by name still
	// thread is the first comment of dana's thread there.
	thread inlineOn
}

// stillAsked checks that the team is asked, and the users.
func (w *teamAsked) stillAsked() {
	w.t.Helper()
	teamsAsked(w.t, w.f, world.RepoShop, 1, w.users, []string{w.team})
}

// recorded checks that a write is recorded as the actor's review, which ends
// their own request.
func (w *teamAsked) recorded(actor string, write namedWrite) {
	w.t.Helper()
	var a answer
	evs := twintest.Appended(w.t, w.f.twin, func() { a = write.do() })
	if a.refused != "" || len(evs) != 1 || evs[0].Actor != actor || evs[0].Type() != prdomain.TypeReviewSubmitted {
		w.t.Fatalf("%s: answered %+v, and appended %+v", write.name, a, evs)
	}
	w.users = slices.DeleteFunc(slices.Clone(w.users), func(login string) bool { return login == actor })
}

// serves checks that each write that publishes a review is recorded, and ends no
// team's request.
func (w *teamAsked) serves(actor, token string) {
	w.t.Helper()
	if says := w.canReply(token); !strings.Contains(says, `"viewerCanReply":true`) {
		w.t.Errorf("viewerCanReply: %s", says)
	}
	for _, write := range append(w.writes(token), w.reply(token)) {
		w.recorded(actor, write)
		w.stillAsked()
	}
	w.recorded(actor, w.submission(token))
	w.stillAsked()
}

// ends checks that each write but a reply is recorded and ends the team's
// request, made on its behalf and with no event saying so, and that a reply is
// refused until it has ended.
func (w *teamAsked) ends(actor, token string) {
	w.t.Helper()
	w.refusesReply(token)
	again := []eventlog.Draft{eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/shop", Number: 1, Team: w.team})}
	ended := func(write namedWrite) {
		w.stillAsked()
		w.recorded(actor, write)
		teamsAsked(w.t, w.f, world.RepoShop, 1, w.users, []string{})
		r := w.f.query(world.Token(world.Owner), `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) {
			reviews(last: 1) { nodes { onBehalfOf(first: 5) { nodes { slug } } } }
			timelineItems(last: 1, itemTypes: [REVIEW_REQUEST_REMOVED_EVENT, PULL_REQUEST_REVIEW]) { nodes { __typename } } } } }`)
		if !strings.Contains(r.body, fmt.Sprintf(`"onBehalfOf":{"nodes":[{"slug":%q}]}`, w.team)) || !strings.Contains(r.body, `[{"__typename":"PullRequestReview"}]`) {
			w.t.Errorf("%s: %s", write.name, r.body)
		}
	}
	for _, write := range w.writes(token) {
		ended(write)
		w.f.tell(again...)
	}
	ended(w.submission(token))
	// Nobody's team is asked now.
	w.recorded(actor, w.reply(token))
	w.f.tell(again...)
}

const (
	byMember = "while a team is asked to review, by a member of the team"
	byChild  = "while a team is asked to review, by a member of a team under it"
)

// refusesReply checks that a reply is refused, as a member's.
func (w *teamAsked) refusesReply(token string) {
	w.t.Helper()
	if says := w.canReply(token); !strings.Contains(says, byMember) {
		w.t.Errorf("viewerCanReply: %s", says)
	}
	wantRefusal(w.t, w.f, w.api, kindUnsupported, byMember, w.reply(token).do)
}

// refuses checks that each is refused by name, as one's in a team under it.
func (w *teamAsked) refuses(token string) {
	w.t.Helper()
	w.refusesReply(token)
	for _, write := range append(w.writes(token), w.submission(token)) {
		wantRefusal(w.t, w.f, w.api, kindUnsupported, byChild, write.do)
	}
	w.stillAsked()
}

// canReply is GraphQL's answer to whether the viewer can reply in the thread.
func (w *teamAsked) canReply(token string) string {
	w.t.Helper()
	return w.f.query(token, fmt.Sprintf(`{ node(id: %q) { ... on PullRequestReviewThread { viewerCanReply } } }`, threadNode(w.t, w.thread.commentID))).body
}

// namedWrite is a write, and what it is.
type namedWrite struct {
	name string
	do   func() answer
}

// reply is one to the thread's first comment.
func (w *teamAsked) reply(token string) namedWrite {
	return namedWrite{"a reply", func() answer { _, a := w.api.answerTo(w.t, w.f, token, w.thread, "x"); return a }}
}

// writes are the other writes that publish a review at once: a comment on its
// own, and a review of each verdict.
func (w *teamAsked) writes(token string) []namedWrite {
	review := func(event string) namedWrite {
		return namedWrite{event, func() answer { _, a := w.api.review(w.t, w.f, token, world.RepoShop, 1, event, "x"); return a }}
	}
	return []namedWrite{
		{"a review comment", func() answer {
			_, a := w.api.alone(w.t, w.f, token, onShop(commentID{}), inlineAt{Line: 5})
			return a
		}},
		review(approve), review(requestChanges), review(justComment),
	}
}

// submission starts a pending review, which is served to anyone, and is the
// write that submits it.
func (w *teamAsked) submission(token string) namedWrite {
	w.t.Helper()
	r, a := w.api.review(w.t, w.f, token, world.RepoShop, 1, pending, "x")
	if a.refused != "" {
		w.t.Fatalf("a pending review: %+v", a)
	}
	id := reviewID(w.t, w.f, token, r.NodeID)
	return namedWrite{"a submission", func() answer { _, a := w.api.submit(w.t, w.f, token, id, justComment, "x"); return a }}
}

// TestReviewerAppReviewsATeamsFiles is a reviewer App on a repository whose
// CODEOWNERS gives a team its files: a pull request that changes them asks the
// team, the App reviews it over REST with a comment on the diff, answers a
// person there and approves, and the team is still asked, over both APIs. A
// review by one of the team ends its request, and nothing says so. Offline and believed, not a
// recording:
// https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners
// https://docs.github.com/en/rest/pulls/reviews#create-a-review-for-a-pull-request
func TestReviewerAppReviewsATeamsFiles(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	h.f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/ledger", Permission: orgdomain.Write}))
	h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/CODEOWNERS", fmt.Sprintf(`{"message":"Owners","content":%q,"branch":"main"}`,
		base64.StdEncoding.EncodeToString([]byte("*.go @acme/engineering\n"))))
	h.branch("fees", "main")
	h.put(world.Alice, "fees", "fees.go")
	opened := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Fees","head":"fees","base":"main"}`)
	const number = 2
	if opened["number"] != float64(number) || !slices.Equal(slugs(opened["requested_teams"]), []string{"engineering"}) {
		t.Fatalf("opened #%v, asking %v", opened["number"], opened["requested_teams"])
	}
	stillAsked := func() {
		t.Helper()
		teamsAsked(t, h.f, world.RepoLedger, number, []string{}, []string{"engineering"})
	}
	stillAsked()

	// The App reads the head, then writes with its installation token.
	pull := fmt.Sprintf("%s/pulls/%d", ledgerAPI, number)
	app := lifecycleClient{t: t, srv: h.f.srv, token: h.token}
	head := asObject(h.pull(world.RepoLedger, number)["head"])["sha"]
	review := app.object(app.do(http.MethodPost, pull+"/reviews", fmt.Sprintf(
		`{"commit_id":%q,"event":"COMMENT","body":"One thing.","comments":[{"path":"fees.go","line":1,"side":"RIGHT","body":"Not Go."}]}`, head)), http.StatusOK)
	if review["state"] != stateCommented || asObject(review["user"])["login"] != "reviewer[bot]" || review["commit_id"] != head {
		t.Errorf("the App's review: %v", review)
	}
	stillAsked()
	comments := app.list(app.do(http.MethodGet, fmt.Sprintf("%s/reviews/%.0f/comments", pull, review["id"]), ""))
	if len(comments) != 1 || comments[0]["path"] != "fees.go" || comments[0]["body"] != "Not Go." {
		t.Fatalf("its comments: %v", comments)
	}
	replies := fmt.Sprintf("%s/comments/%.0f/replies", pull, comments[0]["id"])
	h.rest(world.Dana, http.MethodPost, replies, `{"body":"It will be."}`)
	app.object(app.do(http.MethodPost, replies, `{"body":"Then I'm happy."}`), http.StatusCreated)
	approved := app.object(app.do(http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	if approved["state"] != stateApproved {
		t.Errorf("the App's approval: %v", approved)
	}
	stillAsked()

	// One of the team, whose review ends its request.
	h.rest(world.Bob, http.MethodPost, pull+"/reviews", `{"event":"APPROVE"}`)
	teamsAsked(t, h.f, world.RepoLedger, number, []string{}, []string{})
	alice := lifecycleClient{t: t, srv: h.f.srv, token: world.Token(world.Alice)}
	if events := alice.list(alice.do(http.MethodGet, fmt.Sprintf("%s/issues/%d/events", ledgerAPI, number), "")); slices.ContainsFunc(events,
		func(e map[string]any) bool { return e["event"] == "review_request_removed" }) {
		t.Errorf("the team was taken off: %v", events)
	}
}

// TestTeamOwnsTheCode is a repository whose CODEOWNERS gives a team its code and
// whose rule asks for a code owner's review: a pull request asks the team, one of
// its members approves over REST, which ends the request and satisfies the rule,
// the author asks the team again, another member comments over GraphQL, which
// ends that one, and the merge goes through. Offline and believed, not a
// recording:
// https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners
// https://github.com/orgs/community/discussions/5289
func TestTeamOwnsTheCode(t *testing.T) {
	t.Parallel()
	f, _ := newMarkerWriters(t)
	s := &strictShop{t: t, f: f}
	alice, owen := world.Token(world.Alice), world.Token(world.Owner)
	f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/shop", Permission: orgdomain.Write}),
		eventlog.By("owen", orgdomain.TeamMemberAdded{Org: "acme", Team: "engineering", Member: "dana", Role: orgdomain.TeamMember}))
	s.put(world.Owner, "main", "CODEOWNERS", "*.go @acme/engineering\n")
	s.do(owen, http.MethodPut, shopProtection, `{"required_status_checks":null,"enforce_admins":true,"restrictions":null,
		"required_pull_request_reviews":{"required_approving_review_count":1,"require_code_owner_reviews":true}}`, http.StatusOK)
	tip := asObject(s.do(alice, http.MethodGet, "/repos/acme/shop/git/ref/heads/main", "", http.StatusOK)["object"])["sha"]
	s.do(alice, http.MethodPost, "/repos/acme/shop/git/refs", fmt.Sprintf(`{"ref":"refs/heads/tax","sha":%q}`, tip), http.StatusCreated)
	s.put(world.Alice, "tax", "tax.go", "package shop\n")
	opened := s.do(alice, http.MethodPost, "/repos/acme/shop/pulls", `{"title":"Tax","head":"tax","base":"main"}`, http.StatusCreated)
	number, _ := opened["number"].(float64)
	s.pull, s.node = fmt.Sprintf("/repos/acme/shop/pulls/%v", number), fmt.Sprint(opened["node_id"])
	asks := func(teams ...string) {
		t.Helper()
		teamsAsked(t, f, world.RepoShop, int(number), []string{}, append([]string{}, teams...))
	}
	asks("engineering")
	s.waits("opened", "REVIEW_REQUIRED", "At least 1 approving review is required by reviewers with write access.")

	s.verdict(world.Token(world.Bob), approve)
	asks()
	s.approved()
	again := s.do(alice, http.MethodPost, s.pull+"/requested_reviewers/rerequest", `{"team_reviewers":["Engineering"]}`, http.StatusCreated)
	if got := slugs(again["requested_teams"]); !slices.Equal(got, []string{"engineering"}) {
		t.Errorf("asked again: %v", got)
	}
	asks("engineering")
	if r := f.query(world.Token(world.Dana), fmt.Sprintf(`mutation { addPullRequestReview(input: {pullRequestId: %q, event: COMMENT, body: "Nice."}) {
		pullRequestReview { state onBehalfOf(first: 5) { nodes { slug } } } } }`, s.node)); !strings.Contains(r.body, `{"state":"COMMENTED","onBehalfOf":{"nodes":[{"slug":"engineering"}]}}`) {
		t.Errorf("dana comments: %s", r.body)
	}
	asks()
	s.approved()
	s.do(alice, http.MethodPut, s.pull+"/merge", `{"merge_method":"squash"}`, http.StatusOK)
}

// TestTeamReviewsNotKnown: who a team's request can't be said to end for is
// refused by name, over both APIs: the pull request's author, in the team.
// Someone in two teams asked ends both requests, though review assignment was
// turned on for one of them since.
func TestTeamReviewsNotKnown(t *testing.T) {
	t.Parallel()
	eachThreadAPI(t, func(t *testing.T, f *fixture, _ apptest.Issuer, api threadAPI) { //nolint:thelper // the test itself, run per API
		comments := func(login string) func() answer {
			return func() answer {
				_, a := api.review(t, f, world.Token(login), world.RepoShop, 1, justComment, "x")
				return a
			}
		}
		author := fmt.Sprint(asObject(lifecycleClient{t: t, srv: f.srv, token: world.Token(world.Owner)}.object(
			f.do(http.MethodGet, "/repos/acme/shop/pulls/1", world.Token(world.Owner), ""), http.StatusOK)["user"])["login"])
		f.tell(askTeam()...)
		if author != world.Alice {
			t.Fatalf("%s wrote it, who isn't in the team", author)
		}
		wantRefusal(t, f, api, kindUnsupported, "by the pull request's author, a member of the team", comments(author))

		f.tell(eventlog.By("owen", orgdomain.TeamCreated{Org: "acme", Name: "Pricing", Privacy: orgdomain.TeamClosed, Repos: []string{"acme/shop"}}),
			eventlog.By("owen", orgdomain.TeamMemberAdded{Org: "acme", Team: "pricing", Member: "bob", Role: orgdomain.TeamMember}),
			eventlog.By("alice", prdomain.PRReviewRequested{Repo: "acme/shop", Number: 1, Team: "pricing"}))
		teamsAsked(t, f, world.RepoShop, 1, []string{world.Bob}, []string{"engineering", "pricing"})
		f.tell(assignsReviews()...)
		if a := comments(world.Bob)(); a.refused != "" {
			t.Errorf("in both: %+v", a)
		}
		teamsAsked(t, f, world.RepoShop, 1, []string{}, []string{})
	})
}

// assignsReviews turns the engineering team's review assignment on.
func assignsReviews() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("owen", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "engineering", Enabled: true})}
}

// TestAskATeamThatAssigns: asking a team with review assignment on to review is
// refused by name over both APIs, the first time and again, as GitHub asks some
// of its members instead and who isn't known (P24). Offline, not a recording:
// https://docs.github.com/en/organizations/organizing-members-into-teams/managing-code-review-settings-for-your-team
func TestAskATeamThatAssigns(t *testing.T) {
	t.Parallel()
	f, _ := newMarkerWriters(t)
	token := world.Token(world.Alice)
	f.tell(askTeam()...)
	c := lifecycleClient{t: t, srv: f.srv, token: token}
	var data struct {
		Organization struct{ Team struct{ ID string } }
		Repository   struct{ PullRequest struct{ ID string } }
	}
	c.graphql(`{ organization(login: "acme") { team(slug: "engineering") { id } } repository(owner: "acme", name: "shop") { pullRequest(number: 1) { id } } }`, &data)
	pull, team := data.Repository.PullRequest.ID, data.Organization.Team.ID
	const asked = "/repos/acme/shop/pulls/1/requested_reviewers"
	bob := c
	bob.token = world.Token(world.Bob)
	bob.object(bob.do(http.MethodPost, "/repos/acme/shop/pulls/1/reviews", `{"event":"COMMENT","body":"Hm."}`), http.StatusOK)
	f.tell(assignsReviews()...)
	seq := f.twin.Status().Seq
	for name, r := range map[string]reply{
		"REST":             c.do(http.MethodPost, asked, `{"team_reviewers":["engineering"]}`),
		"REST, again":      c.do(http.MethodPost, asked+"/rerequest", `{"team_reviewers":["engineering"]}`),
		"requestReviews":   f.query(token, fmt.Sprintf(`mutation { requestReviews(input: {pullRequestId: %q, teamIds: [%q], union: true}) { clientMutationId } }`, pull, team)),
		"rerequestReviews": f.query(token, fmt.Sprintf(`mutation { rerequestReviews(input: {pullRequestId: %q, teamIds: [%q]}) { clientMutationId } }`, pull, team)),
		"requestsByLogin":  f.query(token, fmt.Sprintf(`mutation { requestReviewsByLogin(input: {pullRequestId: %q, teamSlugs: ["acme/engineering"], union: true}) { clientMutationId } }`, pull)),
	} {
		if r.status != http.StatusNotImplemented && !strings.Contains(r.body, "NOT_IMPLEMENTED") || !strings.Contains(r.body, "a team with review assignment on") {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	if now := f.twin.Status().Seq; now != seq {
		t.Errorf("%d events appended", now-seq)
	}
}
