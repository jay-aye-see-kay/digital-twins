package prdomain_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const rulesetRepo = "acme/api"

// ruling is an active ruleset on main with these rules.
func ruling(name string, rules prdomain.RulesetRules) prdomain.Ruleset {
	return prdomain.Ruleset{Name: name, Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/main"}, Rules: rules}
}

func makeRuleset(r prdomain.Ruleset) prdomain.RepositoryRulesetCreated {
	return prdomain.RepositoryRulesetCreated{Repo: rulesetRepo, Ruleset: r}
}

// Each form a condition may take against each kind of name. main is the default
// branch.
func TestRulesetMatches(t *testing.T) {
	t.Parallel()
	branches := []string{"main", "Main", "maintenance", "release/1.0", "release/2.0/hotfix", ".hidden", "wip/.hidden"}
	const all = "main Main maintenance release/1.0 release/2.0/hotfix .hidden wip/.hidden"
	for _, c := range []struct {
		include, exclude, want string // names with spaces between
	}{
		{"", "", ""},
		{"", "~ALL", ""},
		{"~ALL", "", all},
		{"~DEFAULT_BRANCH", "", "main"},
		{"refs/heads/main", "", "main"},
		{"refs/heads/main refs/heads/release/1.0", "", "main release/1.0"},
		{"refs/heads/gone", "", ""},
		{"refs/heads/main*", "", "main maintenance"},
		{"refs/heads/?ain", "", "main Main"},
		{"refs/heads/[Mm]ain", "", "main Main"},
		{"refs/heads/[!m]ain", "", "Main"},
		{"refs/heads/*", "", "main Main maintenance"},
		{"refs/heads/**", "", "main Main maintenance"},
		{"refs/heads/*/*", "", "release/1.0"},
		{"refs/heads/release/**/*", "", "release/1.0 release/2.0/hotfix"},
		{"refs/heads/**/*", "", "main Main maintenance release/1.0 release/2.0/hotfix"},
		{"~ALL", "~DEFAULT_BRANCH", "Main maintenance release/1.0 release/2.0/hotfix .hidden wip/.hidden"},
		{"~ALL", "refs/heads/**/* refs/heads/.hidden", "wip/.hidden"},
		{"~DEFAULT_BRANCH", "refs/heads/m*", ""},
		{"refs/heads/main", "refs/heads/main", ""},
		{"~ALL", "~ALL", ""},
	} {
		var got []string
		for _, b := range branches {
			if prdomain.RulesetMatches(strings.Fields(c.include), strings.Fields(c.exclude), "main", gitmodel.HeadsPrefix+b) {
				got = append(got, b)
			}
		}
		if !slices.Equal(got, strings.Fields(c.want)) {
			t.Errorf("include %q, exclude %q: matches %q, want %q", c.include, c.exclude, got, c.want)
		}
	}
}

// seeded loads the world's log with one more line, by alice, and returns what
// that line is refused with.
func seeded(t *testing.T, w *story.World, typ, payload string) error {
	t.Helper()
	jsonl, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf(`{"at":%q,"actor":"alice","type":%q,"payload":%s}`, w.Now().Format("2006-01-02T15:04:05Z"), typ, payload)
	_, err = eventlog.Load(strings.NewReader(strings.TrimSpace(string(jsonl))+"\n"+line+"\n"), nil, domains.All)
	return err //nolint:wrapcheck // a test
}

// Everything the twin refuses of a ruleset is refused by name from a seed, in a
// disabled one too.
func TestRulesetRefusedByNameFromASeed(t *testing.T) {
	t.Parallel()
	w := base()
	w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Hidden", Privacy: orgdomain.TeamSecret})
	type refusal struct{ part, want string } // part is JSON merged into a ruleset without rules
	rule := func(typ, params string) refusal {
		return refusal{fmt.Sprintf(`"rules":{%q:%s}`, typ, params), typ}
	}
	condition := func(pattern string) refusal {
		return refusal{fmt.Sprintf(`"include":[%q]`, pattern), "R"}
	}
	bypass := func(who, want string) refusal { return refusal{`"bypass":[{` + who + `,"mode":"always"}]`, want} }
	cases := []refusal{
		{`"target":"tag","include":["refs/heads/v1"]`, "R1"},
		{`"target":"tag","include":["v1"]`, "R1"},
		{`"target":"tag","include":["refs/tags/v[^1]"]`, "R1"},
		{`"target":"tag","exclude":["~DEFAULT_BRANCH"]`, "R150"},
		{`"target":"tag","rules":{"pull_request":{"reviews":{}}}`, "R151"},
		{`"target":"tag","rules":{"checks":{"required":[{"context":"ci"}]}}`, "R151"},
		{`"target":"tag","rules":{"linear_history":true}`, "R151"},
		{`"target":"tag","rules":{"tag_name_pattern":{}}`, "the rule tag_name_pattern"},
		{`"target":"tag","bypass":[{"role":"admin","mode":"pull_request"}]`, "R152"},
		{`"target":"push"`, "the target push"},
		{`"target":"repository"`, "the target repository"},
		{`"enforcement":"evaluate"`, "the enforcement evaluate"},
		{`"bypass":[{"role":"admin","mode":"exempt"}]`, "the bypass mode exempt"},
		bypass(`"deploy_keys":true`, "a deploy key"),
		bypass(`"role":"triage"`, `the role "triage"`),
		bypass(`"team":"hidden"`, `the secret team "hidden"`),
		bypass(`"user":"dave"`, `the user "dave"`),
		{`"bypass":[{"role":"admin","mode":"always"},{"role":"admin","mode":"pull_request"}]`, "twice"},
		{`"rules":{"pull_request":{"reviews":{"approvals":1},"required_reviewers":[]}}`, "required_reviewers"},
		{`"rules":{"pull_request":{"reviews":{"approvals":1},"methods":[]}}`, "no merge method"},
		{`"rules":{"checks":{"required":[{"context":"a"},{"context":"a"}]}}`, `context "a" required twice`},
		{`"include":null`, "no include condition"},
		condition("main"), condition("refs/tags/v1"), condition("refs/*/main"), condition("~MAIN"),
		condition(`refs/heads/a\*`), condition("refs/heads/[^a]"), condition("refs/heads/a b"), condition("refs/heads/"),
		{`"rules":{"deletion":true},"bypass":[{"role":"admin","mode":"exempt"}]`, "the bypass mode exempt"},
	}
	cases = slices.Grow(cases, len(prdomain.UnmodelledRuleTypes()))
	for _, typ := range prdomain.UnmodelledRuleTypes() {
		cases = append(cases, rule(typ, `{"operator":"starts_with"}`))
	}
	for _, enforcement := range []string{"active", "disabled"} {
		for _, c := range cases {
			// A key given twice takes the later value.
			payload := fmt.Sprintf(`{"repo":"acme/api","ruleset":{"name":"r","enforcement":%q,"include":["~ALL"],%s}}`, enforcement, c.part)
			err := seeded(t, w, "repository_ruleset_created", payload)
			if !errors.Is(err, prdomain.ErrRulesetUnmodelled) || !errors.Is(err, eventlog.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s, %s:\n got %v\nwant ErrRulesetUnmodelled, naming %q", enforcement, c.part, err, c.want)
			}
		}
	}
	if err := seeded(t, w, "repository_ruleset_created", `{"repo":"acme/api","ruleset":{"name":"r","enforcement":"active","include":[],"rules":{"deletions":true}}}`); err == nil || errors.Is(err, prdomain.ErrRulesetUnmodelled) || !strings.Contains(err.Error(), "deletions") {
		t.Errorf("a rule's name misspelt: %v, want an unknown field", err)
	}
}

// Who may make, edit and delete a ruleset, on what, and what a ruleset may be.
func TestRepositoryRulesetEvents(t *testing.T) {
	t.Parallel()
	none := prdomain.RulesetRules{}
	made := func(names ...string) func(*story.World) {
		return func(w *story.World) {
			for _, n := range names {
				w.Repo(rulesetRepo).By("alice").Ruleset(n, ruling("", none))
			}
		}
	}
	many := make([]string, prdomain.MaxRulesets)
	for i := range many {
		many[i] = fmt.Sprintf("r%d", i)
	}
	with := func(change func(*prdomain.Ruleset)) eventlog.Payload {
		r := ruling("r", none)
		change(&r)
		return makeRuleset(r)
	}
	plan := func(name string) func(*story.World) { return acmePlan{name}.on }
	secret := prdomain.RepositoryRulesetCreated{Repo: "acme/secret", Ruleset: ruling("r", none)}
	ruledSecret := func(w *story.World) {
		plan("team")(w)
		w.Repo("acme/secret").By("alice").Ruleset("r", ruling("", none))
	}
	for _, c := range []rejection{
		{"an admin", nil, "alice", makeRuleset(ruling("r", none)), nil},
		{"disabled", nil, "alice", with(func(r *prdomain.Ruleset) { r.Enforcement = prdomain.EnforcementDisabled }), nil},
		{"matching nothing", nil, "alice", with(func(r *prdomain.Ruleset) { r.Include = []string{} }), nil},
		{"a writer", nil, "bob", makeRuleset(ruling("r", none)), eventlog.ErrNotAllowed},
		{"an App without administration", nil, "builder[bot]", makeRuleset(ruling("r", none)), eventlog.ErrNotAllowed},
		{"no name", nil, "alice", makeRuleset(ruling(" ", none)), eventlog.ErrInvalid},
		{"no enforcement", nil, "alice", with(func(r *prdomain.Ruleset) { r.Enforcement = "" }), eventlog.ErrInvalid},
		{"a target that isn't one", nil, "alice", with(func(r *prdomain.Ruleset) { r.Target = "branches" }), eventlog.ErrInvalid},
		{"a name taken", made("r"), "alice", makeRuleset(ruling("r", none)), eventlog.ErrExists},
		{"a name taken but for its case", made("R"), "alice", makeRuleset(ruling("r", none)), prdomain.ErrRulesetUnmodelled},
		{"the 75th", made(many[1:]...), "alice", makeRuleset(ruling("r", none)), nil},
		{"the 76th", made(many...), "alice", makeRuleset(ruling("r", none)), prdomain.ErrTooManyRulesets},

		{"free", plan("free"), "alice", secret, prdomain.ErrProtectionPlan},
		{"team", plan("team"), "alice", secret, nil},
		{"no plan set", nil, "alice", secret, prdomain.ErrRulesetUnmodelled},
		{"lowered over a ruleset", ruledSecret, orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: orgdomain.PlanFree}, orgdomain.ErrRulesStranded},

		{"edited, not there", nil, "alice", prdomain.RepositoryRulesetEdited{Repo: rulesetRepo, ID: 1, Ruleset: ruling("r", none)}, eventlog.ErrReference},
		{"deleted, not there", nil, "alice", prdomain.RepositoryRulesetDeleted{Repo: rulesetRepo, ID: 1}, eventlog.ErrReference},
	} {
		c.run(t)
	}
}

