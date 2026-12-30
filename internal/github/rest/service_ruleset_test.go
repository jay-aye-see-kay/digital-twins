package rest

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Rulesets over REST (card 227, docs/rulesets.md#reading-and-writing): what is
// served, by HTTP. The rules the domain still refuses are read both ways in
// service_ruleset_rules_test.go. All believed.

const (
	apiRulesets = "/repos/acme/api/rulesets"
	trunk       = `{"name":"trunk","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}}}`
	noRulesets  = "Upgrade to GitHub Pro or make this repository public to enable this feature."
)

func trunkWith(field string) string { return strings.TrimSuffix(trunk, "}") + "," + field + "}" }

// madeRuleset is the path of a ruleset an owner makes.
func (f *fixture) madeRuleset(repo, body string) string {
	f.t.Helper()
	r := f.send(http.MethodPost, world.Owner, "/repos/"+repo+"/rulesets", body)
	wantStatus(f.t, r, http.StatusCreated, "")
	return fmt.Sprintf("/repos/%s/rulesets/%v", repo, r.object(f.t)["id"])
}

func (f *fixture) wantNamed(r reply, named string) {
	f.t.Helper()
	if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, named) {
		f.t.Errorf("%d %s, want a 501 naming %q", r.Status, r.Raw, named)
	}
}

func (f *fixture) teamID(slug string) int64 {
	f.t.Helper()
	id, ok := f.get(world.Owner, "/orgs/acme/teams/"+slug).object(f.t)["id"].(float64)
	if !ok {
		f.t.Fatalf("no team %s", slug)
	}
	return int64(id)
}

