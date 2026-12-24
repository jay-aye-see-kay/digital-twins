package prproj_test

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// secondPattern is a rule's that matches no branch: its settings are main's
// second layer here, with those a ruleset may not have yet.
const secondPattern = "second/*"

// twoLayers is the module with one more system, which gives every main that has
// a layer the second rule as another. branch_layers takes it away each tick, as
// that rule isn't main's, so the systems below read what this one puts back.
type twoLayers struct{ *prproj.Module }

func (m twoLayers) Systems() []projection.System {
	systems := m.Module.Systems()
	i := slices.IndexFunc(systems, func(s projection.System) bool { return s.Name == "branch_layers" })
	return slices.Insert(systems, i+1, projection.System{Name: "second layer", Run: func(ctx context.Context, tx *sql.Tx, _ eventlog.Event) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO branch_layers (repo_id, branch, rule_id, approvals, dismiss_stale, code_owners, last_push, checks, strict, conversations, signatures, lock)
			SELECT l.repo_id, l.branch, r.id, r.approvals, r.dismiss_stale, r.code_owners, r.last_push, r.checks, r.strict, r.conversations, r.signatures, r.lock
			FROM branch_layers l JOIN branch_rules r ON r.repo_id = l.repo_id AND r.pattern = ?1 WHERE l.branch = 'main'
			ON CONFLICT DO NOTHING`, secondPattern)
		return err //nolint:wrapcheck // a test
	}})
}

func newTwoLayerTwin(t *testing.T) *twin {
	t.Helper()
	w := &twin{t: t}
	l, err := eventlog.New(nil, func() []eventlog.Domain {
		ds := domains.All()
		if w.pr == nil { // the log's own, as newTwin has it
			w.pr, _ = ds[1].(*prdomain.Domain)
		}
		return ds
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := projection.New(orgproj.New(), consistproj.New(), twoLayers{prproj.New()}, faultproj.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	l.Subscribe(p)
	p.Bind(func() (time.Time, error) { return w.now, nil })
	w.log, w.proj = l, p
	return w
}

// layers are acme/api main's in the domain, with the second rule after its own.
func (w *twin) layers() []prdomain.Layer {
	layers := w.pr.Layers("acme/api", "main")
	for _, r := range w.pr.Rules("acme/api") {
		if r.Pattern == secondPattern && len(layers) > 0 {
			layers = append(layers, prdomain.ProtectionLayer(r.ID, r.Pattern, r.Rule))
		}
	}
	return layers
}

// checkLayers compares main's layers, what they ask together and what that makes
// of acme/api#1, in the domain and the projection.
func (w *twin) checkLayers(what string) {
	w.t.Helper()
	layers := w.layers()
	w.sameLayers(what, "main", layers)
	bit := func(b bool) int { return map[bool]int{true: 1}[b] }
	a := prdomain.AsksOf(layers)
	p, ok := w.pr.PullUnder("acme/api", 1, layers)
	if !ok {
		return
	}
	verdict := fmt.Sprintf("%s/%d%s/%s%d%d%d%s", p.Decision.Value, bit(p.Decision.Asked), p.Decision.Unknown, p.ChecksGate, bit(a.Strict && !p.BaseInHead), bit(p.ConversationsOpen), bit(p.BaseLocked), p.Signatures)
	if got := w.pull(`COALESCE(p.review_decision, '') || '/' || p.review_asked || p.review_unknown || '/' || COALESCE(p.checks_gate, '') || p.checks_behind || p.conversations_open || p.base_locked || p.signatures`); got != verdict {
		w.t.Fatalf("%s: #1: projection %q, domain %q", what, got, verdict)
	}
}

// sameLayers compares the projection's layers of a branch of acme/api, and what
// they ask together, with the domain's.
func (w *twin) sameLayers(what, branch string, layers []prdomain.Layer) {
	w.t.Helper()
	bit := func(b bool) int { return map[bool]int{true: 1}[b] }
	reader := orgproj.NewReader(w.proj)
	repo, err := reader.Repo(w.t.Context(), "alice", "acme/api")
	if err != nil {
		w.t.Fatal(err)
	}
	_, got, err := prproj.NewReader(w.proj, reader).LayersFor(w.t.Context(), "alice", repo, branch)
	if err != nil || len(got) != len(layers) || len(got) > 0 && !reflect.DeepEqual(got, layers) {
		w.t.Fatalf("%s: layers of %s:\nprojection %+v (%v)\ndomain     %+v", what, branch, got, err, layers)
	}
	a, want := prdomain.AsksOf(layers), []string(nil)
	if len(layers) > 0 {
		want = []string{fmt.Sprint(a.Approvals, bit(a.DismissStale), bit(a.CodeOwners), bit(a.LastPush), bit(a.Checks), bit(a.Strict), bit(a.Conversations), bit(a.Signatures), bit(a.Lock), bit(a.Update))}
	}
	if got := w.strings(`SELECT concat_ws(' ', approvals, dismiss_stale, code_owners, last_push, checks, strict, conversations, signatures, lock, updates)
		FROM branch_asks WHERE branch = ?`, branch); !sameStrings(got, want) {
		w.t.Fatalf("%s: asks of %s: projection %v, domain %v", what, branch, got, want)
	}
}

// TestRulesetLayersAgree: rulesets made, changed and taken away, beside a
// protection rule and as branches, the default one and a pull request's base
// come and go: the domain and the projection have the same layers for each
// branch after every event, and a rebuild makes the same tables.
func TestRulesetLayersAgree(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, false, false))
	on := func(rules prdomain.RulesetRules, include ...string) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: include, Rules: rules}
	}
	all := prdomain.RulesetRules{Creation: true, Deletion: true, NonFastForward: true}
	kept, still := prdomain.RulesetRules{Deletion: true}, prdomain.RulesetRules{NonFastForward: true}
	off := on(all, prdomain.RefAll)
	off.Enforcement = prdomain.EnforcementDisabled
	trunk := "feature"
	api.By("alice").
		Ruleset("default", on(kept, prdomain.RefDefaultBranch)).
		Ruleset("empty", on(prdomain.RulesetRules{}, prdomain.RefAll)).
		Ruleset("all", on(still, prdomain.RefAll)).
		Ruleset("release", on(all, "refs/heads/release/**/*"))
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", DefaultBranch: &trunk})
	api.Unprotect("main").Ruleset("all", off).Protect("main", asking(2, false, false, false))
	api.Branch("side").From("main").By("bob").Push(story.Commit("Side").File("s.txt", "s\n"))
	api.By("alice").RenameBranch("side", "away").Ruleset("all", on(all, prdomain.RefAll)).Ruleset("empty", on(kept, "refs/heads/main"))
	pr.By("erin").Approve("")
	api.By("alice").DeleteRuleset("default").Ruleset("release", on(prdomain.RulesetRules{}, prdomain.RefAll)).DeleteRuleset("empty")
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw, most := newTwin(t), 0
	tw.replay(events, func(i int, ev eventlog.Event) {
		tw.now = ev.At
		if _, there := tw.org.Repo("acme/api"); !there {
			return
		}
		what := fmt.Sprintf("event %d (%s)", i+1, ev.Type())
		tw.checkLayers(what)
		for _, b := range tw.strings(`SELECT name FROM git_branches ORDER BY name`) {
			layers := tw.pr.Layers("acme/api", b)
			tw.sameLayers(what, b, layers)
			most = max(most, len(layers))
		}
		if gone := tw.strings(`SELECT branch FROM branch_layers WHERE branch NOT IN (SELECT name FROM git_branches)`); len(gone) > 0 {
			t.Fatalf("%s: layers of branches that are gone: %v", what, gone)
		}
	})
	if most != 3 {
		t.Errorf("at most %d layers on a branch, want 3", most)
	}
	before := tw.dump()
	if err := tw.proj.Rebuild(tw.log.Events()); err != nil {
		t.Fatal(err)
	}
	if tw.dump() != before {
		t.Error("a rebuild differs")
	}
}

// TestRulesetBypassAgrees: rulesets whose bypass actors are of each kind, given,
// changed and taken away, as people gain and lose the roles and teams listed:
// after every event the domain and the projection have the same layers, see each
// person the same, and so let the same people past each block.
func TestRulesetBypassAgrees(t *testing.T) {
	t.Parallel()
	w, api, _ := askedWorld(asking(1, false, false, false))
	w.Do("alice", orgdomain.AppRegistered{Slug: "ruler", Name: "Ruler", Owner: "acme"})
	w.Do("alice", orgdomain.AppInstalled{App: "ruler", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "write"}})
	const always, merges = prdomain.BypassAlways, prdomain.BypassPullRequest
	rules := prdomain.RulesetRules{Creation: true, Update: &prdomain.UpdateRule{}, Deletion: true}
	set := func(name string, bypass ...prdomain.BypassActor) {
		api.By("alice").Ruleset(name, prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefAll}, Rules: rules, Bypass: bypass})
	}
	set("one", prdomain.BypassActor{Role: orgdomain.Write, Mode: always}, prdomain.BypassActor{OrgAdmins: true, Mode: merges})
	set("two", prdomain.BypassActor{Team: "web", Mode: merges}, prdomain.BypassActor{User: "bob", Mode: always}, prdomain.BypassActor{App: "ruler", Mode: always})
	w.Do("alice", orgdomain.CollaboratorPermissionChanged{Repo: "acme/api", User: "erin", Permission: orgdomain.Maintain})
	api.By("bob").RenameBranch("feature", "topic") // always past both
	set("one", prdomain.BypassActor{Role: orgdomain.Admin, Mode: always}, prdomain.BypassActor{Team: "web", Mode: always})
	w.Do("alice", orgdomain.TeamMemberRemoved{Org: "acme", Team: "crew", Member: "carol"})
	set("two")
	api.By("alice").DeleteRuleset("two")
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw, seen := newTwin(t), map[string]bool{}
	tw.replay(events, func(i int, ev eventlog.Event) {
		tw.now = ev.At
		if _, there := tw.org.Repo("acme/api"); !there || len(tw.pr.Rulesets("acme/api")) == 0 {
			return
		}
		what := fmt.Sprintf("event %d (%s)", i+1, ev.Type())
		tw.checkLayers(what)
		reader := orgproj.NewReader(tw.proj)
		for _, login := range []string{"alice", "bob", "carol", "erin", "dave"} {
			repo, err := reader.Repo(t.Context(), orgproj.Viewer(login), "acme/api")
			if err != nil {
				t.Fatal(err)
			}
			got, layers, err := prproj.NewReader(tw.proj, reader).LayersFor(t.Context(), orgproj.Viewer(login), repo, "main")
			if err != nil {
				t.Fatal(err)
			}
			want := tw.pr.RuleActor("acme/api", login)
			if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
				t.Fatalf("%s: the projection has %+v, the domain %+v", what, got, want)
			}
			for _, l := range layers {
				for _, atMerge := range []bool{true, false} {
					seen[fmt.Sprint(prdomain.WhoPasses(got, l, prdomain.BlockUpdate, atMerge))] = true
				}
			}
		}
	})
	if len(seen) < 3 {
		t.Errorf("only these ways past: %v", seen)
	}
	before := tw.dump()
	if err := tw.proj.Rebuild(tw.log.Events()); err != nil {
		t.Fatal(err)
	}
	if tw.dump() != before {
		t.Error("a rebuild differs")
	}
}

// TestTwoLayersAgree: under each pair of rules, the domain and the projection
// have the same layers and make the same of a pull request with something for
// each block to hold.
func TestTwoLayersAgree(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, false, false))
	api.Protect(secondPattern, asking(1, false, false, false))
	app := w.Org("tools", "alice").App("ci", "CI")
	pr.By("erin").Approve("")
	pr.By("carol").ReviewComment("", story.Inline("a.go", 1, "Why?"))
	api.Status(api.RefSHA("feature"), "passed").By("bob").Success()
	api.Branch("main").By("alice").Push(story.Commit("Base").File("z.txt", "zz\n"))
	strict := checking("passed")
	strict.Checks.Strict = true
	id := app.ID()
	pinned := prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "passed", AppID: &id}}}}
	rules := []prdomain.ProtectionRule{
		{},
		asking(2, false, false, true),
		asking(0, true, false, false),
		asking(1, false, true, false),
		strict,
		pinned,
		checking("passed", "missing"),
		{Conversations: true, Lock: true},
		{Signatures: true, LinearHistory: true},
	}
	for _, a := range rules {
		for _, b := range rules {
			api.By("alice").Protect("main", a)
			api.By("alice").Protect(secondPattern, b)
		}
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwoLayerTwin(t)
	tw.replay(events, func(i int, ev eventlog.Event) {
		tw.now = ev.At
		if i > 20 {
			tw.checkLayers(fmt.Sprintf("event %d (%s)", i+1, ev.Type()))
		}
	})
	if n := len(tw.layers()); n != 2 {
		t.Errorf("main ends with %d layers, want 2", n)
	}
}

// TestTwoLayersHoldAPull is what a pull request reads under two layers: the
// strictest of each.
func TestTwoLayersHoldAPull(t *testing.T) {
	t.Parallel()
	w, api, pr := askedWorld(asking(1, false, false, false))
	api.By("alice").Protect(secondPattern, asking(2, false, false, true))
	tw := newTwoLayerTwin(t)
	applied := 0
	want := func(step, verdict string) {
		t.Helper()
		events, err := w.Events()
		if err != nil {
			t.Fatal(err)
		}
		tw.replay(events[applied:], func(_ int, ev eventlog.Event) { tw.now = ev.At })
		applied = len(events)
		if got := tw.pull(`COALESCE(p.review_decision, '') || ' ' || COALESCE(p.checks_gate, '-')`); got != verdict {
			t.Errorf("%s: %q, want %q", step, got, verdict)
		}
	}
	pr.By("erin").Approve("")
	want("one approval of the two the second asks for", "REVIEW_REQUIRED -")
	pr.By("carol").Approve("")
	want("two", "APPROVED -")
	api.Branch("feature").By("bob").Push(story.Commit("More").File("b.txt", "b\n"))
	want("a push, which the second dismisses approvals for", "REVIEW_REQUIRED -")
	api.By("alice").Protect("main", checking("a")).Protect(secondPattern, checking("b"))
	api.Status(api.RefSHA("feature"), "a").By("bob").Success()
	want("the check of one", " blocked")
	api.Status(api.RefSHA("feature"), "b").By("bob").Success()
	want("and of the other", " -")
}

// TestRulesetsHoldAPullAlike: under every pair of rulesets with a pull request or
// updates among their rules, beside a protection rule, the domain and the projection
// make the same of a pull request, and its merge state is BLOCKED whenever nobody
// may update the base.
func TestRulesetsHoldAPullAlike(t *testing.T) { //nolint:funlen // one world, event by event
	t.Parallel()
	w, api, pr := askedWorld(asking(2, false, false, false))
	pr.By("erin").Approve("")
	pr.By("carol").ReviewComment("", story.Inline("a.go", 1, "Why?"))
	asks := func(reviews prdomain.ProtectionRule, conversations bool, methods ...gitmodel.MergeMethod) prdomain.RulesetRules {
		return prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{Reviews: *reviews.Reviews, Conversations: conversations, Methods: methods}}
	}
	named := asks(asking(0, false, false, false), false)
	named.PullRequest.Reviews.Dismissers = &prdomain.ActorList{Users: []string{"carol"}}
	update := prdomain.RulesetRules{Update: &prdomain.UpdateRule{}}
	rules := []prdomain.RulesetRules{
		{},
		update,
		named,
		asks(asking(1, false, false, false), false, gitmodel.Squash),
		asks(asking(3, false, false, true), false),
		asks(asking(0, true, false, false), false),
		asks(asking(1, false, true, false), true),
	}
	on := func(r prdomain.RulesetRules) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: r}
	}
	for i, a := range rules {
		for _, b := range rules {
			api.By("alice").Ruleset("a", on(a)).Ruleset("b", on(b))
		}
		if i == 1 {
			api.Unprotect("main")
		}
		// An approval, and a push, which some of them dismiss it for.
		pr.By("alice").Approve("")
		api.Branch("feature").By("bob").Push(story.Commit("More").File("n.txt", strconv.Itoa(i)))
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw, blocked := newTwin(t), 0
	reader := orgproj.NewReader(tw.proj)
	tw.replay(events, func(i int, ev eventlog.Event) {
		tw.now = ev.At
		if i < 20 {
			return
		}
		tw.checkLayers(fmt.Sprintf("event %d (%s)", i+1, ev.Type()))
		if !prdomain.AsksOf(tw.pr.Layers("acme/api", "main")).Update {
			return
		}
		tw.now = ev.At.Add(time.Hour) // mergeable is known
		p, err := prproj.NewReader(tw.proj, reader).Pull(t.Context(), "alice", "acme/api", 1)
		if err != nil || p.MergeState() != prproj.MergeStateBlocked {
			t.Fatalf("event %d: %s, %v under update, want BLOCKED", i+1, p.MergeState(), err)
		}
		tw.now = ev.At
		blocked++
	})
	if blocked < len(rules) {
		t.Errorf("only %d events under update", blocked)
	}
	before := tw.dump()
	if err := tw.proj.Rebuild(tw.log.Events()); err != nil {
		t.Fatal(err)
	}
	if tw.dump() != before {
		t.Error("a rebuild differs")
	}
}

// TestRulesetsCheckAPullAlike: under every pair of rulesets with checks or a linear
// history among their rules, beside a protection rule with a check and then without
// it, the domain and the projection make the same of a pull request's checks as
// they are reported, and of its base moving ahead.
func TestRulesetsCheckAPullAlike(t *testing.T) { //nolint:funlen // one world, event by event
	t.Parallel()
	w, api, _ := askedWorld(checking("passed", "own"))
	app := w.Org("tools", "alice").App("ci", "CI")
	id, yes := app.ID(), true
	checks := func(strict bool, required ...prdomain.RequiredCheck) prdomain.RulesetRules {
		return prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Strict: strict, Required: required, NotOnCreate: &yes}}
	}
	passed, missing, pinned := prdomain.RequiredCheck{Context: "passed"}, prdomain.RequiredCheck{Context: "missing"}, prdomain.RequiredCheck{Context: "passed", AppID: &id}
	rules := []prdomain.RulesetRules{
		{LinearHistory: true},
		checks(true),
		checks(true, passed),
		checks(false, passed, missing),
		checks(false, pinned),
	}
	on := func(r prdomain.RulesetRules) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: r}
	}
	for i, a := range rules {
		for _, b := range rules {
			api.By("alice").Ruleset("a", on(a)).Ruleset("b", on(b))
		}
		status := api.Status(api.RefSHA("feature"), "passed").By("bob")
		switch i {
		case 1:
			api.By("alice").Unprotect("main").DeleteRuleset("a").DeleteRuleset("b")
			api.Branch("main").By("alice").Push(story.Commit("Base").File("z.txt", "zz\n"))
			status.Success()
		case 2:
			status.Failure()
		case 3:
			status.Pending()
		default:
			status.Success()
		}
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw, states := newTwin(t), map[string]bool{}
	tw.replay(events, func(i int, ev eventlog.Event) {
		tw.now = ev.At
		if _, there := tw.pr.PullUnder("acme/api", 1, nil); !there {
			return
		}
		tw.checkLayers(fmt.Sprintf("event %d (%s)", i+1, ev.Type()))
		states[tw.pull(`COALESCE(p.checks_gate, '') || p.checks_behind`)] = true
	})
	for _, want := range []string{"0", "1", "blocked0", "blocked1"} {
		if !states[want] {
			t.Errorf("no event left the checks %q: %v", want, states)
		}
	}
	before := tw.dump()
	if err := tw.proj.Rebuild(tw.log.Events()); err != nil {
		t.Fatal(err)
	}
	if tw.dump() != before {
		t.Error("a rebuild differs")
	}
}

// TestRulesetsSignAPullAlike: rulesets that ask for signatures come, go and join a
// protection rule that does, as a pull request's head is replaced by commits of
// each kind: the domain and the projection make the same of it after every event,
// and it reads BLOCKED under an unsigned one and UNKNOWN under one that can't be
// verified.
func TestRulesetsSignAPullAlike(t *testing.T) {
	t.Parallel()
	w, api, _ := askedWorld(prdomain.ProtectionRule{})
	tree := gitmodel.NewObject("tree", nil)
	by := gitmodel.Signature{Name: "Bob", Email: "bob@example.com", When: w.Now()}
	signed := gitmodel.NewObject("commit", gitmodel.CommitObject{
		Tree: tree.SHA, Parents: []string{api.RefSHA("main")}, Author: by, Committer: by, Message: "Signed\n",
		Extra: []gitmodel.Header{{Key: "gpgsig", Value: "-----BEGIN PGP SIGNATURE-----\n\nabc\n-----END PGP SIGNATURE-----"}},
	}.Encode())
	unsigned := api.RefSHA("feature")
	api.By("bob").CreateRef(gitmodel.HeadsPrefix+"web", "main")
	w.Do("bob", prdomain.BranchCommitted{Repo: "acme/api", Branch: "web", ExpectedHeadID: api.RefSHA("web"), Headline: "Commit", Additions: []prdomain.File{{Path: "web.txt", ContentBase64: "aGkK"}}})
	set := func(on bool) {
		api.By("alice").Ruleset("a", prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: []string{prdomain.RefDefaultBranch}, Rules: prdomain.RulesetRules{Signatures: on, Deletion: true}})
	}
	head := func(sha string, objects ...prdomain.PushedObject) {
		w.Do("bob", prdomain.RefUpdated{Repo: "acme/api", Ref: gitmodel.HeadsPrefix + "feature", SHA: sha, Force: true, Objects: objects})
	}
	set(true)
	for _, protected := range []bool{false, true} {
		api.By("alice").Protect("main", prdomain.ProtectionRule{Signatures: protected})
		head(signed.SHA, prdomain.NewPushedObject(tree), prdomain.NewPushedObject(signed))
		set(false)
		head(api.RefSHA("web"))
		set(true)
		head(unsigned)
	}
	trunk := "web"
	api.By("alice").Unprotect("main")
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", DefaultBranch: &trunk})
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw, seen := newTwin(t), map[string]string{}
	tw.replay(events, func(i int, ev eventlog.Event) {
		tw.now = ev.At
		if _, there := tw.pr.PullUnder("acme/api", 1, nil); !there {
			return
		}
		tw.checkLayers(fmt.Sprintf("event %d (%s)", i+1, ev.Type()))
		tw.now = ev.At.Add(time.Hour) // mergeable is known
		p, err := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj)).Pull(t.Context(), "alice", "acme/api", 1)
		if err != nil {
			t.Fatal(err)
		}
		seen[tw.pull(`p.signatures`)] += p.MergeState() + " "
		tw.now = ev.At
	})
	for is, want := range map[string]string{"unsigned": "BLOCKED", "unverifiable": "UNKNOWN"} {
		if seen[is] == "" || strings.ReplaceAll(seen[is], want+" ", "") != "" {
			t.Errorf("%s: %q, want %s alone", is, seen[is], want)
		}
	}
	before := tw.dump()
	if err := tw.proj.Rebuild(tw.log.Events()); err != nil {
		t.Fatal(err)
	}
	if tw.dump() != before {
		t.Error("a rebuild differs")
	}
}