// What the rulesets about creations, deletions and force pushes refuse, whoever
// asks: none of them has a bypass yet. Those with a protection rule beside them
// are refused with both's violations (R10).
func TestUnderRulesets(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	on := func(rules prdomain.RulesetRules, include ...string) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: prdomain.EnforcementActive, Include: include, Rules: rules}
	}
	off := on(prdomain.RulesetRules{Deletion: true}, prdomain.RefAll)
	off.Enforcement = prdomain.EnforcementDisabled
	spared := on(prdomain.RulesetRules{Deletion: true}, prdomain.RefAll)
	spared.Exclude = []string{"refs/heads/loose"}
	kept, made, still := prdomain.RulesetRules{Deletion: true}, prdomain.RulesetRules{Creation: true}, prdomain.RulesetRules{NonFastForward: true}
	under := func(sets ...prdomain.Ruleset) func(*story.World) {
		return func(w *story.World) {
			for i, r := range sets {
				w.Repo(rulesetRepo).By("alice").Ruleset(fmt.Sprintf("r%d", i), r)
			}
		}
	}
	protected := func(r prdomain.ProtectionRule, sets ...prdomain.Ruleset) func(*story.World) {
		return func(w *story.World) {
			w.Repo(rulesetRepo).By("alice").Protect("loose", r)
			under(sets...)(w)
		}
	}
	// loose has a commit main hasn't.
	world := func(setup func(*story.World)) *story.World {
		w := base()
		w.Repo(rulesetRepo).Branch("loose").From("main").By("bob").Push(story.Commit("Loose").File("l.txt", "l\n"))
		if setup != nil {
			setup(w)
		}
		return w
	}
	sha := func(branch string) string { return world(nil).Repo(rulesetRepo).RefSHA(branch) }
	main, loose := sha("main"), sha("loose")
	const ref = "refs/heads/loose"
	remove := prdomain.RefDeleted{Repo: rulesetRepo, Ref: ref}
	create := prdomain.RefCreated{Repo: rulesetRepo, Ref: "refs/heads/new", SHA: main}
	force := prdomain.RefUpdated{Repo: rulesetRepo, Ref: ref, SHA: main, Force: true}
	forward := prdomain.RefUpdated{Repo: rulesetRepo, Ref: "refs/heads/main", SHA: loose}
	rename := prdomain.BranchRenamed{Repo: rulesetRepo, Branch: "loose", NewName: "new"}
	const noDeletion, noCreation, noForce = "Cannot delete this branch", "Cannot create ref due to creations being restricted.", "Cannot force-push to this branch"
	for _, c := range []struct {
		name  string
		setup func(*story.World)
		p     eventlog.Payload
		want  string // RulesetWords, "" for taken, "R9" for refused by name
	}{
		{"a deletion", under(on(kept, prdomain.RefAll)), remove, violationsFound(noDeletion)},
		{"a deletion, the ruleset off", under(off), remove, ""},
		{"a deletion, the branch excluded", under(spared), remove, ""},
		{"a deletion, another rule", under(on(still, prdomain.RefAll), on(made, prdomain.RefAll)), remove, ""},
		{"a deletion, twice", under(on(kept, prdomain.RefAll), on(kept, ref)), remove, violationsFound(noDeletion)},
		{"a deletion, only the ruleset", protected(prdomain.ProtectionRule{Deletions: true}, on(kept, ref)), remove, violationsFound(noDeletion)},
		{"a deletion, both", protected(prdomain.ProtectionRule{Lock: true}, on(kept, ref)), remove, violationsFound(prdomain.MsgLocked, noDeletion)},
		{"a creation", under(on(made, "refs/heads/n*")), create, violationsFound(noCreation)},
		{"a creation, another name", under(on(made, ref)), create, ""},
		{"a creation, another rule", under(on(kept, prdomain.RefAll), on(still, prdomain.RefAll)), create, ""},
		{"a force push", under(on(still, ref)), force, violationsFound(noForce)},
		{"a force push, allowed by protection", protected(prdomain.ProtectionRule{ForcePushes: true}, on(still, ref)), force, violationsFound(noForce)},
		{"a force push, both", protected(reviewing(1), on(still, ref)), force, violationsFound("Changes must be made through a pull request.", noForce)},
		{"a force push, another rule", under(on(made, prdomain.RefAll), on(kept, prdomain.RefAll)), force, ""},
		{"a fast-forward", under(on(prdomain.RulesetRules{Creation: true, Deletion: true, NonFastForward: true}, prdomain.RefAll)), forward, ""},
		{"a rename", under(on(still, ref)), rename, "R9"},
		{"a rename onto a name", under(on(still, "refs/heads/new")), rename, "R9"},
		{"a rename, another branch's", under(on(still, "refs/heads/main")), rename, ""},
		{"a rename, no rules", under(on(prdomain.RulesetRules{}, prdomain.RefAll)), rename, ""},
	} {
		for _, actor := range []string{"alice", "bob"} { // an admin, a writer
			w := world(c.setup)
			w.Do(actor, c.p)
			err := w.Err()
			switch c.want {
			case "":
				if err != nil {
					t.Errorf("%s by %s: %v", c.name, actor, err)
				}
				continue
			case "R9":
				if !errors.Is(err, prdomain.ErrRulesetUnmodelled) || !strings.Contains(prdomain.RulesetCase(err), "(R9)") {
					t.Errorf("%s by %s: %v, want it refused as R9", c.name, actor, err)
				}
				continue
			}
			if actor == "alice" && strings.Contains(c.name, "both") {
				continue // past the protection rule
			}
			if !errors.Is(err, prdomain.ErrBranchProtected) || !prdomain.RulesetRefused(err) || prdomain.RulesetWords(err) != c.want {
				t.Errorf("%s by %s: %q (%v)\nwant %q", c.name, actor, prdomain.RulesetWords(err), err, c.want)
			}
		}
	}
	w := world(protected(reviewing(1), on(kept, ref)))
	w.Do("bob", force)
	if err := w.Err(); !errors.Is(err, prdomain.ErrBranchProtected) || prdomain.RulesetRefused(err) {
		t.Errorf("a force push that protection alone refuses: %v, blamed on a ruleset", err)
	}
}

