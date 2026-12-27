package prproj_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const robot = "robo[bot]"

// robotGrant is an installation's permissions, "" for one it lacks.
func robotGrant(contents, administration string) map[string]string {
	out := map[string]string{"pull_requests": "write"}
	if contents != "" {
		out["contents"] = contents
	}
	if administration != "" {
		out["administration"] = administration
	}
	return out
}

// robotWorld is acme/api with bob's pull request #1, and robo, an App of
// acme's that anyone may install.
func robotWorld() (*story.World, *story.RepoRef, *story.PR) {
	w := story.New(prtest.Start(), story.WithStep(time.Second))
	for _, u := range []string{"alice", "bob", "zed"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	acme.Repo("other").AutoInit()
	w.Org("zeta", "zed")
	api := w.Repo("acme/api").By("alice")
	api.Branch("feature").From("main").By("bob").Push(story.Commit("Feature").File("f.txt", "f\n"))
	pr := api.OpenPR("bob", "Feature").Head("feature")
	pr.Number()
	w.Do("alice", orgdomain.AppRegistered{Slug: "robo", Name: "Robo", Owner: "acme", Public: true})
	return w, api, pr
}

// TestBotVerdictsAgreeWithProjection runs the oracle over bots' verdicts: the
// merge gate and the projection read a bot's standing from different tables,
// and must judge it alike after every event that changes its installation, the
// rule or its reviews (card 156).
func TestBotVerdictsAgreeWithProjection(t *testing.T) {
	t.Parallel()
	w, api, pr := robotWorld()
	install := orgdomain.AppInstalled{App: "robo", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: robotGrant("write", "")}
	w.Do("alice", install)
	change := func(perms map[string]string, repos ...string) {
		p := orgdomain.AppInstallationChanged{App: "robo", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: perms}
		if repos != nil {
			p.Selection, p.Repos = orgdomain.SelectionSelected, repos
		}
		w.Do("alice", p)
	}
	s := newStepper(t, w)
	// Every state of the installation, under each rule, after each verdict.
	for _, give := range []func(){
		func() { pr.By(robot).Approve("") },
		func() { pr.By(robot).RequestChanges("No.") },
	} {
		give()
		for _, required := range []int{0, 1, 2} {
			api.Protect("main", prtest.Reviewing(required))
			change(robotGrant("read", ""))
			change(robotGrant("", ""))
			change(robotGrant("read", "write"))
			change(robotGrant("write", "write"))
			change(robotGrant("write", ""), "other")
			change(robotGrant("write", ""), "api")
			w.Do("alice", orgdomain.AppUninstalled{App: "robo", Org: "acme"})
			w.Do("zed", orgdomain.AppInstalled{App: "robo", Org: "zeta", Selection: orgdomain.SelectionAll, Permissions: robotGrant("write", "")})
			w.Do("zed", orgdomain.AppUninstalled{App: "robo", Org: "zeta"})
			w.Do("alice", install)
		}
	}
	checkRobotDecisions(s, api, pr, change)

	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	prtest.CheckDomainAgreement(t, events, []string{"acme/api"})
}

// checkRobotDecisions follows a few of those decisions by name, with GitHub
// Actions' bot, whose verdicts are never known, beside robo.
func checkRobotDecisions(s *stepper, api *story.RepoRef, pr *story.PR, change func(map[string]string, ...string)) {
	s.t.Helper()
	api.RequireReviews("main", 1, false)
	s.want("the bot can push again", "CHANGES_REQUESTED")
	pr.By(orgdomain.ActionsBot).Approve("")
	s.want("beside its change request, Actions' approval changes nothing", "CHANGES_REQUESTED")
	pr.By(robot).Approve("")
	s.want("the bot's approval is enough", "APPROVED")
	change(robotGrant("read", ""))
	s.want("Actions' alone isn't known to be", prdomain.DecisionUnmodelled)
	pr.By(robot).RequestChanges("No.")
	s.want("nor beside a change request that isn't known", prdomain.DecisionUnmodelled)
	api.RequireReviews("main", 2, false)
	s.want("two approvals aren't there either way", prdomain.DecisionUnmodelledUnmet)
}
