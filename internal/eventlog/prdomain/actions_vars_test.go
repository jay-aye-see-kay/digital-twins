package prdomain_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// TestVarsInARun (card 380): a run that the twin starts is planned with the `vars`
// context: the repository's configuration variables over its organisation's, as they are
// then, and an empty text for one that isn't set (documented:
// https://docs.github.com/en/actions/how-tos/write-workflows/choose-what-workflows-do/use-variables).
func TestVarsInARun(t *testing.T) {
	t.Parallel()
	s := startWorld(t, `on: push
run-name: "Deploy to ${{ vars.REGION }}, tier ${{ vars.tier }}${{ vars.NONE }}"
jobs:
  deploy: {if: "vars.DEPLOY == 'true'", runs-on: x, steps: [{run: a}]}
  unset: {if: "vars.NONE == ''", runs-on: "${{ vars.RUNNER || 'ubuntu-latest' }}", steps: [{run: a}]}
  count: {if: "toJSON(vars) != '{}' && !contains(vars.*, 'eu')", runs-on: x, steps: [{run: a}]}
`)
	plans := func() []string {
		t.Helper()
		var out []string
		for _, ev := range s.events()[s.from:] {
			if p, ok := ev.Payload.(prdomain.WorkflowRunRequested); ok {
				var jobs []string
				for _, j := range p.Jobs {
					jobs = append(jobs, fmt.Sprintf("%s %s %s", j.Key, j.When, strings.Join(j.Labels, ",")))
				}
				out = append(out, p.Title+": "+strings.Join(jobs, "; "))
			}
		}
		s.mark()
		return out
	}
	push := func(want string) {
		t.Helper()
		s.api.Branch("main").Push(story.Commit("More").File("more.txt", want))
		if got := plans(); len(got) != 1 || got[0] != want {
			t.Errorf("planned %q\n   want %q", got, want)
		}
	}
	// With no variable, each is an empty text, and nothing is refused as unknown.
	push("Deploy to , tier : deploy never x; unset success ubuntu-latest; count never x")
	s.Do("alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "TIER", Value: "the organisation's", Visibility: orgdomain.ActionsVisibilityAll})
	s.Do("alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "REGION", Value: "us", Visibility: orgdomain.ActionsVisibilityPrivate})
	s.Do("alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "DEPLOY", Value: "true", Visibility: orgdomain.ActionsVisibilitySelected, SelectedRepositories: []string{}})
	s.Do("bob", orgdomain.ActionsVariableCreated{Repo: "acme/api", Name: "runner", Value: "self-hosted"})
	// Of the organisation's, the public repository reads the one that is for all.
	push("Deploy to , tier the organisation's: deploy never x; unset success self-hosted; count success x")
	s.Do("alice", orgdomain.ActionsVariableRepositoryAdded{Org: "acme", Name: "DEPLOY", Repo: "acme/api"})
	s.Do("bob", orgdomain.ActionsVariableCreated{Repo: "acme/api", Name: "Tier", Value: "2"})
	s.Do("bob", orgdomain.ActionsVariableCreated{Repo: "acme/api", Name: "REGION", Value: "eu"})
	// The repository's own come first, and one that is selected for it is read.
	push("Deploy to eu, tier 2: deploy success x; unset success self-hosted; count never x")
	s.Do("bob", orgdomain.ActionsVariableDeleted{Repo: "acme/api", Name: "TIER"})
	s.Do("alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "DEPLOY", Value: new("false")})
	push("Deploy to eu, tier the organisation's: deploy never x; unset success self-hosted; count never x")
}