// Who a ruleset may let past.
func TestRulesetBypassActors(t *testing.T) {
	t.Parallel()
	passing := func(b prdomain.BypassActor) eventlog.Payload {
		b.Mode = prdomain.BypassAlways
		r := ruling("r", prdomain.RulesetRules{})
		r.Bypass = []prdomain.BypassActor{b}
		return makeRuleset(r)
	}
	for _, c := range []rejection{
		{"an admin", nil, "alice", passing(prdomain.BypassActor{Role: orgdomain.Admin}), nil},
		{"the owners", nil, "alice", passing(prdomain.BypassActor{OrgAdmins: true}), nil},
		{"an App", nil, "alice", passing(prdomain.BypassActor{App: "builder"}), nil},
		{"a user", nil, "alice", passing(prdomain.BypassActor{User: "bob"}), nil},
		{"nobody", nil, "alice", passing(prdomain.BypassActor{}), eventlog.ErrInvalid},
		{"two at once", nil, "alice", passing(prdomain.BypassActor{User: "bob", App: "builder"}), eventlog.ErrInvalid},
		{"a user who isn't there", nil, "alice", passing(prdomain.BypassActor{User: "ghost"}), eventlog.ErrReference},
		{"an App that isn't installed", func(w *story.World) {
			w.Do("alice", orgdomain.AppUninstalled{Org: "acme", App: "builder"})
		}, "alice", passing(prdomain.BypassActor{App: "builder"}), prdomain.ErrBypassAppNotInstalled},
	} {
		c.run(t)
	}
}

