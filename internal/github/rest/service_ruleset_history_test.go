package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The rules of a branch and a ruleset's versions (card 229,
// docs/rulesets.md#rest). What a rule the domain still refuses would look like is
// tested beneath that, by the functions that show it. All believed.

const apiBranchRules = "/repos/acme/api/rules/branches/"

func marshalled(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestBranchRulesOfEveryType: each rule of each ruleset with the ruleset it is
// of, two of one type uncombined, in both descriptions' shape.
func TestBranchRulesOfEveryType(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	tr := newTranslator(t)
	schemas := rulesetSchemas(t)
	no := false
	rules, err := branchRules(tr.repo, []prproj.Ruleset{
		{ID: 7, Says: prdomain.Ruleset{Rules: prdomain.RulesetRules{
			PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1}},
			Checks:      &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci"}}},
			Deletion:    true, NonFastForward: true, LinearHistory: true, Signatures: true, Creation: true, Update: &prdomain.UpdateRule{FetchAndMerge: &no},
		}}},
		{ID: 8},
		{ID: 9, Says: prdomain.Ruleset{Rules: prdomain.RulesetRules{
			PullRequest: &prdomain.PullRequestRule{
				Reviews: prdomain.ReviewRule{Approvals: 2, Dismissers: &prdomain.ActorList{Users: []string{"bob"}}},
				Methods: []gitmodel.MergeMethod{gitmodel.Squash},
			},
			Deletion: true, Update: &prdomain.UpdateRule{},
		}}},
	}, tr.s.dismissersNamed(t.Context(), tr.x, auth.Viewer(world.Owner), tr.repo))
	if err != nil {
		t.Fatal(err)
	}
	const (
		of   = `"ruleset_source_type":"Repository","ruleset_source":"acme/api","ruleset_id":`
		pull = `"dismiss_stale_reviews_on_push":false,`
		last = `"require_code_owner_review":false,"require_last_push_approval":false,"required_approving_review_count":%d,"required_review_thread_resolution":false}}`
	)
	want := []string{
		`{"type":"pull_request",` + of + `7,"parameters":{` + pull + fmt.Sprintf(last, 1),
		`{"type":"required_status_checks",` + of + `7,"parameters":{"required_status_checks":[{"context":"ci"}],"strict_required_status_checks_policy":false}}`,
		`{"type":"deletion",` + of + `7}`,
		`{"type":"non_fast_forward",` + of + `7}`,
		`{"type":"required_linear_history",` + of + `7}`,
		`{"type":"required_signatures",` + of + `7}`,
		`{"type":"creation",` + of + `7}`,
		`{"type":"update",` + of + `7,"parameters":{"update_allows_fetch_and_merge":false}}`,
		`{"type":"pull_request",` + of + `9,"parameters":{"allowed_merge_methods":["squash"],` + pull +
			fmt.Sprintf(`"dismissal_restriction":{"allowed_actors":[{"id":%d,"type":"User"}],"enabled":true},`, tr.f.userID(world.Bob)) + fmt.Sprintf(last, 2),
		`{"type":"deletion",` + of + `9}`,
		`{"type":"update",` + of + `9}`,
	}
	if len(rules) != len(want) {
		t.Fatalf("%d rules, want %d", len(rules), len(want))
	}
	for i, rule := range rules {
		got := marshalled(t, rule)
		if got != want[i] {
			t.Errorf("rule %d\n%s\nwant\n%s", i, got, want[i])
		}
		for version, v := range schemas {
			for _, p := range v.Schema("repository-rule-detailed", []byte(got)) {
				t.Errorf("%s, %s: %s", version, got, p)
			}
		}
	}
	_, err = branchRules(tr.repo, []prproj.Ruleset{{Says: prdomain.Ruleset{Rules: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{
		Reviews: prdomain.ReviewRule{Dismissers: &prdomain.ActorList{Apps: []string{"acme-reader"}}}}}}}},
		tr.s.dismissersNamed(t.Context(), tr.x, auth.Viewer(world.Owner), tr.repo))
	if got := tr.refused(err); !strings.Contains(got, "R42") {
		t.Errorf("an App among who may dismiss: %s", got)
	}
}

