package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReadsAWildcardRule follows a release bot in a repository whose
// one rule is on release/*: it asks each branch, over both APIs, whether it is
// protected, and finds a pull request into release/1.0 held for a review and
// one into main free to merge.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/managing-a-branch-protection-rule.
// Believed: no recording has a rule with a pattern.
func TestConsumerReadsAWildcardRule(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, owner := alice, alice
	bob.token, owner.token = world.Token(world.Bob), world.Token(world.Owner)
	// The owner moves main's rule, one approval, to release/*, which no branch
	// matches yet, and then has two that start with it: * crosses no slash.
	owner.object(owner.tell(eventlog.By(world.Owner, prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", NewPattern: "release/*", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}})), http.StatusOK)
	owner.object(owner.do(http.MethodPost, "/repos/acme/api/branches/release/rename", `{"new_name":"release/1.0"}`), http.StatusCreated)
	tip := asObject(alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)["object"])["sha"]
	alice.object(alice.do(http.MethodPost, "/repos/acme/api/git/refs", fmt.Sprintf(`{"ref":"refs/heads/release/2.0/hotfix","sha":%q}`, tip)), http.StatusCreated)
	wantReleaseRule(owner)

	open := func(head, base string) string {
		t.Helper()
		alice.pushBranch(head)
		pr := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", fmt.Sprintf(`{"title":"Add gh.txt","head":%q,"base":%q}`, head, base)), http.StatusCreated)
		return fmt.Sprintf("/repos/acme/api/pulls/%v", pr["number"])
	}
	release, trunk := open("wild-release", "release/1.0"), open("wild-main", "main")
	wantMergeState(alice, release, "BLOCKED", "REVIEW_REQUIRED")
	wantMergeState(alice, trunk, "CLEAN", "")

	refused := alice.object(alice.do(http.MethodPut, release+"/merge", `{}`), http.StatusMethodNotAllowed)
	if want := "At least 1 approving review is required by reviewers with write access."; refused["message"] != want {
		t.Errorf("the merge into release/1.0: %v, want %q", refused, want)
	}
	alice.object(alice.do(http.MethodPut, trunk+"/merge", `{}`), http.StatusOK)

	bob.object(bob.do(http.MethodPost, release+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	wantMergeState(alice, release, "CLEAN", "APPROVED")
	merged := alice.object(alice.do(http.MethodPut, release+"/merge", `{}`), http.StatusOK)
	ref := alice.object(alice.do(http.MethodGet, "/repos/acme/api/git/ref/heads/release/1.0", ""), http.StatusOK)
	if merged["merged"] != true || asObject(ref["object"])["sha"] != merged["sha"] {
		t.Errorf("release/1.0 is at %v after the merge %v", ref["object"], merged)
	}
}

// wantReleaseRule: only release/1.0 is protected, by the release/* rule.
func wantReleaseRule(owner lifecycleClient) {
	t := owner.t
	t.Helper()
	for branch, want := range map[string]bool{"release/1.0": true, "release/2.0/hotfix": false, "main": false} {
		b := owner.object(owner.do(http.MethodGet, "/repos/acme/api/branches/"+branch, ""), http.StatusOK)
		if b["protected"] != want || asObject(b["protection"])["enabled"] != want {
			t.Errorf("REST's %s: protected %v, protection %v; want %v", branch, b["protected"], b["protection"], want)
		}
	}
	if l := owner.list(owner.do(http.MethodGet, "/repos/acme/api/branches?protected=true", "")); len(l) != 1 || l[0]["name"] != "release/1.0" {
		t.Errorf("REST's protected branches: %v", l)
	}

	type rule struct {
		ID, Pattern string
	}
	var data struct {
		Repository struct {
			BranchProtectionRules struct {
				Nodes []struct {
					rule
					RequiredApprovingReviewCount int
					MatchingRefs                 struct{ Nodes []struct{ Name string } }
				}
			}
			Release, Hotfix, Main struct{ BranchProtectionRule *rule }
		}
	}
	owner.graphql(`{ repository(owner:"acme",name:"api") {
		branchProtectionRules(first:10) { nodes { id pattern requiredApprovingReviewCount matchingRefs(first:10) { nodes { name } } } }
		release: ref(qualifiedName:"release/1.0") { branchProtectionRule { id pattern } }
		hotfix: ref(qualifiedName:"release/2.0/hotfix") { branchProtectionRule { id pattern } }
		main: ref(qualifiedName:"main") { branchProtectionRule { id pattern } } } }`, &data)
	repo := data.Repository
	if n := repo.BranchProtectionRules.Nodes; len(n) != 1 || n[0].Pattern != "release/*" || n[0].RequiredApprovingReviewCount != 1 ||
		len(n[0].MatchingRefs.Nodes) != 1 || n[0].MatchingRefs.Nodes[0].Name != "release/1.0" ||
		repo.Release.BranchProtectionRule == nil || *repo.Release.BranchProtectionRule != n[0].rule {
		t.Errorf("GraphQL's rules: %+v", repo)
	}
	if repo.Hotfix.BranchProtectionRule != nil || repo.Main.BranchProtectionRule != nil {
		t.Errorf("GraphQL has a rule for the hotfix %+v or main %+v", repo.Hotfix, repo.Main)
	}
}

// wantMergeState reads a pull request's merge state over both APIs and its
// review decision ("" for null).
func wantMergeState(c lifecycleClient, pull, state, decision string) {
	c.t.Helper()
	if got := c.object(c.do(http.MethodGet, pull, ""), http.StatusOK)["mergeable_state"]; got != strings.ToLower(state) {
		c.t.Errorf("%s: REST's mergeable_state is %v, want %s", pull, got, strings.ToLower(state))
	}
	var data struct {
		Repository struct {
			PullRequest struct{ MergeStateStatus, ReviewDecision string }
		}
	}
	c.graphql(fmt.Sprintf(`{ repository(owner:"acme",name:"api") { pullRequest(number:%s) { mergeStateStatus reviewDecision } } }`, pull[strings.LastIndex(pull, "/")+1:]), &data)
	if got := data.Repository.PullRequest; got.MergeStateStatus != state || got.ReviewDecision != decision {
		c.t.Errorf("%s: GraphQL has %+v, want %s and %q", pull, got, state, decision)
	}
}
