package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Who may push, over REST (card 175,
// docs/domain-branch-protection.md#reading-and-writing-rules). Engineering has
// write on acme/api, and with it its child platform; security has nothing. All
// believed: no capture has a restriction.

// moreWriters gives alice write, a team without children write (movers), and
// installs an App that may push (shipper).
const moreWriters = `{"actor":"owen","type":"collaborator_permission_changed","payload":{"repo":"acme/api","user":"alice","permission":"write"}}
{"actor":"owen","type":"team_created","payload":{"org":"acme","name":"Movers","privacy":"closed"}}
{"actor":"owen","type":"team_repo_added","payload":{"org":"acme","team":"movers","repo":"acme/api","permission":"write"}}
{"actor":"owen","type":"app_registered","payload":{"slug":"shipper","name":"Shipper","owner":"acme","url":"https://acme.test/shipper","permissions":{"contents":"write","metadata":"read"}}}
{"actor":"owen","type":"app_installed","payload":{"app":"shipper","org":"acme","repository_selection":"all","permissions":{"contents":"write","metadata":"read"}}}`

// pushersFixture is the base world with main's rule restricting pushes to who.
func pushersFixture(t *testing.T, who prdomain.ActorList) *fixture {
	t.Helper()
	f := newBase(t)
	f.append(moreWriters)
	f.append(pushersEvent(t, "main", who))
	return f
}

func pushersEvent(t *testing.T, pattern string, who prdomain.ActorList) string {
	t.Helper()
	typ := "created"
	if pattern == "main" { // the base world's
		typ = "edited"
	}
	raw, err := json.Marshal(prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: pattern, Rule: prdomain.ProtectionRule{Pushers: &who}})
	if err != nil {
		t.Fatal(err)
	}
	return `{"actor":"owen","type":"branch_protection_rule_` + typ + `","payload":` + string(raw) + `}`
}

// named are a list's logins or slugs.
func named(t *testing.T, r reply) []string {
	t.Helper()
	list := r.list(t)
	out := make([]string, 0, len(list))
	for _, o := range list {
		name := o["login"]
		if name == nil {
			name = o["slug"]
		}
		out = append(out, fmt.Sprint(name))
	}
	return out
}

func restricting(who string) string {
	return strings.Replace(noProtection, `"restrictions":null`, `"restrictions":`+who, 1)
}