// TestRulesetLife: one made, read back, listed, changed in part and removed, and
// the event of each.
func TestRulesetLife(t *testing.T) { //nolint:funlen // one ruleset, step by step
	t.Parallel()
	f := newBase(t)
	bob := f.userID(world.Bob)
	var r reply
	evs := twintest.Appended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, apiRulesets, trunkWith(fmt.Sprintf(
			`"target":"branch","rules":[],"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole"},{"actor_id":%d,"actor_type":"User","bypass_mode":"pull_request"},{"actor_id":1,"actor_type":"OrganizationAdmin","bypass_mode":"always"}]`, bob)))
	})
	wantStatus(t, r, http.StatusCreated, "")
	if len(evs) != 1 || evs[0].Type() != prdomain.TypeRepositoryRulesetCreated || evs[0].Actor != world.Owner {
		t.Fatalf("appended %v", evs)
	}
	id := evs[0].Seq
	self := fmt.Sprintf("%s/%d", apiRulesets, id)
	created := r.object(t)
	repoID := f.get("", "/repos/acme/api").object(t)["id"]
	stamp := str(t, created, "created_at")
	want := fmt.Sprintf(`{"id":%d,"name":"trunk","target":"branch","source_type":"Repository","source":"acme/api","enforcement":"active",`+
		`"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"always"},{"actor_id":%d,"actor_type":"User","bypass_mode":"pull_request"},{"actor_type":"OrganizationAdmin","bypass_mode":"always"}],`+
		`"conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[],"node_id":%q,`+
		`"_links":{"self":{"href":"http://twin.test%s"},"html":{"href":"https://github.com/acme/api/rules/%d"}},"created_at":%q,"updated_at":%q}`,
		id, bob, str(t, created, "node_id"), self, id, stamp, stamp)
	if strings.TrimSpace(r.Raw) != want {
		t.Errorf("made\n%s\nwant\n%s", r.Raw, want)
	}
	read := f.get(world.Owner, self)
	if got := strings.Replace(read.Raw, `"current_user_can_bypass":"always",`, "", 1); got != r.Raw || got == read.Raw {
		t.Errorf("read back\n%s\nwant the same and current_user_can_bypass\n%s", read.Raw, r.Raw)
	}
	list := f.get(world.Owner, apiRulesets).list(t)
	if len(list) != 1 || list[0]["name"] != "trunk" || list[0]["rules"] != nil || list[0]["conditions"] != nil || list[0]["bypass_actors"] != nil {
		t.Errorf("listed %v", list)
	}

	// What a PUT leaves out stays (R15).
	evs = twintest.Appended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, self, `{"name":"main line","source":"ignored"}`) })
	wantStatus(t, r, http.StatusOK, "")
	if len(evs) != 1 || evs[0].Type() != prdomain.TypeRepositoryRulesetEdited {
		t.Errorf("appended %v", evs)
	}
	changed := r.object(t)
	if str(t, changed, "updated_at") <= stamp || changed["created_at"] != stamp {
		t.Errorf("the times after an edit: %s", r.Raw)
	}
	was := strings.Replace(strings.Replace(want, `"trunk"`, `"main line"`, 1), `"updated_at":"`+stamp, `"updated_at":"`+str(t, changed, "updated_at"), 1)
	if strings.TrimSpace(r.Raw) != was {
		t.Errorf("a PUT of the name\n%s\nwant\n%s", r.Raw, was)
	}
	// Each part given replaces the whole of its own.
	for body, want := range map[string]string{
		`{"conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":["refs/heads/x"]}}}`: `"conditions":{"ref_name":{"include":["refs/heads/main"],"exclude":["refs/heads/x"]}}`,
		`{"bypass_actors":[]}`:       `"bypass_actors":[]`,
		`{"enforcement":"disabled"}`: `"enforcement":"disabled"`,
	} {
		r := f.send(http.MethodPut, world.Owner, self, body)
		if r.Status != http.StatusOK || !strings.Contains(r.Raw, want) || !strings.Contains(r.Raw, `"main line"`) {
			t.Errorf("PUT %s: %d %s", body, r.Status, r.Raw)
		}
	}
	// One that changes nothing records nothing.
	for _, body := range []string{"", `{}`, `{"name":"main line","bypass_actors":[]}`} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, world.Owner, self, body) })
		wantStatus(t, r, http.StatusOK, "")
	}

	evs = twintest.Appended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, self, "") })
	wantStatus(t, r, http.StatusNoContent, "")
	if len(evs) != 1 || evs[0].Type() != prdomain.TypeRepositoryRulesetDeleted || r.Raw != "" {
		t.Errorf("appended %v, answered %q", evs, r.Raw)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		wantStatus(t, f.send(method, world.Owner, self, ""), http.StatusNotFound, "Not Found")
	}
	if got := strings.TrimSpace(f.get(world.Owner, apiRulesets).Raw); got != "[]" || repoID == nil {
		t.Errorf("none left: %s", got)
	}
}

// TestRulesetViewers: every viewer of the base world on a public and a private
// repository, with an active ruleset and with a disabled one.
func TestRulesetViewers(t *testing.T) { //nolint:tparallel // its subtests share a world, and each checks what was appended
	t.Parallel()
	f := newBase(t)
	f.append(onTeam()...)
	repos := []string{"acme/api", "acme/ops"}
	active := map[string]string{}
	for _, repo := range repos {
		active[repo] = f.madeRuleset(repo, trunkWith(fmt.Sprintf(
			`"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"always"},{"actor_id":%d,"actor_type":"User","bypass_mode":"pull_request"}]`, f.userID(world.Dana))))
	}
	// The App reads administration in neither: what it is told then is R13.
	const appLacks = "without administration:read (R13)"
	for _, v := range world.Viewers() {
		for _, repo := range repos {
			t.Run(v.Kind+" on "+repo, func(t *testing.T) {
				f.viewsRulesets(t, v, repo, active[repo], appLacks)
			})
		}
	}
	for _, repo := range repos {
		off := f.madeRuleset(repo, strings.NewReplacer(`"trunk"`, `"off"`, `"active"`, `"disabled"`).Replace(trunk))
		for _, v := range world.Viewers() {
			sees := f.get(v.Login, "/repos/"+repo).Status == http.StatusOK
			one, list := f.get(v.Login, off), f.get(v.Login, "/repos/"+repo+"/rulesets")
			switch {
			case v.Login == world.AppBot:
				f.wantNamed(one, "R13")
			case !sees:
				wantStatus(t, one, http.StatusNotFound, "Not Found")
				wantStatus(t, list, http.StatusNotFound, "Not Found")
			case v.Login == world.Owner:
				wantStatus(t, one, http.StatusOK, "")
				if got := list.list(t); len(got) != 2 {
					t.Errorf("an owner's list has %d", len(got))
				}
			default:
				f.wantNamed(one, "R14")
				f.wantNamed(list, "R14")
				wantStatus(t, f.get(v.Login, "/repos/"+repo+"/rulesets?targets=tag"), http.StatusOK, "")
			}
		}
	}
}

