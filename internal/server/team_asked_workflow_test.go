package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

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
// the team stays asked. By a member of the team, or of a team under it, each is
// refused by name, and viewerCanReply says so too.
func TestReviewsWhileATeamIsAsked(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		team, tell string
		members    []string // the teams whose members are the team's
	}{
		{"engineering", askTeam, []string{"engineering", "platform"}},
		// A parent's member isn't the child's.
		{"platform", askTeam + `
{"actor":"alice","type":"pr_review_request_removed","payload":{"repo":"acme/shop","number":1,"team":"engineering"}}
{"actor":"alice","type":"pr_review_requested","payload":{"repo":"acme/shop","number":1,"team":"platform"}}`, []string{"platform"}},
	} {
		t.Run(c.team, func(t *testing.T) {
			t.Parallel()
			eachThreadAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api threadAPI) { //nolint:thelper // the test itself, run per API
				w := teamAsked{t: t, f: f, api: api, team: c.team, users: []string{world.Bob}}
				w.thread = inlineTold(t, f, world.Dana, world.RepoShop, 1, `"path":"price.go","line":5`)
				tell(t, f, c.tell)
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
						if slices.Contains(c.members, who.in) {
							w.refuses(who.token)
						} else {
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

// serves checks that each write that publishes a review is recorded as the
// actor's, and ends their own request and no team's.
func (w *teamAsked) serves(actor, token string) {
	w.t.Helper()
	if says := w.canReply(token); !strings.Contains(says, `"viewerCanReply":true`) {
		w.t.Errorf("viewerCanReply: %s", says)
	}
	recorded := func(write namedWrite) {
		var a answer
		evs := twintest.Appended(w.t, w.f.twin, func() { a = write.do() })
		if a.refused != "" || len(evs) != 1 || evs[0].Actor != actor || evs[0].Type() != prdomain.TypeReviewSubmitted {
			w.t.Fatalf("%s: answered %+v, and appended %+v", write.name, a, evs)
		}
		w.users = slices.DeleteFunc(slices.Clone(w.users), func(login string) bool { return login == actor })
		w.stillAsked()
	}
	for _, write := range w.writes(token) {
		recorded(write)
	}
	recorded(w.submission(token))
}

// refuses checks that each is refused by name, the member's.
func (w *teamAsked) refuses(token string) {
	w.t.Helper()
	const words = "while a team is asked to review, by a member of the team"
	if says := w.canReply(token); !strings.Contains(says, words) {
		w.t.Errorf("viewerCanReply: %s", says)
	}
	for _, write := range w.writes(token) {
		wantRefusal(w.t, w.f, w.api, kindUnsupported, words, write.do)
	}
	wantRefusal(w.t, w.f, w.api, kindUnsupported, words, w.submission(token).do)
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

// writes are the writes that publish a review at once: a comment on its own, a
// reply to one, and a review of each verdict.
func (w *teamAsked) writes(token string) []namedWrite {
	review := func(event string) namedWrite {
		return namedWrite{event, func() answer { _, a := w.api.review(w.t, w.f, token, world.RepoShop, 1, event, "x"); return a }}
	}
	return []namedWrite{
		{"a review comment", func() answer {
			_, a := w.api.alone(w.t, w.f, token, onShop(commentID{}), inlineAt{Line: 5})
			return a
		}},
		{"a reply", func() answer { _, a := w.api.answerTo(w.t, w.f, token, w.thread, "x"); return a }},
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
// review by one of the team is refused by name. Offline and believed, not a
// recording:
// https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners
// https://docs.github.com/en/rest/pulls/reviews#create-a-review-for-a-pull-request
func TestReviewerAppReviewsATeamsFiles(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	tell(t, h.f, ownerEvent("team_repo_added", `{"org":"acme","team":"engineering","repo":"acme/ledger","permission":"write"}`))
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

	// One of the team, whose review may end its request.
	twintest.WantNothingAppended(t, h.f.twin, func() {
		r := h.f.do(http.MethodPost, pull+"/reviews", world.Token(world.Bob), `{"event":"APPROVE"}`)
		if r.status != http.StatusNotImplemented || !strings.Contains(r.body, "by a member of the team") {
			t.Errorf("a member's approval: %d %s", r.status, r.body)
		}
	})
	stillAsked()
	alice := lifecycleClient{t: t, srv: h.f.srv, token: world.Token(world.Alice)}
	if events := alice.list(alice.do(http.MethodGet, fmt.Sprintf("%s/issues/%d/events", ledgerAPI, number), "")); slices.ContainsFunc(events,
		func(e map[string]any) bool { return e["event"] == "review_request_removed" }) {
		t.Errorf("the team was taken off: %v", events)
	}
}