// TestProtectionRestrictions: PUT turns the part on with whoever it names, a
// list left out is empty, and null or DELETE turns it off, block_creations
// along with it.
func TestProtectionRestrictions(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(moreWriters)
	main := protectionPath("acme/api", "main")
	off := func(when string) {
		t.Helper()
		if _, there := f.get(world.Owner, main).object(t)["restrictions"]; there {
			t.Errorf("%s: the rule shows restrictions", when)
		}
		for _, part := range []string{"", "/users", "/teams", "/apps"} {
			wantStatus(t, f.get(world.Owner, main+pushersPart+part), http.StatusNotFound, "Push restrictions not enabled")
		}
	}
	off("at first")
	// Taken, and read back false: only a restriction has it.
	r := f.send(http.MethodPut, world.Owner, main, putWith(`"block_creations":true`))
	wantStatus(t, r, http.StatusOK, "")
	if sub(t, r.object(t), "block_creations")["enabled"] != false {
		t.Errorf("block_creations alone: %s", r.Raw)
	}
	off("block_creations alone")
	for _, step := range []struct {
		who                string
		users, teams, apps []string
	}{
		{`{"users":["Bob","alice"],"teams":["movers"],"apps":["shipper"]}`, []string{"bob", "alice"}, []string{"movers"}, []string{"shipper"}},
		{`{"users":["alice"],"teams":[],"apps":[]}`, []string{"alice"}, []string{}, []string{}},
		{`{"users":[],"teams":[]}`, []string{}, []string{}, []string{}},
	} {
		put := f.send(http.MethodPut, world.Owner, main, strings.TrimSuffix(restricting(step.who), "}")+`,"block_creations":true}`)
		wantStatus(t, put, http.StatusOK, "")
		whole := f.get(world.Owner, main)
		if put.Raw != whole.Raw || sub(t, whole.object(t), "block_creations")["enabled"] != true {
			t.Errorf("%s: PUT answered %s, and it reads %s", step.who, put.Raw, whole.Raw)
		}
		part := f.get(world.Owner, main+pushersPart)
		wantStatus(t, part, http.StatusOK, "")
		if !strings.Contains(whole.Raw, `"restrictions":`+part.Raw+`,`) {
			t.Errorf("the part %s isn't in %s", part.Raw, whole.Raw)
		}
		at := "http://twin.test" + main + pushersPart
		if want := fmt.Sprintf(`{"url":%q,"users_url":%q,"teams_url":%q,"apps_url":%q,"users":[`, at, at+"/users", at+"/teams", at+"/apps"); !strings.HasPrefix(part.Raw, want) {
			t.Errorf("the part %s, want it to begin %s", part.Raw, want)
		}
		for kind, want := range map[string][]string{"users": step.users, "teams": step.teams, "apps": step.apps} {
			list := f.get(world.Owner, main+pushersPart+"/"+kind)
			if got := named(t, list); !slices.Equal(got, want) || !strings.Contains(part.Raw, `"`+kind+`":`+list.Raw) {
				t.Errorf("%s: %s are %s, want %q, in %s", step.who, kind, list.Raw, want, part.Raw)
			}
		}
	}
	wantStatus(t, f.send(http.MethodPut, world.Owner, main, noProtection), http.StatusOK, "")
	off("null")
	wantStatus(t, f.send(http.MethodPut, world.Owner, main, strings.TrimSuffix(restricting(`{"users":[],"teams":[]}`), "}")+`,"block_creations":true}`), http.StatusOK, "")
	twintest.WantAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodDelete, world.Owner, main+pushersPart, ""), http.StatusNoContent, "")
	},
		twintest.Want{Actor: world.Owner, Payload: prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main"}})
	off("deleted")
	wantStatus(t, f.send(http.MethodDelete, world.Owner, main+pushersPart, ""), http.StatusNotFound, "Push restrictions not enabled")
}

// TestProtectionPlaceOfRestrictions: where the part is in the rule, as the
// description's sample of PUT has it.
func TestProtectionPlaceOfRestrictions(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.send(http.MethodPut, world.Owner, protectionPath("acme/api", "main"),
		`{"required_status_checks":{"strict":true,"contexts":["ci"]},"enforce_admins":true,"required_pull_request_reviews":{},"restrictions":{"users":["bob"],"teams":[]}}`)
	wantStatus(t, r, http.StatusOK, "")
	at := -1
	for _, key := range []string{"required_status_checks", "restrictions", "required_pull_request_reviews", "required_signatures", "enforce_admins"} {
		i := strings.Index(r.Raw, `"`+key+`":{`)
		if i <= at {
			t.Errorf("%s is out of place: %s", key, r.Raw)
		}
		at = i
	}
}