// A ruleset keeps its ID, and its place, when it is edited; it can take its own
// name again but not another's.
func TestRulesetIdentity(t *testing.T) {
	t.Parallel()
	w := base()
	api := w.Repo(rulesetRepo).By("alice")
	none := prdomain.RulesetRules{}
	api.Ruleset("a", ruling("", none)).Ruleset("b", ruling("", none))
	names := func() (out []string, first int64) {
		for _, r := range domainOf(t, w).Rulesets(rulesetRepo) {
			out = append(out, r.Ruleset.Name+" "+string(r.Ruleset.Enforcement))
			if first == 0 {
				first = r.ID
			}
		}
		return out, first
	}
	_, id := names()
	off := ruling("a", none)
	off.Enforcement = prdomain.EnforcementDisabled
	api.Ruleset("a", off)
	w.Do("alice", prdomain.RepositoryRulesetEdited{Repo: rulesetRepo, ID: id, Ruleset: ruling("c", none)})
	if got, again := names(); again != id || !slices.Equal(got, []string{"c active", "b active"}) {
		t.Errorf("after the edits: %v, the first %d, was %d", got, again, id)
	}
	api.DeleteRuleset("c").Ruleset("c", ruling("", none))
	if got, again := names(); again == id || !slices.Equal(got, []string{"b active", "c active"}) {
		t.Errorf("made again: %v", got)
	}
	w.Do("alice", prdomain.RepositoryRulesetEdited{Repo: rulesetRepo, ID: domainOf(t, w).Rulesets(rulesetRepo)[0].ID, Ruleset: ruling("c", none)})
	if err := w.Err(); !errors.Is(err, eventlog.ErrExists) {
		t.Errorf("edited onto another's name: %v, want %v", err, eventlog.ErrExists)
	}
}

