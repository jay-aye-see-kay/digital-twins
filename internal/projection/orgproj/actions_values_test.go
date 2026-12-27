package orgproj_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// actionsValueSteps are story's variables of Actions (card 379): a repository's, and an
// organisation's of each visibility, selected for one repository and then another, renamed,
// and deleted.
func actionsValueSteps() []step {
	return []step{
		{"alice", orgdomain.ActionsVariableCreated{Repo: "acme/api", Name: "region", Value: "eu"}},
		{"alice", orgdomain.ActionsVariableCreated{Repo: "acme/api", Name: "LEVEL", Value: "the repository's"}},
		{"alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "EVERYWHERE", Value: "1", Visibility: orgdomain.ActionsVisibilityAll}},
		{"alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "INSIDE", Value: "2", Visibility: orgdomain.ActionsVisibilityPrivate}},
		{"alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "TIER", Value: "one", Visibility: orgdomain.ActionsVisibilitySelected, SelectedRepositories: []string{"acme/api"}}},
		{"alice", orgdomain.ActionsVariableRepositoryAdded{Org: "acme", Name: "tier", Repo: "acme/web"}},
		{"alice", orgdomain.ActionsVariableRepositoryRemoved{Org: "acme", Name: "TIER", Repo: "acme/api"}},
		{"alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "TIER", SelectedRepositories: []string{"acme/api", "acme/web"}}},
		{"alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "TIER", NewName: new("LEVEL"), Value: new("two"), Visibility: new(orgdomain.ActionsVisibilityAll)}},
		{"alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "INSIDE", Visibility: new(orgdomain.ActionsVisibilitySelected)}},
		{orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 1, PrivateRepos: 1, Seats: 5}},
		{orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: orgdomain.PlanFree, Space: 976562499, PrivateRepos: 10000, Seats: 5}},
		{"alice", orgdomain.ActionsVariableUpdated{Repo: "acme/api", Name: "REGION", Value: new("us")}},
		{"alice", orgdomain.ActionsVariableDeleted{Repo: "acme/api", Name: "REGION"}},
		{"alice", orgdomain.ActionsVariableDeleted{Org: "acme", Name: "everywhere"}},
	}
}

// TestActionsValuesAgreeWithOrgdomain: what a repository's workflows have of variables is
// the same by the domain's index and by the projection, after every event of the story:
// the visibilities, the Free plan, a repository's own before its organisation's, and
// repositories that come and go.
func TestActionsValuesAgreeWithOrgdomain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second)
	rd := orgproj.NewReader(w.proj)
	seen := 0
	for i, s := range slices.Concat(baseSteps(), story()) {
		w.do(s.actor, s.p)
		repos, err := projection.QueryAll(ctx, w.db(ctx), str, `SELECT o.login || '/' || r.name FROM repos r JOIN actors o ON o.id = r.owner_id`)
		if err != nil {
			t.Fatal(err)
		}
		for _, repo := range repos {
			id, err := rd.RepoID(ctx, repo)
			if err != nil {
				t.Fatal(err)
			}
			got, err := rd.ActionsFor(ctx, orgproj.ActionsVariables, id)
			if err != nil {
				t.Fatal(err)
			}
			want := w.org.ActionsVariables(repo)
			if !slices.EqualFunc(got, want, func(g orgproj.ActionsEntry, w orgdomain.ActionsValue) bool {
				return g.Name == w.Name && g.Value == w.Value && g.Sealed == w.Sealed
			}) {
				t.Fatalf("step %d (%T): %s has %v by the projection, %v by the domain", i+1, s.p, repo, got, want)
			}
			seen += len(got)
		}
	}
	if seen < 20 {
		t.Errorf("the story gave its repositories %d variables in all: too few to tell the two apart", seen)
	}
}