// TestRestrictionLists: each write to a list, as an array or an object, the
// rest of the rule kept, and its answer, which is the whole list.
func TestRestrictionLists(t *testing.T) {
	t.Parallel()
	list := pushersPart
	users := func(names ...string) prdomain.ActorList {
		return prdomain.ActorList{Users: names, Teams: []string{"movers"}, Apps: []string{"shipper"}}
	}
	for _, c := range []struct {
		name, method, kind, body string
		have                     prdomain.ActorList
		want                     *prdomain.ActorList // nil when nothing is recorded
		answer                   []string
	}{
		{"add users", http.MethodPost, "/users", `["Alice","bob"]`, users("bob"), new(users("bob", "Alice")), []string{"bob", "alice"}},
		{"add users, an object", http.MethodPost, "/users", `{"users":["alice"]}`, users("bob"), new(users("bob", "alice")), []string{"bob", "alice"}},
		{"add one there", http.MethodPost, "/users", `["BOB"]`, users("bob"), nil, []string{"bob"}},
		{"set users", http.MethodPut, "/users", `["alice"]`, users("bob"), new(users("alice")), []string{"alice"}},
		{"set no users", http.MethodPut, "/users", `{"users":[]}`, users("bob"), new(users([]string{}...)), []string{}},
		{"remove a user", http.MethodDelete, "/users", `["Bob"]`, users("bob", "alice"), new(users("alice")), []string{"alice"}},
		{"remove the last", http.MethodDelete, "/users", `{"users":["bob"]}`, users("bob"), new(users([]string{}...)), []string{}},
		{"add a team", http.MethodPost, "/teams", `["movers"]`, prdomain.ActorList{Users: []string{"bob"}}, &prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"movers"}}, []string{"movers"}},
		{"set a team, an object", http.MethodPut, "/teams", `{"teams":["platform"]}`, users("bob"), &prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"platform"}, Apps: []string{"shipper"}}, []string{"platform"}},
		{"remove a team", http.MethodDelete, "/teams", `{"teams":["movers"]}`, prdomain.ActorList{Teams: []string{"movers"}}, &prdomain.ActorList{Teams: []string{}}, []string{}},
		{"add an App", http.MethodPost, "/apps", `{"apps":["shipper"]}`, prdomain.ActorList{}, &prdomain.ActorList{Apps: []string{"shipper"}}, []string{"shipper"}},
		{"set an App", http.MethodPut, "/apps", `["shipper"]`, prdomain.ActorList{Apps: []string{"shipper"}}, nil, []string{"shipper"}},
		{"remove an App", http.MethodDelete, "/apps", `["shipper"]`, users("bob"), &prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"movers"}, Apps: []string{}}, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := pushersFixture(t, c.have)
			path := protectionPath("acme/api", "main") + list + c.kind
			var r reply
			send := func() { r = f.send(c.method, world.Owner, path, c.body) }
			if c.want == nil {
				twintest.WantNothingAppended(t, f.tw, send)
			} else {
				twintest.WantAppended(t, f.tw, send, twintest.Want{Actor: world.Owner, Payload: prdomain.BranchProtectionRuleEdited{
					Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Pushers: c.want},
				}})
			}
			if r.Status != http.StatusOK || !slices.Equal(named(t, r), c.answer) {
				t.Errorf("answered %d %s, want %q", r.Status, r.Raw, c.answer)
			}
			if got := f.get(world.Owner, path); got.Raw != r.Raw {
				t.Errorf("read back %s, and it answered %s", got.Raw, r.Raw)
			}
		})
	}
}