// TestBranchRules: who reads the rules of a branch, there or not, and that
// neither a disabled ruleset nor branch protection has a part in it.
func TestBranchRules(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.get(world.Owner, "/repos/acme/ops/rules/branches/main"), http.StatusForbidden, noRulesets)
	f.append(onTeam()...)
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "guarded"}))
	for _, repo := range []string{"acme/api", "acme/ops"} {
		f.madeRuleset(repo, trunk)
		f.madeRuleset(repo, strings.NewReplacer(`"trunk"`, `"off"`, `"active"`, `"disabled"`).Replace(trunk))
		for _, v := range world.Viewers() {
			sees := f.get(v.Login, "/repos/"+repo).Status == http.StatusOK
			for _, branch := range []string{"main", "guarded", "not/there", url.PathEscape("not/there")} {
				r := f.get(v.Login, "/repos/"+repo+"/rules/branches/"+branch)
				if !sees {
					wantStatus(t, r, http.StatusNotFound, "Not Found")
				} else if r.Status != http.StatusOK || strings.TrimSpace(r.Raw) != "[]" {
					t.Errorf("%s as %s: %d %s", branch, v.Kind, r.Status, r.Raw)
				}
			}
		}
	}
	f.wantNamed(f.get("", apiBranchRules+"release-*"), "R62")

	// The three rules that have an effect, by HTTP: two rulesets that share one,
	// and a disabled one that has it too.
	held := func(name, enforcement, include, rules string) string {
		one := f.madeRuleset("acme/api", fmt.Sprintf(`{"name":%q,"enforcement":%q,"conditions":{"ref_name":{"include":[%q],"exclude":[]}},"rules":[%s]}`, name, enforcement, include, rules))
		_, id, _ := strings.Cut(one, "rulesets/")
		return `"ruleset_source_type":"Repository","ruleset_source":"acme/api","ruleset_id":` + id + "}"
	}
	all := held("all", "active", "~ALL", `{"type":"non_fast_forward"},{"type":"deletion"}`)
	held("asleep", "disabled", "~ALL", `{"type":"deletion"}`)
	releases := held("releases", "active", "refs/heads/release/*", `{"type":"creation"},{"type":"deletion"}`)
	first := `{"type":"deletion",` + all + `,{"type":"non_fast_forward",` + all
	for branch, want := range map[string]string{
		"main": first, "not/there": first,
		"release/2": first + `,{"type":"deletion",` + releases + `,{"type":"creation",` + releases,
	} {
		for _, login := range []string{"", world.Bob, world.Owner, world.AppBot} {
			if got := strings.TrimSpace(f.get(login, apiBranchRules+branch).Raw); got != "["+want+"]" {
				t.Errorf("%s as %q\n%s\nwant\n[%s]", branch, login, got, want)
			}
		}
	}
	paged := f.get("", apiBranchRules+"release/2?per_page=3&page=2")
	if got := paged.list(t); len(got) != 1 || got[0]["type"] != "creation" || !strings.Contains(paged.Header.Get("Link"), "/rules/branches/release%2F2?per_page=3&page=1") {
		t.Errorf("the second page: %s, Link %s", paged.Raw, paged.Header.Get("Link"))
	}
}

// TestRulesetHistory: a version for each write, the newest first, each as it
// left the ruleset, and none once it is deleted.
func TestRulesetHistory(t *testing.T) { //nolint:funlen // one ruleset, step by step
	t.Parallel()
	f := newBase(t)
	schemas := rulesetSchemas(t)
	team, owen := f.teamID("engineering"), f.userID(world.Owner)
	one := f.madeRuleset("acme/api", trunkWith(fmt.Sprintf(`"bypass_actors":[{"actor_id":%d,"actor_type":"Team"}]`, team)))
	_, id, _ := strings.Cut(one, "rulesets/")
	first := f.get(world.Owner, one).object(t)
	wantStatus(t, f.send(http.MethodPut, world.Owner, one, `{"name":"line","enforcement":"disabled"}`), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPut, world.Owner, one, `{}`), http.StatusOK, "") // changes nothing, so is no version
	last := f.send(http.MethodPut, world.Owner, one, `{"bypass_actors":[]}`).object(t)
	f.append(eventlog.By("owen", orgdomain.TeamDeleted{Org: "acme", Team: "engineering"}))

	history := one + "/history"
	list := f.get(world.Owner, history)
	versions := list.list(t)
	if len(versions) != 3 || fmt.Sprintf("%.0f", versions[2]["version_id"]) != id ||
		versions[0]["updated_at"] != last["updated_at"] || versions[2]["updated_at"] != first["created_at"] {
		t.Fatalf("history: %s", list.Raw)
	}
	state := func(name, enforcement, actors string) string {
		return `"state":{"id":` + id + `,"name":"` + name + `","target":"branch","source_type":"Repository","source":"acme/api","enforcement":"` + enforcement +
			`","bypass_actors":[` + actors + `],"conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[]}}`
	}
	crew := fmt.Sprintf(`{"actor_id":%d,"actor_type":"Team","bypass_mode":"always"}`, team)
	for i, want := range []string{state("line", "disabled", ""), state("line", "disabled", crew), state("trunk", "active", crew)} {
		head := fmt.Sprintf(`{"version_id":%.0f,"actor":{"id":%d,"type":"User"},"updated_at":%q`, versions[i]["version_id"], owen, versions[i]["updated_at"])
		if !strings.Contains(list.Raw, head+"}") {
			t.Errorf("listed %s, want %s", list.Raw, head)
		}
		for version, v := range schemas {
			r := f.get(world.Owner, fmt.Sprintf("%s/%.0f", history, versions[i]["version_id"]), "X-GitHub-Api-Version", version)
			if got := strings.TrimSpace(r.Raw); r.Status != http.StatusOK || got != head+","+want {
				t.Errorf("version %d: %d\n%s\nwant\n%s,%s", i, r.Status, got, head, want)
			}
			for _, p := range v.Schema("ruleset-version-with-state", []byte(r.Raw)) {
				t.Errorf("%s: %s", version, p)
			}
			for _, p := range v.Schema("ruleset-version", []byte(head+"}")) {
				t.Errorf("%s: %s", version, p)
			}
		}
	}

	paged := f.get(world.Owner, history+"?per_page=2&page=2")
	if got := paged.list(t); len(got) != 1 || got[0]["version_id"] != versions[2]["version_id"] || !strings.Contains(paged.Header.Get("Link"), "/rulesets/"+id+"/history?per_page=2&page=1") {
		t.Errorf("the second page: %s, Link %s", paged.Raw, paged.Header.Get("Link"))
	}
	other := f.madeRuleset("acme/api", trunk)
	_, otherID, _ := strings.Cut(other, "rulesets/")
	for _, missing := range []string{history + "/" + otherID, history + "/1", apiRulesets + "/1/history", apiRulesets + "/1/history/1"} {
		wantStatus(t, f.get(world.Owner, missing), http.StatusNotFound, "Not Found")
	}
	wantStatus(t, f.send(http.MethodDelete, world.Owner, one, ""), http.StatusNoContent, "")
	for _, gone := range []string{history, history + "/" + id} {
		wantStatus(t, f.get(world.Owner, gone), http.StatusNotFound, "Not Found")
	}
}