// The active rulesets that match a branch, as branches are renamed and the
// default one changes. A condition stays as it was written.
func TestMatchingRulesets(t *testing.T) {
	t.Parallel()
	w := base()
	api := w.Repo(rulesetRepo).By("alice")
	on := func(e prdomain.Enforcement, include ...string) prdomain.Ruleset {
		return prdomain.Ruleset{Enforcement: e, Include: include}
	}
	api.Ruleset("default", on(prdomain.EnforcementActive, "~DEFAULT_BRANCH")).
		Ruleset("main", on(prdomain.EnforcementActive, "refs/heads/main")).
		Ruleset("off", on(prdomain.EnforcementDisabled, "~ALL"))
	want := func(branch string, want ...string) {
		t.Helper()
		matching := domainOf(t, w).MatchingRulesets(rulesetRepo, gitmodel.HeadsPrefix+branch)
		got := make([]string, len(matching))
		for i, r := range matching {
			got[i] = r.Ruleset.Name
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", branch, got, want)
		}
	}
	want("main", "default", "main")
	want("feature")
	api.RenameBranch("main", "trunk")
	want("trunk", "default")
	want("main", "main")
}

// Actors are kept by who they are: one renamed stays on the ruleset, one deleted
// leaves it, and one who has lost what listing them takes stays through an edit.
func TestRulesetActorsAreKept(t *testing.T) {
	t.Parallel()
	w := base()
	for _, name := range []string{"Crew", "Gone"} {
		w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: name, Privacy: orgdomain.TeamClosed})
	}
	always := func(b prdomain.BypassActor) prdomain.BypassActor { b.Mode = prdomain.BypassAlways; return b }
	r := ruling("r", prdomain.RulesetRules{})
	r.Bypass = []prdomain.BypassActor{
		always(prdomain.BypassActor{Team: "crew"}), always(prdomain.BypassActor{Team: "gone"}), always(prdomain.BypassActor{App: "Builder"}),
		{Role: orgdomain.Admin, Mode: prdomain.BypassPullRequest},
	}
	w.Repo(rulesetRepo).By("alice").Ruleset("r", r)
	crew, secret := "Night crew", orgdomain.TeamSecret
	w.Do("alice", orgdomain.TeamChanged{Org: "acme", Team: "crew", Name: &crew, Privacy: &secret})
	w.Do("alice", orgdomain.TeamDeleted{Org: "acme", Team: "gone"})
	w.Do("alice", orgdomain.AppUninstalled{Org: "acme", App: "builder"})
	want := []prdomain.BypassActor{always(prdomain.BypassActor{Team: "night-crew"}), always(prdomain.BypassActor{App: "builder"}), r.Bypass[3]}
	for _, step := range []string{"renamed and deleted", "written again"} {
		got := domainOf(t, w).Rulesets(rulesetRepo)[0].Ruleset
		if !reflect.DeepEqual(got.Bypass, want) {
			t.Errorf("%s: %+v\nwant %+v", step, got.Bypass, want)
		}
		w.Repo(rulesetRepo).By("alice").Ruleset("r", got)
	}
	w.Check(t)
}

