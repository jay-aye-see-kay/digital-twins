package prproj_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const rulesetRepo = "acme/api"

// tellRulesets makes one ruleset without rules, edits it, and makes and deletes
// another.
func tellRulesets(api *story.RepoRef) {
	r := prdomain.Ruleset{
		Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch, "refs/heads/release/*"}, Exclude: []string{"refs/heads/release/0.*"},
		Bypass: []prdomain.BypassActor{{Role: orgdomain.Admin, Mode: prdomain.BypassAlways}},
	}
	api.By("alice").Ruleset("trunk", r)
	r.Bypass = append(r.Bypass, prdomain.BypassActor{User: "bob", Mode: prdomain.BypassPullRequest}, prdomain.BypassActor{OrgAdmins: true, Mode: prdomain.BypassAlways})
	api.Ruleset("trunk", r).Ruleset("brief", prdomain.Ruleset{Enforcement: prdomain.EnforcementDisabled, Include: []string{}}).DeleteRuleset("brief")
}

// rulesetWorld is alice (owner), bob (write on acme/api), a team and an App
// installed.
func rulesetWorld() *story.World {
	w := story.New(start(), story.WithStep(time.Second))
	w.User("alice")
	w.User("bob")
	acme := w.Org("acme", "alice")
	acme.App("mender", "Mender").Install(map[string]string{"contents": "write"})
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Crew", Privacy: orgdomain.TeamClosed})
	return w
}

// checkRulesets compares a repository's rulesets, and those that match each
// branch, with the domain's.
func (w *twin) checkRulesets(step string, repo string, branches ...string) {
	w.t.Helper()
	r := prproj.NewReader(w.proj, orgproj.NewReader(w.proj))
	id := repoID(w.t, w, repo)
	same := func(what string, got []prproj.Ruleset, err error, want []prdomain.RulesetInfo) {
		w.t.Helper()
		infos := make([]prdomain.RulesetInfo, len(got))
		for i, x := range got {
			infos[i] = prdomain.RulesetInfo{ID: x.ID, Ruleset: x.Says}
		}
		if err != nil || !slices.EqualFunc(infos, want, func(a, b prdomain.RulesetInfo) bool { return reflect.DeepEqual(a, b) }) {
			w.t.Errorf("%s: %s: %v\nprojection %+v\n    domain %+v", step, what, err, infos, want)
		}
	}
	got, err := r.Rulesets(w.t.Context(), "alice", id)
	same("the rulesets", got, err, w.pr.Rulesets(repo))
	for _, b := range branches {
		got, err := r.MatchingRulesets(w.t.Context(), "alice", id, b)
		same("those that match "+b, got, err, w.pr.MatchingRulesets(repo, b))
	}
}

// The domain and the projection hold the same rulesets as they, their actors and
// the branches change, and a rebuild makes the same tables.
func TestRulesetsAgreeWithDomain(t *testing.T) {
	t.Parallel()
	w := rulesetWorld()
	api := w.Repo(rulesetRepo).By("alice")
	tellRulesets(api)
	api.Ruleset("named", prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefAll}, Bypass: []prdomain.BypassActor{
		{Team: "crew", Mode: prdomain.BypassAlways}, {App: "mender", Mode: prdomain.BypassPullRequest},
	}})
	night := "Night"
	w.Do("alice", orgdomain.TeamChanged{Org: "acme", Team: "crew", Name: &night})
	api.RenameBranch("main", "trunk")
	w.Do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "night"})
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	tw.replay(events, func(_ int, ev eventlog.Event) {
		if _, ok := tw.org.Repo(rulesetRepo); ok {
			tw.checkRulesets(string(ev.Type()), rulesetRepo, "main", "trunk", "release/1.0", "release/0.1")
		}
	})
	got := tw.strings(`SELECT name || ' ' || (updated_at > created_at) FROM rulesets ORDER BY id`)
	if want := []string{"trunk 1", "named 0"}; !slices.Equal(got, want) {
		t.Errorf("rulesets: %v, want %v", got, want)
	}
	before := tw.dump()
	if err := tw.proj.Rebuild(tw.log.Events()); err != nil {
		t.Fatal(err)
	}
	if tw.dump() != before {
		t.Error("a rebuild differs")
	}
}