// TestRestrictionListsRefused: the bodies GitHub's schema refuses (the words
// believed), and what no document gives an answer for, refused by name (B31 to
// B33). None changes the rule.
func TestRestrictionListsRefused(t *testing.T) {
	t.Parallel()
	f := pushersFixture(t, prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"movers"}, Apps: []string{"shipper"}})
	f.append(`{"actor":"owen","type":"collaborator_permission_changed","payload":{"repo":"acme/api","user":"alice","permission":"admin"}}
{"actor":"owen","type":"team_repo_added","payload":{"org":"acme","team":"security","repo":"acme/api","permission":"write"}}`)
	path := protectionPath("acme/api", "main")
	const unprocessable, named = http.StatusUnprocessableEntity, http.StatusNotImplemented
	const cantWrite = `, who can't write to acme/api`
	for _, c := range []struct {
		as, method, part, body string
		status                 int
		message                string
	}{
		{"", http.MethodPost, "/users", `{"teams":["movers"]}`, unprocessable, invalidRequest + `"users" wasn't supplied.`},
		{"", http.MethodPut, "/apps", `{"apps":"shipper"}`, unprocessable, invalidRequest + `For 'properties/apps', "shipper" is not an array.`},
		{"", http.MethodDelete, "/teams", `[1]`, unprocessable, invalidRequest + `For 'items', 1 is not a string.`},
		{"", http.MethodPost, "/users", `[`, http.StatusBadRequest, "Problems parsing JSON"},
		{"", http.MethodPut, "/users", ``, http.StatusBadRequest, "Problems parsing JSON"},
		{"", http.MethodPut, "/teams", ``, named, "GitHub's answer to no teams at all"}, // the description's body is optional here alone
		{"", http.MethodPut, "/teams", `null`, named, "GitHub's answer to a null among the teams"},
		{"", http.MethodPost, "/users", `["erin"]`, named, `branch protection: pushers naming user "erin"` + cantWrite},
		{"", http.MethodPost, "/teams", `["platform","engineering"]`, named, `the teams that may push, with one that has child teams, "engineering"`},
		{"", http.MethodPost, "/apps", `["acme-ci"]`, named, `branch protection: pushers naming App "acme-ci"` + cantWrite},
		{"", http.MethodPost, "/users", `["nobody"]`, named, `branch protection that names a user the viewer can't see, "nobody"`},
		{"", http.MethodPost, "/teams", `["nobody"]`, named, `branch protection that names a team the viewer can't see, "nobody"`},
		{"", http.MethodPost, "/apps", `["nobody"]`, named, `branch protection that names a App the viewer can't see, "nobody"`},
		{"alice", http.MethodPost, "/teams", `["security"]`, named, `branch protection that names a team the viewer can't see, "security"`},
		{"", http.MethodDelete, "/users", `["bob","mia"]`, named, `GitHub's answer to removing a user who isn't let push, "mia"`},
		{"", http.MethodDelete, "/teams", `["platform"]`, named, `GitHub's answer to removing a team who isn't let push, "platform"`},
		{"", http.MethodDelete, "/apps", `["acme-ci"]`, named, `GitHub's answer to removing an App who isn't let push, "acme-ci"`},
	} {
		as, want := c.as, c.message
		if as == "" {
			as = world.Owner
		}
		if c.status == named {
			want = unimplemented + want
		}
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, as, path+pushersPart+c.part, c.body) })
		if r.Status != c.status || str(t, r.object(t), "message") != want {
			t.Errorf("%s %s %s: %d %s, want %d %q", c.method, c.part, c.body, r.Status, r.Raw, c.status, want)
		}
	}
}

// TestTooManyPushers: 101 in all, over the three lists.
func TestTooManyPushers(t *testing.T) {
	t.Parallel()
	f := pushersFixture(t, prdomain.ActorList{Teams: []string{"movers"}, Apps: []string{"shipper"}})
	lines, many := make([]string, 0, prdomain.MaxPushers), make([]string, 0, prdomain.MaxPushers)
	for i := range prdomain.MaxPushers - 1 {
		login := fmt.Sprintf("crowd-%d", i)
		many = append(many, login)
		lines = append(lines, fmt.Sprintf(`{"actor":%[1]q,"type":"user_created","payload":{"login":%[1]q}}`, login))
	}
	f.append(strings.Join(lines, "\n"))
	raw, err := json.Marshal(many)
	if err != nil {
		t.Fatal(err)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodPut, world.Owner, protectionPath("acme/api", "main")+pushersPart+"/users", string(raw)), http.StatusNotImplemented,
			unimplemented+"branch protection: pushers naming 101 users, teams and Apps (GitHub allows 100)")
	})
}

