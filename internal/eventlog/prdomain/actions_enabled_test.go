package prdomain_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// TestActionsOffStartsNoRun (card 382): where Actions is turned off, for a repository or
// for it by its organisation's policy, a push starts no run and none is listed as missing;
// turned on again, the next push starts one. That no run is made where Actions is disabled
// is documented:
// https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository
func TestActionsOffStartsNoRun(t *testing.T) {
	t.Parallel()
	s := startWorld(t, "on: push\njobs: {a: {runs-on: x, steps: [{run: a}]}}\n")
	push := func(what string, want ...string) {
		t.Helper()
		s.mark()
		s.api.Branch("main").Push(story.Commit(what).File("more.txt", what))
		s.want(what, want...)
	}
	const run = "a.yml push alice main: "
	push("on by default", run+"on by default")
	s.Do("alice", orgdomain.ActionsPermissionsSet{Repo: "acme/api", Enabled: new(false)})
	push("off for the repository")
	s.Do("alice", orgdomain.ActionsPermissionsSet{Repo: "acme/api", Enabled: new(true)})
	push("on again", run+"on again")
	s.Do("alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposNone})
	push("off for the organisation")
	s.Do("alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposSelected})
	push("selected, and not this one")
	s.Do("alice", orgdomain.ActionsRepositoryEnabled{Org: "acme", Repo: "acme/api"})
	push("selected", run+"selected")
	s.Do("alice", orgdomain.ActionsRepositoryDisabled{Org: "acme", Repo: "acme/api"})
	push("selected no more")
	s.Do("alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposAll})
	push("all again", run+"all again")
}