func (f *fixture) viewsRulesets(t *testing.T, v world.Viewer, repo, one, appLacks string) {
	t.Helper()
	sees := f.get(v.Login, "/repos/"+repo).Status == http.StatusOK
	list, got := f.get(v.Login, "/repos/"+repo+"/rulesets"), f.get(v.Login, one)
	for _, w := range []struct{ method, path, body string }{
		{http.MethodPost, "/repos/" + repo + "/rulesets", strings.Replace(trunk, "trunk", "other", 1)},
		{http.MethodPut, one, `{"name":"other"}`},
		{http.MethodDelete, one, ""},
	} {
		if v.Login == world.Owner {
			break // TestRulesetLife
		}
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(w.method, v.Login, w.path, w.body) })
		want := answer{http.StatusForbidden, needsAdmin}
		switch {
		case v.Login == "":
			want = answer{http.StatusUnauthorized, "Requires authentication"}
		case v.Login == world.AppBot:
			want = answer{http.StatusForbidden, noAppGrant}
		case !sees:
			want = answer{http.StatusNotFound, "Not Found"}
		}
		if r.Status != want.status || str(t, r.object(t), "message") != want.message {
			t.Errorf("%s: %d %s, want %v", w.method, r.Status, r.Raw, want)
		}
	}
	switch {
	case v.Login == world.AppBot:
		f.wantNamed(list, appLacks)
		f.wantNamed(got, appLacks)
		return
	case !sees:
		wantStatus(t, list, http.StatusNotFound, "Not Found")
		wantStatus(t, got, http.StatusNotFound, "Not Found")
		return
	}
	if all := list.list(t); len(all) != 1 || all[0]["bypass_actors"] != nil {
		t.Errorf("listed %v", all)
	}
	wantStatus(t, got, http.StatusOK, "")
	mode := map[string]string{world.Owner: "always", world.Dana: "pull_requests_only"}[v.Login]
	if mode == "" {
		mode = "never"
	}
	o := got.object(t)
	if _, shown := o["bypass_actors"]; shown != (v.Login == world.Owner) || o["current_user_can_bypass"] != mode {
		t.Errorf("read %s, want current_user_can_bypass %s", got.Raw, mode)
	}
}

