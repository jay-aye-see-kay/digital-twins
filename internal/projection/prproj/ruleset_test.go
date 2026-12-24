package prproj_test

import (
	"errors"
	"fmt"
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

// checkRulesets compares a repository's rulesets, and those that match each ref,
// named in full, with the domain's.
func (w *twin) checkRulesets(step string, repo string, refs ...string) {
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
	for _, b := range refs {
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
	api.Ruleset("tags", prdomain.Ruleset{Target: prdomain.TargetTag, Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefAll}, Exclude: []string{"refs/tags/m*"}})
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
			tw.checkRulesets(string(ev.Type()), rulesetRepo, "refs/heads/main", "refs/heads/trunk", "refs/heads/release/1.0", "refs/heads/release/0.1", "refs/tags/main", "refs/tags/v1", "refs/notes/v1")
		}
	})
	got := tw.strings(`SELECT name || ' ' || (updated_at > created_at) FROM rulesets ORDER BY id`)
	if want := []string{"trunk 1", "named 0", "tags 0"}; !slices.Equal(got, want) {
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
func TestWholeRulesetIsStored(t *testing.T) { //nolint:funlen // everything a ruleset can say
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
			MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Rebase, Grouping: prdomain.HeadGreen, MaxBuild: 1, MinMerge: 2, MinMergeWait: 3, MaxMerge: 4, CheckTimeout: 5},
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
	tw.checkRulesets("whole", rulesetRepo, "refs/heads/main")
	tw.checkLayers("whole") // what each rule asks, before it can be asked
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	for id, want := range map[int64]prdomain.Ruleset{seq - 1: whole, seq: bare} {
		got, ok, err := r.RulesetByID(t.Context(), "alice", repoID(t, tw, rulesetRepo), id)
		if err != nil || !ok || !reflect.DeepEqual(got.Says, want) || len(got.BypassIDs) != len(want.Bypass) {
			t.Errorf("read back: %v %v\n got %+v\nwant %+v", ok, err, got, want)
		}
	}
	mender, _ := tw.org.AppID("mender")
	version, ok, err := r.RulesetVersion(t.Context(), "alice", repoID(t, tw, rulesetRepo), seq-1, seq-1)
	bob, _ := tw.org.UserID("bob")
	crew := tw.strings(`SELECT id FROM teams`)
	if err != nil || !ok || !reflect.DeepEqual(version.Ruleset.Says, whole) || !slices.Equal(version.Ruleset.BypassIDs, []int64{mender, 0}) ||
		fmt.Sprint(version.DismisserIDs) != fmt.Sprintf("[%d %d %s]", bob, mender, crew[0]) {
		t.Errorf("its version: %v %v %+v", ok, err, version)
	}
	if got, _, _ := r.RulesetByID(t.Context(), "alice", repoID(t, tw, rulesetRepo), seq-1); !slices.Equal(got.BypassIDs, []int64{mender, 0}) {
		t.Errorf("the bypass actors' IDs: %v, want %d and 0", got.BypassIDs, mender)
	}
	if _, ok, err := r.RulesetByID(t.Context(), "alice", repoID(t, tw, rulesetRepo), 1); ok || err != nil {
		t.Errorf("a ruleset that isn't there: %v %v", ok, err)
	}
}

// Each version of a ruleset stays as its event left it, with the IDs of who it
// named, whatever they are called now and though they are gone. A ruleset
// deleted has none, and no other ruleset's are among them.
func TestRulesetVersions(t *testing.T) { //nolint:funlen // one story, then what each version of it is
	t.Parallel()
	w := rulesetWorld()
	api := w.Repo(rulesetRepo).By("alice")
	crew := prdomain.Ruleset{
		Enforcement: prdomain.EnforcementActive, Include: []string{}, Exclude: []string{"refs/heads/x"},
		Bypass: []prdomain.BypassActor{{Team: "crew", Mode: prdomain.BypassAlways}, {OrgAdmins: true, Mode: prdomain.BypassPullRequest}},
	}
	api.Ruleset("named", crew).Ruleset("brief", prdomain.Ruleset{Enforcement: prdomain.EnforcementDisabled, Include: []string{}})
	night := "Night"
	w.Do("alice", orgdomain.TeamChanged{Org: "acme", Team: "crew", Name: &night})
	nobody := prdomain.Ruleset{Enforcement: prdomain.EnforcementDisabled, Include: []string{prdomain.RefAll}}
	api.Ruleset("named", nobody).DeleteRuleset("brief")
	w.Do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "night"})
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	var team int64
	made := map[string]eventlog.Event{}
	tw.replay(events, func(_ int, ev eventlog.Event) {
		switch p := ev.Payload.(type) {
		case orgdomain.TeamCreated:
			team = ev.Seq
		case prdomain.RepositoryRulesetCreated:
			made[p.Ruleset.Name] = ev
		case prdomain.RepositoryRulesetEdited:
			made["edited"] = ev
		}
	})
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	repo := repoID(t, tw, rulesetRepo)
	got, err := r.RulesetVersions(t.Context(), "alice", repo, made["named"].Seq)
	if err != nil || len(got) != 2 {
		t.Fatalf("versions: %v %+v", err, got)
	}
	crew.Name, nobody.Name = "named", "named"
	for i, want := range []struct {
		ev   eventlog.Event
		says prdomain.Ruleset
		ids  []int64
	}{{made["edited"], nobody, []int64{}}, {made["named"], crew, []int64{team, 0}}} {
		v := got[i]
		if v.ID != want.ev.Seq || !v.At.Equal(want.ev.At) || v.By.Login != "alice" || v.Ruleset.ID != made["named"].Seq ||
			!reflect.DeepEqual(v.Ruleset.Says, want.says.Kept()) || !slices.Equal(v.Ruleset.BypassIDs, want.ids) {
			t.Errorf("version %d: %+v\nwant %+v of %v by %v", i, v, want.says, want.ev.Seq, want.ids)
		}
	}
	if got, err := r.RulesetVersions(t.Context(), "alice", repo, made["brief"].Seq); err != nil || len(got) != 0 {
		t.Errorf("a deleted ruleset's: %v %+v", err, got)
	}
	if _, ok, err := r.RulesetVersion(t.Context(), "alice", repo, made["named"].Seq, made["brief"].Seq); ok || err != nil {
		t.Errorf("another ruleset's version: %v %v", ok, err)
	}
	before := tw.dump()
	if err := tw.proj.Rebuild(tw.log.Events()); err != nil {
		t.Fatal(err)
	}
	if tw.dump() != before {
		t.Error("a rebuild differs")
	}
}
