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

// TestBotVerdicts follows the decision that robo's verdicts come to as its installation and the rule
// change (card 156), with GitHub Actions' bot, whose verdicts are never known, beside it.
func TestBotVerdicts(t *testing.T) {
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
	pr.By(robot).RequestChanges("No.")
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