// TestRulesetBypassOf: how each way of being listed is told to the one asking,
// and the role above a listed one refused by name (R4).
func TestRulesetBypassOf(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(onTeam()...)
	can := func(login, path string) string {
		return str(t, f.get(login, path).object(t), "current_user_can_bypass")
	}
	team := f.madeRuleset("acme/api", trunkWith(fmt.Sprintf(`"bypass_actors":[{"actor_id":%d,"actor_type":"Team","bypass_mode":"always"}]`, f.teamID("engineering"))))
	on, off := 0, 0
	for _, login := range []string{world.Alice, world.Bob, world.Dana, world.Mia, world.Tom, world.Owner} {
		want := "never"
		for _, m := range f.get(world.Owner, "/orgs/acme/teams/engineering/members?per_page=100").list(t) {
			if m["login"] == login {
				want = "always"
			}
		}
		if want == "never" {
			off++
		} else {
			on++
		}
		if got := can(login, team); got != want {
			t.Errorf("%s by the team: %s, want %s", login, got, want)
		}
	}
	if on == 0 || off == 0 {
		t.Errorf("%d on the team and %d off it: the base world no longer tells them apart", on, off)
	}
	owners := f.madeRuleset("acme/api", strings.Replace(trunkWith(`"bypass_actors":[{"actor_id":null,"actor_type":"OrganizationAdmin"}]`), "trunk", "owners", 1))
	if a, b := can(world.Owner, owners), can(world.Mia, owners); a != "always" || b != "never" {
		t.Errorf("the organisation's owners: %s for owen, %s for mia", a, b)
	}
	writers := f.madeRuleset("acme/api", strings.Replace(trunkWith(`"bypass_actors":[{"actor_id":4,"actor_type":"RepositoryRole"}]`), "trunk", "writers", 1))
	if a, b := can(world.Bob, writers), can(world.Tom, writers); a != "always" || b != "never" {
		t.Errorf("the role write: %s for bob, %s for tom", a, b)
	}
	f.wantNamed(f.get(world.Mia, writers), "R4")
	f.wantNamed(f.get(world.Owner, writers), "R4")
	wantStatus(t, f.send(http.MethodPut, world.Owner, writers, `{"name":"still writers"}`), http.StatusOK, "") // asks no such thing
}

// TestRulesetApps: an App needs administration, read to read and write to write
// and to see who gets past, where its installation reaches.
func TestRulesetApps(t *testing.T) {
	t.Parallel()
	f, _ := newAppWriters(t)
	for slug, grant := range map[string]string{"ruler": "write", "looker": "read"} {
		f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", Permissions: map[string]string{"administration": grant, "contents": "read", "metadata": "read"}}),
			eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"shop", "api"}, Permissions: map[string]string{"administration": grant, "contents": "read", "metadata": "read"}}),
			eventlog.By("twin", orgdomain.TokenIssued{Token: slug + "-token", Login: slug + "[bot]"}))
	}
	const ruler, looker = "token:ruler-token", "token:looker-token"
	id, err := f.tw.Reader().AppBySlug(t.Context(), "ruler")
	if err != nil {
		t.Fatal(err)
	}
	for _, repo := range []string{world.RepoShop, world.RepoAPI} {
		at := "/repos/" + repo + "/rulesets"
		var r reply
		evs := twintest.Appended(t, f.tw, func() {
			r = f.send(http.MethodPost, ruler, at, trunkWith(fmt.Sprintf(`"bypass_actors":[{"actor_id":%d,"actor_type":"Integration","bypass_mode":"always"}]`, id.ID)))
		})
		wantStatus(t, r, http.StatusCreated, "")
		if len(evs) != 1 || evs[0].Actor != "ruler[bot]" {
			t.Errorf("%s: appended %v", repo, evs)
		}
		one := fmt.Sprintf("%s/%v", at, r.object(t)["id"])
		if got := f.get(ruler, one).object(t); got["current_user_can_bypass"] != "always" || got["bypass_actors"] == nil {
			t.Errorf("%s as the App that writes: %v", repo, got)
		}
		if got := f.get(looker, one).object(t); got["current_user_can_bypass"] != "never" || got["bypass_actors"] != nil {
			t.Errorf("%s as the App that reads: %v", repo, got)
		}
		wantStatus(t, f.send(http.MethodDelete, looker, one, ""), http.StatusForbidden, noAppGrant)
		// The role is one its grant reaches: whether it is an App's isn't known (R40).
		wantStatus(t, f.send(http.MethodPut, ruler, one, `{"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole"}]}`), http.StatusOK, "")
		f.wantNamed(f.get(ruler, one), "R40")
		wantStatus(t, f.send(http.MethodDelete, ruler, one, ""), http.StatusNoContent, "")
	}
	// Public, and out of the installation's reach: read as anyone reads it.
	site := f.madeRuleset(world.RepoSite, trunk)
	if r := f.get(ruler, site); r.Status == http.StatusOK && r.object(t)["bypass_actors"] != nil {
		t.Errorf("a repository the App isn't on: %s", r.Raw)
	}
	wantStatus(t, f.send(http.MethodDelete, ruler, site, ""), http.StatusForbidden, noAppGrant)
	wantStatus(t, f.get(ruler, "/repos/"+world.RepoVault+"/rulesets"), http.StatusNotFound, "Not Found")
}