// What the rules may say, beneath the gate that refuses them until their effect
// is built.
func TestRulesetModel(t *testing.T) {
	t.Parallel()
	w := base()
	w.Do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "merges", Visibility: orgdomain.Public})
	w.Do("alice", orgdomain.RepoCreated{Owner: "alice", Name: "own", Visibility: orgdomain.Public})
	no := false
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/merges", AllowSquashMerge: &no, AllowRebaseMerge: &no})
	d := domainOf(t, w)
	pull := func(p prdomain.PullRequestRule) prdomain.RulesetRules { return prdomain.RulesetRules{PullRequest: &p} }
	asking := func(n int) prdomain.RulesetRules {
		return pull(prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: n}})
	}
	dismissing := func(users ...string) prdomain.RulesetRules {
		return pull(prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Dismissers: &prdomain.ActorList{Users: users}}})
	}
	methods := func(m ...gitmodel.MergeMethod) prdomain.RulesetRules {
		return pull(prdomain.PullRequestRule{Methods: m})
	}
	ghost := int64(999999)
	for _, c := range []struct {
		name  string
		repo  string
		rules prdomain.RulesetRules
		err   error
	}{
		{"0 approvals", rulesetRepo, asking(0), nil},
		{"10 approvals", rulesetRepo, asking(10), nil},
		{"11 approvals", rulesetRepo, asking(11), eventlog.ErrInvalid},
		{"protection's bypass list", rulesetRepo, pull(prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Bypassers: &prdomain.ActorList{}}}), eventlog.ErrInvalid},
		{"methods not sent", rulesetRepo, methods(), nil},
		{"every method", rulesetRepo, methods(gitmodel.Squash, gitmodel.MergeCommit, gitmodel.Rebase), nil},
		{"a method that isn't one", rulesetRepo, methods("fast-forward"), eventlog.ErrInvalid},
		{"a method twice", rulesetRepo, methods(gitmodel.Squash, gitmodel.Squash), prdomain.ErrRulesetUnmodelled},
		{"dismissed by a writer", rulesetRepo, dismissing("bob"), nil},
		{"dismissed by a reader", rulesetRepo, dismissing("carol"), prdomain.ErrRulesetUnmodelled},
		{"dismissers on a user's repository", "alice/own", dismissing("alice"), prdomain.ErrRulesetUnmodelled},
		{"checks", rulesetRepo, prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Strict: true}}, nil},
		{"an unknown App's check", rulesetRepo, prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci", AppID: &ghost}}}}, eventlog.ErrReference},
		{"a linear history", rulesetRepo, prdomain.RulesetRules{LinearHistory: true}, nil},
		{"a linear history that no merge keeps", "acme/merges", prdomain.RulesetRules{LinearHistory: true}, prdomain.ErrRulesetUnmodelled},
	} {
		err := d.CheckRulesetModel(c.repo, ruling("r", c.rules))
		if !errors.Is(err, c.err) || (c.err == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
		if c.err != nil && errors.Is(err, prdomain.ErrProtectionUnmodelled) {
			t.Errorf("%s: %v, which blames branch protection", c.name, err)
		}
	}
}