// TestRestrictionsPartlyShown: a PUT that says nothing of the Apps the rule has
// (B21), and a list of teams with one that has child teams, which the whole rule
// names (B33).
func TestRestrictionsPartlyShown(t *testing.T) {
	t.Parallel()
	f := pushersFixture(t, prdomain.ActorList{Users: []string{"bob"}, Apps: []string{"shipper"}})
	path := protectionPath("acme/api", "main")
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodPut, world.Owner, path, restricting(`{"users":["bob"],"teams":[]}`)), http.StatusNotImplemented, "")
	})
	wantStatus(t, f.send(http.MethodPut, world.Owner, path, restricting(`{"users":["bob"],"teams":["engineering"],"apps":[]}`)), http.StatusOK, "")
	wantStatus(t, f.get(world.Owner, path+pushersPart), http.StatusOK, "")
	wantStatus(t, f.get(world.Owner, path+pushersPart+"/users"), http.StatusOK, "")
	wantStatus(t, f.get(world.Owner, path+pushersPart+"/teams"), http.StatusNotImplemented, unimplemented+`the teams that may push, with one that has child teams, "engineering"`)
}

// TestRestrictionsUnderAWildcard: a branch reads its wildcard's under its own
// URLs, and only its own rule's can be changed (B23).
func TestRestrictionsUnderAWildcard(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	path := protectionPath("acme/api", "fix-typo") + pushersPart
	f.append(pushersEvent(t, "fix-*", prdomain.ActorList{Users: []string{"bob"}}))
	r := f.get(world.Owner, path)
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["users_url"] != "http://twin.test"+path+"/users" || len(subs(t, r.object(t), "users")) != 1 {
		t.Errorf("the wildcard's through the branch: %s", r.Raw)
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		wantStatus(t, f.send(method, world.Owner, path+"/users", `["bob"]`), http.StatusNotImplemented,
			unimplemented+`changing the protection of a branch whose rule is a wildcard, "fix-*"`)
	}
}

// TestRestrictedDoors: what each way to move or make a branch over REST says to
// a writer the rule doesn't let push. A creation refused is a 501 (B15).
func TestRestrictedDoors(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(moreWriters)
	const refs = "/repos/acme/api/git/refs"
	tip := str(t, sub(t, f.get(world.Bob, "/repos/acme/api/git/ref/heads/main").object(t), "object"), "sha")
	parent, ok := subs(t, f.get(world.Bob, "/repos/acme/api/commits/main").object(t), "parents")[0].(map[string]any)
	if !ok {
		t.Fatal("main has one commit")
	}
	create := func(login, branch string) reply {
		return f.send(http.MethodPost, login, refs, fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, branch, parent["sha"]))
	}
	wantStatus(t, create(world.Bob, "rel/1"), http.StatusCreated, "")
	wantStatus(t, create(world.Bob, "spare"), http.StatusCreated, "")
	raw, err := json.Marshal(prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "rel/*", Rule: prdomain.ProtectionRule{
		Pushers: &prdomain.ActorList{Users: []string{"alice"}}, BlockCreations: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	f.append(`{"actor":"owen","type":"branch_protection_rule_created","payload":` + string(raw) + `}`)
	const words = "You're not authorized to push to this branch."
	contents := func(branch string) string {
		return fmt.Sprintf(`{"message":"Add z","content":"aGkK","branch":%q}`, branch)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		for _, r := range []reply{create(world.Bob, "rel/2"), f.send(http.MethodPost, world.Bob, "/repos/acme/api/branches/spare/rename", `{"new_name":"rel/3"}`)} {
			if r.Status != http.StatusNotImplemented || !strings.Contains(r.Raw, words) {
				t.Errorf("a creation: %d %s", r.Status, r.Raw)
			}
		}
		for _, r := range []reply{
			f.send(http.MethodPut, world.Bob, "/repos/acme/api/contents/z.txt", contents("rel/1")),
			f.send(http.MethodPatch, world.Bob, refs+"/heads/rel/1", fmt.Sprintf(`{"sha":%q}`, tip)),
		} {
			if r.Status/100 != 4 || !strings.Contains(r.Raw, words) {
				t.Errorf("an update: %d %s", r.Status, r.Raw)
			}
		}
	})
	wantStatus(t, create(world.Alice, "rel/2"), http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPut, world.Alice, "/repos/acme/api/contents/z.txt", contents("rel/1")), http.StatusCreated, "")
	wantStatus(t, create(world.Owner, "rel/4"), http.StatusCreated, "")
}
