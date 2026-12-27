package prproj_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// TestTeamReviewsAgree: what each review does to the requests of the teams
// asked, by hand and as code owners, which the domain and the projection must
// agree on after every event (docs/domain-pull-requests.md#a-teams-request).
// carol is in core and web, dave in core's child, erin in none and bob, the
// author, in web.
func TestTeamReviewsAgree(t *testing.T) { //nolint:funlen // one story, review by review
	t.Parallel()
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "bob", "carol", "dave", "erin"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	for _, u := range []string{"bob", "carol", "dave", "erin"} {
		acme.Member(u)
	}
	acme.Repo("api").AutoInit()
	core := acme.Team("Core").Closed().Member("carol").Repo("acme/api", orgdomain.Write)
	acme.Team("Deep").Closed().Parent(core).Member("dave")
	acme.Team("Web").Closed().Member("bob").Member("carol").Repo("acme/api", orgdomain.Write)
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api").By("alice")
	api.Branch("main").Push(story.Commit("Owners").File("CODEOWNERS", "* @acme/core @acme/web\n"))
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Feature").File("a.go", "a\n"))
	pr := api.OpenPR("bob", "Feature").Head("feature")
	pr.Number()

	want := map[int]string{}
	ask := func(team string) { w.Do("alice", prdomain.PRReviewRequested{Repo: "acme/api", Number: 1, Team: team}) }
	then := func(asked string) {
		t.Helper()
		events, err := w.Events()
		if err != nil {
			t.Fatal(err)
		}
		want[len(events)] = asked
	}
	then("core web")
	first := pr.By("erin").ReviewComment("", prdomain.InlineComment{Path: "a.go", Line: 1, Body: "x"})
	then("core web")
	pr.By("dave").Approve("") // through a child team: not known
	then("core web")
	pr.By("bob").ReviewComment("mine") // the author: not known
	then("core web")
	pr.By("carol").Reply(first.Comment(0), "a reply") // not known
	then("core web")
	pending := pr.By("carol").StartReview("later")
	then("core web")
	pending.Submit(prdomain.ChangesRequested, "")
	then("")
	ask("core")
	ask("web")
	then("core web")
	w.Do("alice", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "core", Enabled: true})
	pr.By("carol").Approve("") // for both, whichever way core picks its reviewers
	then("")

	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	prtest.CheckDomainAgreement(t, events, []string{"acme/api"})
	twin := newTwin(t)
	twin.replay(events, func(i int, ev eventlog.Event) {
		asked, ok := want[i+1]
		if !ok {
			return
		}
		if got := strings.Join(twin.strings(`SELECT t.slug FROM pull_team_review_requests r JOIN teams t ON t.id = r.team_id ORDER BY t.slug`), " "); got != asked {
			t.Errorf("after event %d (%s by %s): %q asked, want %q", i+1, ev.Type(), ev.Actor, got, asked)
		}
	})
	if got := twin.strings(`SELECT count(*) FROM issue_events WHERE kind = 'review_request_removed'`); got[0] != "0" {
		t.Errorf("%s events of a request removed", got[0])
	}
}