// TestRulesetScopes: a classic token without the repository's scope reads a
// ruleset as someone who can't write one.
func TestRulesetScopes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-gist", Login: "owen", Scopes: []string{"gist"}}))
	one := f.madeRuleset("acme/api", trunkWith(`"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole"}]`))
	r := f.get("token:owen-gist", one)
	wantStatus(t, r, http.StatusOK, "")
	if o := r.object(t); o["bypass_actors"] != nil || o["current_user_can_bypass"] != "always" {
		t.Errorf("without a scope: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "token:owen-gist", one, "") })
	if r.Status < http.StatusBadRequest {
		t.Errorf("a write without a scope: %d", r.Status)
	}
}

// queue is a merge_queue rule.
const queue = `{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"ALLGREEN","max_entries_to_build":5,"max_entries_to_merge":4,"merge_method":"SQUASH","min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":3}}`

// TestRulesetPlan: a private repository's rulesets need Team, and a user's
// private one is refused by name.
func TestRulesetPlan(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const ops = "/repos/acme/ops/rulesets"
	for _, login := range []string{world.Owner, world.Bob} {
		wantStatus(t, f.get(login, ops), http.StatusForbidden, noRulesets)
		wantStatus(t, f.get(login, ops+"/1"), http.StatusForbidden, noRulesets)
	}
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Owner, ops, trunk) })
	wantStatus(t, r, http.StatusForbidden, noRulesets)
	wantStatus(t, f.send(http.MethodPost, world.Bob, ops, trunk), http.StatusForbidden, needsAdmin)
	f.wantNamed(f.get(world.Frank, "/repos/frank/notes/rulesets"), "whose plan the twin doesn't know")
	f.append(onTeam()...)
	f.madeRuleset("acme/ops", trunk)
	// A merge queue there needs Enterprise Cloud.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, ops, `{"name":"queue","enforcement":"active","conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[`+queue+`]}`)
	})
	if r.Status != http.StatusUnprocessableEntity || !strings.Contains(r.Raw, `"errors":["Invalid rule 'merge_queue': "]`) {
		t.Errorf("a merge queue on Team: %d %s", r.Status, r.Raw)
	}
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/ops"}))
	wantStatus(t, f.send(http.MethodPost, world.Owner, ops, trunk), http.StatusForbidden, msgArchived)
}

// TestRulesetPages: the list by ID, a page at a time, and by target.
func TestRulesetPages(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for i := range 3 {
		f.madeRuleset("acme/api", strings.Replace(trunk, "trunk", "set "+strconv.Itoa(i), 1))
	}
	first := f.get("", apiRulesets+"?per_page=2")
	id := f.get("", "/repos/acme/api").object(t)["id"]
	next := fmt.Sprintf("/repositories/%.0f/rulesets?per_page=2&page=2", id)
	if link := first.Header.Get("Link"); !strings.Contains(link, next) {
		t.Errorf("Link %q, want %s", link, next)
	}
	names := []any{}
	for _, page := range []reply{first, f.get("", next), f.get("", apiRulesets+"?per_page=2&page=3")} {
		for _, rs := range page.list(t) {
			names = append(names, rs["name"])
		}
	}
	if !slices.Equal(names, []any{"set 0", "set 1", "set 2"}) {
		t.Errorf("paged %v", names)
	}
	for query, want := range map[string]int{"targets=branch": 3, "targets=tag,push": 0, "targets=tag,branch": 3, "includes_parents=false": 3} {
		if got := f.get("", apiRulesets+"?"+query).list(t); len(got) != want {
			t.Errorf("%s: %d, want %d", query, len(got), want)
		}
	}
	f.wantNamed(f.get("", apiRulesets+"?targets=branches"), "branches")
}