// TestRulesetHistoryViewers: a history is for whoever may write the ruleset,
// though everyone reads the ruleset itself. What an App did is refused by name,
// on the page that has it.
func TestRulesetHistoryViewers(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(onTeam()...)
	for _, repo := range []string{"acme/api", "acme/ops"} {
		one := f.madeRuleset(repo, trunk)
		_, id, _ := strings.Cut(one, "rulesets/")
		for _, v := range world.Viewers() {
			for _, path := range []string{one + "/history", one + "/history/" + id} {
				r := f.get(v.Login, path)
				switch v.Login {
				case world.Owner:
					wantStatus(t, r, http.StatusOK, "")
				case world.AppBot:
					wantStatus(t, r, http.StatusForbidden, noAppGrant)
				default:
					wantStatus(t, r, http.StatusNotFound, "Not Found")
				}
			}
		}
	}

	for slug, grant := range map[string]string{"ruler": "write", "looker": "read"} {
		f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", Permissions: map[string]string{"administration": grant, "metadata": "read"}}),
			eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"api"}, Permissions: map[string]string{"administration": grant, "metadata": "read"}}),
			eventlog.By("twin", orgdomain.TokenIssued{Token: slug + "-token", Login: slug + "[bot]"}))
	}
	const ruler, looker = "token:ruler-token", "token:looker-token"
	one := f.madeRuleset("acme/api", strings.Replace(trunk, "trunk", "shared", 1))
	_, id, _ := strings.Cut(one, "rulesets/")
	wantStatus(t, f.get(looker, one), http.StatusOK, "")
	wantStatus(t, f.get(looker, one+"/history"), http.StatusForbidden, noAppGrant)
	wantStatus(t, f.get(looker, apiBranchRules+"main"), http.StatusOK, "")
	wantStatus(t, f.get(ruler, one+"/history/"+id), http.StatusOK, "")
	wantStatus(t, f.send(http.MethodPut, ruler, one, `{"enforcement":"disabled"}`), http.StatusOK, "")
	f.wantNamed(f.get(ruler, one+"/history"), "R60")
	wantStatus(t, f.get(ruler, one+"/history?per_page=1&page=2"), http.StatusOK, "")
}

// TestRulesetVersionDismissers: who might dismiss a review in a version, by the
// IDs it has, an App refused by name.
func TestRulesetVersionDismissers(t *testing.T) {
	t.Parallel()
	x := &exchange{api: "http://twin.test"}
	version := func(l prdomain.ActorList, ids ...int64) prproj.RulesetVersion {
		return prproj.RulesetVersion{DismisserIDs: ids, Ruleset: prproj.Ruleset{Says: prdomain.Ruleset{
			Rules: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Dismissers: &l}}}}}}
	}
	o, err := x.rulesetState(orgproj.Repo{}, version(prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"gone"}}, 3, 4))
	if err != nil {
		t.Fatal(err)
	}
	if got := marshalled(t, o); !strings.Contains(got, `"allowed_actors":[{"id":3,"type":"User"},{"id":4,"type":"Team"}]`) {
		t.Error(got)
	}
	if _, err := x.rulesetState(orgproj.Repo{}, version(prdomain.ActorList{Apps: []string{"mender"}}, 5)); err == nil || !strings.Contains(x.problem.message, "R42") {
		t.Errorf("an App: %v", err)
	}
}