// Everything a ruleset can say is stored and read back, its rules included,
// which the domain refuses until their effect is built: whoever builds one finds
// it here.
func TestWholeRulesetIsStored(t *testing.T) {
	t.Parallel()
	w := rulesetWorld()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	whole := prdomain.Ruleset{
		Name: "whole", Target: prdomain.TargetBranch, Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefAll},
		Rules: prdomain.RulesetRules{
			PullRequest: &prdomain.PullRequestRule{
				Reviews: prdomain.ReviewRule{
					Approvals: 2, DismissStale: true, CodeOwners: true, LastPush: true,
					Dismissers: &prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"crew"}, Apps: []string{"mender"}},
				},
				Conversations: true, Methods: []gitmodel.MergeMethod{gitmodel.Squash, gitmodel.MergeCommit}, ExtraApproval: &no,
			},
			Checks:   &prdomain.RulesetChecks{Strict: true, Required: []prdomain.RequiredCheck{{Context: "b"}, {Context: "a"}}, NotOnCreate: &yes},
			Deletion: true, NonFastForward: true, LinearHistory: true, Signatures: true, Creation: true, Update: &prdomain.UpdateRule{FetchAndMerge: &no},
		},
		Bypass: []prdomain.BypassActor{{App: "mender", Mode: prdomain.BypassAlways}, {Role: orgdomain.Write, Mode: prdomain.BypassPullRequest}},
	}
	// Nothing optional sent, and a list of dismissers that names nobody.
	bare := prdomain.Ruleset{
		Name: "bare", Target: prdomain.TargetBranch, Enforcement: prdomain.EnforcementDisabled, Include: []string{},
		Rules: prdomain.RulesetRules{
			PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Dismissers: &prdomain.ActorList{}}},
			Checks:      &prdomain.RulesetChecks{}, Update: &prdomain.UpdateRule{},
		},
	}
	tw := newTwin(t)
	tw.replay(events, nil)
	seq := int64(len(events))
	for _, r := range []prdomain.Ruleset{whole, bare} {
		seq++
		ev := eventlog.Event{Seq: seq, At: w.Now(), Actor: "alice", Payload: prdomain.RepositoryRulesetCreated{Repo: rulesetRepo, Ruleset: r}}
		events = append(events, ev)
		tw.pr.Apply(ev) // beneath Check
	}
	merges := eventlog.Event{Seq: seq + 1, At: w.Now(), Actor: "alice", Payload: orgdomain.RepoSettingsChanged{Repo: rulesetRepo, AllowSquashMerge: &no, AllowRebaseMerge: &no}}
	if err := tw.org.Check(merges); !errors.Is(err, orgdomain.ErrLinearHistoryStranded) {
		t.Errorf("no linear merge under a linear history: %v, want %v", err, orgdomain.ErrLinearHistoryStranded)
	}
	if err := tw.proj.Rebuild(events); err != nil {
		t.Fatal(err)
	}
	tw.checkRulesets("whole", rulesetRepo, "main")
	tw.checkLayers("whole") // what each rule asks, before it can be asked
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	for id, want := range map[int64]prdomain.Ruleset{seq - 1: whole, seq: bare} {
		got, ok, err := r.RulesetByID(t.Context(), "alice", repoID(t, tw, rulesetRepo), id)
		if err != nil || !ok || !reflect.DeepEqual(got.Says, want) || len(got.BypassIDs) != len(want.Bypass) {
			t.Errorf("read back: %v %v\n got %+v\nwant %+v", ok, err, got, want)
		}
	}
	mender, _ := tw.org.AppID("mender")
	if got, _, _ := r.RulesetByID(t.Context(), "alice", repoID(t, tw, rulesetRepo), seq-1); !slices.Equal(got.BypassIDs, []int64{mender, 0}) {
		t.Errorf("the bypass actors' IDs: %v, want %d and 0", got.BypassIDs, mender)
	}
	if _, ok, err := r.RulesetByID(t.Context(), "alice", repoID(t, tw, rulesetRepo), 1); ok || err != nil {
		t.Errorf("a ruleset that isn't there: %v %v", ok, err)
	}
}