// TestRulesetRefusals: a body GitHub refuses, and one whose answer isn't known.
// None appends anything.
func TestRulesetRefusals(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("frank", orgdomain.AppRegistered{Slug: "stray", Name: "Stray App", Owner: "frank", Permissions: map[string]string{"metadata": "read"}}))
	stray, err := f.tw.Reader().AppBySlug(t.Context(), "stray")
	if err != nil {
		t.Fatal(err)
	}
	f.madeRuleset("acme/api", trunk)
	other := strings.Replace(trunk, "trunk", "other", 1)
	with := func(field string) string { return strings.TrimSuffix(other, "}") + "," + field + "}" }
	actor := func(a string) string { return with(`"bypass_actors":[` + a + `]`) }
	rule := func(r string) string { return with(`"rules":[` + r + `]`) }
	for _, c := range []struct {
		body   string
		status int
		says   string
	}{
		{"", http.StatusBadRequest, problemsParsingJSON},
		{`{"name":`, http.StatusBadRequest, problemsParsingJSON},
		{trunk, http.StatusUnprocessableEntity, `"errors":["Name must be unique"]`},
		{`{"enforcement":"active"}`, http.StatusUnprocessableEntity, `\"name\" wasn't supplied.`},
		{`{"name":"x"}`, http.StatusUnprocessableEntity, `\"enforcement\" wasn't supplied.`},
		{with(`"rules":{}`), http.StatusUnprocessableEntity, "Invalid request."},
		{actor(fmt.Sprintf(`{"actor_id":%d,"actor_type":"Integration"}`, stray.ID)), http.StatusUnprocessableEntity,
			`"errors":["Actor Stray App integration must be part of the ruleset source or owner organization"]`},

		{`null`, http.StatusNotImplemented, "a null"},
		{with(`"rules":null`), http.StatusNotImplemented, "a null, rules"},
		{`{"name":"other","enforcement":"active"}`, http.StatusNotImplemented, "R1"},
		{strings.Replace(other, `"active"`, `"on"`, 1), http.StatusNotImplemented, "on"},
		{strings.Replace(other, `"active"`, `"evaluate"`, 1), http.StatusNotImplemented, "the enforcement evaluate"},
		{with(`"target":"push"`), http.StatusNotImplemented, "the target push"},
		{with(`"target":"tag"`), http.StatusNotImplemented, "R1"},
		{strings.Replace(other, `"ref_name"`, `"repository_name"`, 1), http.StatusNotImplemented, "repository_name"},
		{actor(`{"actor_id":1,"actor_type":"RepositoryRole"}`), http.StatusNotImplemented, "R5"},
		{actor(`{"actor_id":999999,"actor_type":"User"}`), http.StatusNotImplemented, "R5"},
		{actor(`{"actor_id":999999,"actor_type":"Team"}`), http.StatusNotImplemented, "R5"},
		{actor(`{"actor_id":999999,"actor_type":"Integration"}`), http.StatusNotImplemented, "R5"},
		{actor(`{"actor_type":"User"}`), http.StatusNotImplemented, "without an actor_id"},
		{actor(`{"actor_id":1,"actor_type":"Robot"}`), http.StatusNotImplemented, "Robot"},
		{actor(`{"actor_id":null,"actor_type":"DeployKey"}`), http.StatusNotImplemented, "a deploy key as a bypass actor"},
		{actor(`{"actor_id":5,"actor_type":"RepositoryRole","mode":"always"}`), http.StatusNotImplemented, "mode"},
		{rule(`{"type":"merge_queue","parameters":{"check_response_timeout_minutes":5}}`), http.StatusNotImplemented, "R43"},
		{rule(strings.Replace(queue, `build":5`, `build":0`, 1)), http.StatusNotImplemented, "(Q1)"},
		{rule(strings.Replace(queue, `build":5`, `build":101`, 1)), http.StatusNotImplemented, "want 0 to 100"},
		{rule(strings.Replace(queue, "SQUASH", "squash", 1)), http.StatusNotImplemented, "merge_method"},
		{rule(`{"type":"deletion"},{"type":"deletion"}`), http.StatusNotImplemented, "R12"},
		{rule(`{"type":"required_status_checks"}`), http.StatusNotImplemented, "R43"},
		{rule(`{}`), http.StatusNotImplemented, "without a type"},
	} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, world.Owner, apiRulesets, c.body) })
		if r.Status != c.status || !strings.Contains(r.Raw, c.says) {
			t.Errorf("POST %s: %d %s, want %d saying %s", c.body, r.Status, r.Raw, c.status, c.says)
		}
	}
	// A rule whose effect isn't built is the domain's refusal, whichever it is.
	f.wantNamed(f.send(http.MethodPost, world.Owner, apiRulesets, rule(`{"type":"brand_new"}`)), "brand_new")
	for i := range prdomain.MaxRulesets - 1 {
		f.append(eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: fmt.Sprintf("n%d", i), Enforcement: prdomain.EnforcementActive, Include: []string{"~ALL"}}}))
	}
	r := f.send(http.MethodPost, world.Owner, apiRulesets, other)
	if r.Status != http.StatusUnprocessableEntity || !strings.Contains(r.Raw, rulewrite.MsgTooManyRulesets) {
		t.Errorf("one too many: %d %s", r.Status, r.Raw)
	}
}

// rulesetOmitted is what a ruleset may lack that its schema has, as
// webhooktest's omitted.txt.
const rulesetOmitted = `
?repository-ruleset.bypass_actors only for someone who may write it, and not in a list
?repository-ruleset.current_user_can_bypass only when one is read
?repository-ruleset.conditions not in a list
?repository-ruleset.rules not in a list
?repository-ruleset-bypass-actor.actor_id an organisation's owners have none (R41)
?repository-rule-*.parameters.* an optional one that wasn't sent (R16)
?repository-rule-update.parameters may be left out
?repository-rule-params-status-check-configuration.integration_id any source's check
`

// rulesetSchemas are the validators of a ruleset in each API version's
// description, by version.
func rulesetSchemas(t *testing.T) map[string]*webhooktest.Validator {
	t.Helper()
	out := map[string]*webhooktest.Validator{}
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		data, err := os.ReadFile("../../../specs/github/api.github.com." + version + ".json") //nolint:gosec // G304: a fixed path under specs/github, the version is a constant of this test
		if err != nil {
			t.Skipf("the pinned description isn't here (run specs/github/refresh.sh): %v", err)
		}
		out[version] = webhooktest.FromDescription(t, data, rulesetOmitted)
	}
	return out
}

// TestRulesetSchemas: every answer with a ruleset fits both versions'
// descriptions, which the encoder doesn't check.
func TestRulesetSchemas(t *testing.T) {
	t.Parallel()
	schemas := rulesetSchemas(t)
	f := newBase(t)
	name := 0
	for version, v := range schemas {
		name++
		in := []string{"X-GitHub-Api-Version", version}
		made := f.send(http.MethodPost, world.Owner, apiRulesets, strings.Replace(trunkWith(
			`"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole"},{"actor_id":null,"actor_type":"OrganizationAdmin"}]`), "trunk", strconv.Itoa(name), 1), in...)
		wantStatus(t, made, http.StatusCreated, "")
		one := fmt.Sprintf("%s/%v", apiRulesets, made.object(t)["id"])
		list := f.get("", apiRulesets, in...)
		for what, body := range map[string]string{
			"made": made.Raw, "read": f.get(world.Owner, one, in...).Raw, "read by nobody": f.get("", one, in...).Raw,
			"changed": f.send(http.MethodPut, world.Owner, one, `{"name":"new `+version+`"}`, in...).Raw,
			"listed":  strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(list.Raw), "["), "]"),
		} {
			if what == "listed" {
				body, _, _ = strings.Cut(body, `},{"id"`)
				body = strings.TrimSuffix(body, "}") + "}"
			}
			for _, p := range v.Schema("repository-ruleset", []byte(body)) {
				t.Errorf("%s, %s: %s", version, what, p)
			}
		}
	}
}
