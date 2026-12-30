package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	peopleEvents = `["member","membership","organization","team","team_add","org_block"]`
	peopleMay    = `{"members":"read","metadata":"read","organization_administration":"read"}`
	crewAPI      = "/orgs/acme/teams/night-crew"
)

// peopleLife is acme with the reviewer App on every repository, told of who is
// in the organisation and its teams, and of who may reach a repository.
type peopleLife struct{ repoLife }

func newPeopleLife(t *testing.T, hookURL string) peopleLife {
	t.Helper()
	h := peopleLife{repoLife{newPullHooks(t, hookURL)}}
	h.f.tell(eventlog.By("owen", orgdomain.AppPermissionsChanged{App: "reviewer", Permissions: map[string]string{"members": "read", "metadata": "read", "organization_administration": "read"}}))
	h.installed(`"repository_selection":"all"`)
	h.f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"member", "membership", "organization", "team", "team_add", "org_block"}}))
	h.token = issuerOn(t, h.f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	return h
}

func (h peopleLife) installed(on string) {
	h.t.Helper()
	h.f.tell(ownerEvent("app_installation_changed", `{"app":"reviewer","org":"acme",`+on+`,"permissions":`+peopleMay+`}`))
}

// told is what a step owes of the six.
func (h peopleLife) told(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return ofEvents(owedAfter(h.t, h.f, seq), listedEvents(h.t, peopleEvents))
}

// read is a GET with a token, without the fields named.
func (h peopleLife) read(token, path string, without ...string) map[string]any {
	h.t.Helper()
	var out map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, path, token, ""), http.StatusOK, &out)
	for _, own := range without {
		delete(out, own)
	}
	return out
}

// team is a team as the installation's token reads it, without what only a team
// read by itself has.
func (h peopleLife) team(path string) map[string]any {
	h.t.Helper()
	return h.read(h.token, path, "created_at", "updated_at", "members_count", "repos_count", "organization")
}

// first is the first of a list, as the owner reads it.
func (h peopleLife) first(login, path string) map[string]any {
	h.t.Helper()
	var out []map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, path, world.Token(login), ""), http.StatusOK, &out)
	if len(out) != 1 {
		h.t.Fatalf("GET %s has %d, want 1", path, len(out))
	}
	return out[0]
}

// person is the part of GET /users/{login} that a user inside a payload has.
func (h peopleLife) person(login string, in any) map[string]any {
	h.t.Helper()
	out := h.read(h.token, "/users/"+login)
	for k := range out {
		if _, there := asObject(in)[k]; !there {
			delete(out, k)
		}
	}
	return out
}

// TestOrganizationEventWebhooks: people come and go in an organisation, and an App with
// Members and the organisation's Administration is told. Each object is what
// its token, or for an invitation the owner's, reads over REST then. Offline and
// believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#organization
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#team
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#member
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#org_block
func TestOrganizationEventWebhooks(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	app := newHookApp(t)
	h := newPeopleLife(t, app.srv.URL)
	const post, patch, put, remove = http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete
	type own = map[string]any
	const ledgerCollab, erinInCrew, crewLedger = ledgerAPI + "/collaborators/frank", crewAPI + "/memberships/erin", crewAPI + "/repos/acme/ledger"
	erin := func(b own) own { return h.person(world.Erin, b["member"]) }
	frank := func(b own) own { return h.person(world.Frank, b["member"]) }
	crew := func(own) own { return h.team(crewAPI) }
	from := func(v any) own { return own{"from": v} }
	var was own // the team before it is deleted
	accepts := func() {
		id := h.first(world.Frank, "/user/repository_invitations")["id"]
		h.rest(world.Frank, patch, fmt.Sprintf("/user/repository_invitations/%.0f", id), "")
	}
	var all []string
	for _, step := range []struct {
		name string
		do   func()
		want []string
		// own is what each has beside its envelope.
		own []func(body own) own
	}{
		{
			"invited", h.as(world.Owner, put, "/orgs/acme/memberships/erin", `{"role":"member"}`),
			[]string{"organization member_invited"},
			[]func(own) own{func(b own) own {
				var list []own
				readerDecode(t, h.f.do(http.MethodGet, "/orgs/acme/invitations", world.Token(world.Owner), ""), http.StatusOK, &list)
				i := slices.IndexFunc(list, func(o own) bool { return o["login"] == world.Erin })
				return own{"invitation": list[i], "user": h.person(world.Erin, b["user"])}
			}},
		},
		{
			"joins", h.as(world.Erin, patch, "/user/memberships/orgs/acme", `{"state":"active"}`),
			[]string{"organization member_added"},
			[]func(own) own{func(own) own {
				return own{"membership": h.read(h.token, "/orgs/acme/memberships/erin", "organization")}
			}},
		},
		{
			"a team made", h.as(world.Owner, post, "/orgs/acme/teams", `{"name":"Night crew","description":"Late","privacy":"closed"}`),
			[]string{"team created", "membership added W145"}, []func(own) own{func(b own) own { return own{"team": crew(b)} }},
		},
		{
			"gets a member", h.as(world.Owner, put, erinInCrew, `{"role":"member"}`),
			[]string{"membership added"},
			[]func(own) own{func(b own) own { return own{"scope": "team", "member": erin(b), "team": crew(b)} }},
		},
		{"who maintains it", h.as(world.Owner, put, erinInCrew, `{"role":"maintainer"}`), []string{}, nil},
		{
			"gets a repository", h.as(world.Owner, put, crewLedger, `{"permission":"maintain"}`),
			[]string{"team added_to_repository", "team_add "},
			[]func(own) own{func(b own) own { return own{"team": crew(b)} }, func(b own) own { return own{"team": crew(b)} }},
		},
		{
			"may do less there", h.as(world.Owner, put, crewLedger, `{"permission":"pull"}`),
			[]string{"team edited"},
			[]func(own) own{func(b own) own {
				return own{"team": crew(b), "changes": own{"repository": own{"permissions": from(own{"admin": false, "push": true, "pull": true})}}}
			}},
		},
		{"the same again", h.as(world.Owner, put, crewLedger, `{"permission":"pull"}`), []string{}, nil},
		{
			"loses it", h.as(world.Owner, remove, crewLedger, ""),
			[]string{"team removed_from_repository"}, []func(own) own{func(b own) own { return own{"team": crew(b)} }},
		},
		{
			"edited", h.as(world.Owner, patch, crewAPI, `{"description":"Later","privacy":"secret","notification_setting":"notifications_disabled"}`),
			[]string{"team edited"},
			[]func(own) own{func(b own) own {
				return own{"team": crew(b), "changes": own{"description": from("Late"), "privacy": from("closed"), "notification_setting": from("notifications_enabled")}}
			}},
		},
		{
			"renamed", h.as(world.Owner, patch, crewAPI, `{"name":"Day crew"}`),
			[]string{"team edited"},
			[]func(own) own{func(own) own {
				was = h.team("/orgs/acme/teams/day-crew")
				return own{"team": was, "changes": own{"name": from("Night crew")}}
			}},
		},
		{
			"loses its member", h.as(world.Owner, remove, "/orgs/acme/teams/day-crew/memberships/erin", ""),
			[]string{"membership removed"},
			[]func(own) own{func(b own) own { return own{"scope": "team", "member": erin(b), "team": was} }},
		},
		{
			"deleted", h.as(world.Owner, remove, "/orgs/acme/teams/day-crew", ""),
			[]string{"team deleted", "membership removed W145"}, []func(own) own{func(own) own { return own{"team": was} }},
		},
		{"a collaborator invited", h.as(world.Owner, put, ledgerCollab, `{"permission":"maintain"}`), []string{}, nil},
		{
			"who accepts", accepts, []string{"member added"},
			[]func(own) own{func(b own) own {
				return own{"member": frank(b), "changes": own{"permission": own{"to": "write"}, "role_name": own{"to": "maintain"}}}
			}},
		},
		{"may push", h.as(world.Owner, put, ledgerCollab, `{"permission":"push"}`), []string{"member edited W141"}, nil},
		{
			"administers", h.as(world.Owner, put, ledgerCollab, `{"permission":"admin"}`), []string{"member edited"},
			[]func(own) own{func(b own) own {
				return own{"member": frank(b), "changes": own{"old_permission": from("write"), "permission": own{"from": "write", "to": "admin"}}}
			}},
		},
		{
			"is removed", h.as(world.Owner, remove, ledgerCollab, ""), []string{"member removed"},
			[]func(own) own{func(b own) own { return own{"member": frank(b)} }},
		},
		{
			"is blocked", h.as(world.Owner, put, "/orgs/acme/blocks/frank", ""), []string{"org_block blocked"},
			[]func(own) own{func(own) own { return own{"blocked_user": h.first(world.Owner, "/orgs/acme/blocks")} }},
		},
		{
			"and no longer", h.as(world.Owner, remove, "/orgs/acme/blocks/frank", ""), []string{"org_block unblocked"},
			[]func(own) own{func(b own) own { return own{"blocked_user": h.person(world.Frank, b["blocked_user"])} }},
		},
	} {
		got := h.told(step.do)
		if !slices.Equal(withheldFor(got), step.want) {
			t.Fatalf("%s: owed %q, want %q", step.name, withheldFor(got), step.want)
		}
		got = slices.DeleteFunc(got, func(d deliveryJSON) bool { return d.State == "withheld" })
		for i, d := range got {
			all = append(all, strings.TrimSpace(d.Event+" "+d.Action))
			h.says(step.name, d, step.own[i])
		}
	}

	app.received()
	out := deliver(t, h.f, "")
	sent := slices.DeleteFunc(app.received(), func(name string) bool { return strings.HasPrefix(name, "installation") })
	if !out.Settled || !slices.Equal(sent, all) {
		t.Errorf("the App got %q (settled %v)\nwant %q", sent, out.Settled, all)
	}
}

// says checks a payload: its envelope, and its own members against own's.
func (h peopleLife) says(step string, d deliveryJSON, own func(map[string]any) map[string]any) {
	h.t.Helper()
	body := decodeBody(h.t, d)
	repo, aboutRepo := body["repository"]
	if want := strings.HasPrefix(d.Event, "member ") || d.Event == "member" || d.Event == "team_add" || strings.HasSuffix(d.Action, "_repository") ||
		asObject(body["changes"])["repository"] != nil; aboutRepo != want {
		h.t.Errorf("%s: %s %s has a repository: %v, want %v", step, d.Event, d.Action, aboutRepo, want)
	}
	if aboutRepo && !reflect.DeepEqual(asObject(repo), h.gets(world.RepoLedger)) {
		h.t.Errorf("%s: %s has\n%v\nand REST\n%v", step, d.Event, repo, h.gets(world.RepoLedger))
	}
	if asObject(body["organization"])["login"] != world.Org || asObject(body["installation"])["id"] == nil || asObject(body["sender"])["login"] == nil {
		h.t.Errorf("%s: %s %s is from %v, by %v, through %v", step, d.Event, d.Action, body["organization"], body["sender"], body["installation"])
	}
	want := own(body)
	for _, envelope := range []string{"action", "repository", "organization", "sender", "installation"} {
		delete(body, envelope)
	}
	if !reflect.DeepEqual(body, want) {
		is, _ := json.MarshalIndent(body, "", " ")  //nolint:errchkjson // it was decoded from JSON
		was, _ := json.MarshalIndent(want, "", " ") //nolint:errchkjson // likewise
		h.t.Errorf("%s: %s %s says\n%s\nwant\n%s", step, d.Event, d.Action, is, was)
	}
}

// TestOrganizationEventWebhookAudience: org_block takes the organisation's
// Administration and the rest Members. What is the organisation's goes to an
// installation whatever repositories it covers, and to no repository's own
// webhook. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#team_add
func TestOrganizationEventWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	register := func(slug, events, may string) string {
		return eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: RAW(may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + slug, ContentType: orgdomain.HookJSON}, Events: RAW(events)})
	}
	hook := func(events string) string {
		return eventlog.By("owen", orgdomain.RepoWebhookCreated{Repo: "acme/ledger", Webhook: orgdomain.Webhook{URL: "http://127.0.0.1:9/own", ContentType: orgdomain.HookJSON}, Events: RAW(events)})
	}
	refused := func(name, line string, words ...string) {
		t.Helper()
		r := h.f.do(http.MethodPost, "/__control/events", "", line)
		if r.status != http.StatusUnprocessableEntity || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(r.body, w) }) {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	const members, admin = `{"metadata":"read","members":"read"}`, `{"metadata":"read","administration":"read","organization_administration":"read"}`
	for event, tc := range map[string]struct{ may, needs string }{
		"member": {admin, "members: read"}, "membership": {admin, "members: read"}, "organization": {admin, "members: read"},
		"team": {admin, "members: read"}, "team_add": {admin, "members: read"},
		"org_block": {members, "organization_administration: read"},
	} {
		refused(event, []eventlog.Draft{eventlog.By("owen", orgdomain.AppRegistered{Slug: "unable", Name: "unable", Owner: "acme", URL: "https://acme.test/unable", Permissions: RAW(tc.may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/unable", ContentType: orgdomain.HookJSON}, Events: []string{event}})}, event, tc.needs)
	}
	for _, event := range []string{"membership", "organization", "team", "org_block"} {
		refused("a repository's "+event, []eventlog.Draft{eventlog.By("owen", orgdomain.RepoWebhookCreated{Repo: "acme/ledger", Webhook: orgdomain.Webhook{URL: "http://127.0.0.1:9/own", ContentType: orgdomain.HookJSON}, Events: []string{event}})}, "a repository's webhook can't subscribe", event)
	}
	for _, app := range []struct{ slug, events, granted, on string }{
		{"everywhere", peopleEvents, peopleMay, `"repository_selection":"all"`},
		{"elsewhere", peopleEvents, peopleMay, `"repository_selection":"selected","repositories":["api"]`},
		{"held-back", peopleEvents, `{"metadata":"read"}`, `"repository_selection":"all"`},
		{"not-asking", `[]`, peopleMay, `"repository_selection":"all"`},
	} {
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: app.slug, Name: app.slug, Owner: "acme", URL: "https://acme.test/" + app.slug, Permissions: map[string]string{"members": "read", "metadata": "read", "organization_administration": "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + app.slug, ContentType: orgdomain.HookJSON}, Events: RAW(app.events)}))
		h.f.tell(ownerEvent("app_installed", fmt.Sprintf(`{"app":%q,"org":"acme",%s,"permissions":%s}`, app.slug, app.on, app.granted)))
	}
	h.f.tell(eventlog.By("owen", orgdomain.RepoWebhookCreated{Repo: "acme/ledger", Webhook: orgdomain.Webhook{URL: "http://127.0.0.1:9/own", ContentType: orgdomain.HookJSON}, Events: []string{"*"}}))
	for _, step := range []struct {
		name string
		line []eventlog.Draft
		want []string
	}{
		{"a team made", eventlog.By("owen", orgdomain.TeamCreated{Org: "acme", Name: "Crew"}), []string{
			"elsewhere membership added withheld", "elsewhere team created owed", "everywhere membership added withheld", "everywhere team created owed",
		}},
		{"on a repository", eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "crew", Repo: "acme/ledger", Permission: orgdomain.Read}), []string{
			"elsewhere team added_to_repository withheld", "everywhere team added_to_repository owed", "everywhere team_add owed", "team_add owed",
		}},
		{"a collaborator removed", eventlog.By("owen", orgdomain.CollaboratorRemoved{Repo: "acme/ledger", User: "bob"}), []string{"everywhere member removed owed", "member removed owed"}},
		{"a user blocked", eventlog.By("owen", orgdomain.UserBlocked{Blocker: "acme", User: "erin"}), []string{"elsewhere org_block blocked owed", "everywhere org_block blocked owed"}},
		{"a user's own block", []eventlog.Draft{eventlog.By("bob", orgdomain.UserBlocked{Blocker: "bob", User: "erin"})}, []string{}},
	} {
		seq := h.f.twin.Status().Seq
		h.f.tell(step.line...)
		got := slices.DeleteFunc(names(ofEvents(owedAfter(t, h.f, seq), listedEvents(t, peopleEvents))), func(name string) bool { return strings.HasPrefix(name, "reviewer ") })
		slices.Sort(got)
		if !slices.Equal(got, step.want) {
			t.Errorf("%s: told %q, want %q", step.name, got, step.want)
		}
	}
}

// TestOrganizationEventWebhooksWithheld: what no document settles is owed by
// name. Not a recording.
func TestOrganizationEventWebhooksWithheld(t *testing.T) {
	t.Parallel()
	h := newPeopleLife(t, world.ReviewerHookURL)
	by := func(login, typ, payload string) func() {
		return func() {
			t.Helper()
			h.f.tell(fmt.Sprintf(`{"actor":%q,"type":%q,"payload":%s}`, login, typ, payload))
		}
	}
	event := func(typ, payload string) func() { return by(world.Owner, typ, payload) }
	event("org_setting_changed", `{"org":"acme","members_can_create_public_repositories":true}`)()
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"given access without an invitation", event("collaborator_added", `{"repo":"acme/ledger","user":"dana","permission":"read"}`), []string{"member added W140"}},
		{"another role", event("collaborator_permission_changed", `{"repo":"acme/ledger","user":"dana","permission":"triage"}`), []string{"member edited W141"}},
		{"the same again", event("collaborator_permission_changed", `{"repo":"acme/ledger","user":"dana","permission":"triage"}`), []string{}},
		{"an address invited", event("member_invited", `{"org":"acme","email":"new@acme.test","role":"member"}`), []string{"organization member_invited"}},
		{"and not", event("org_invitation_cancelled", `{"org":"acme","email":"new@acme.test"}`), []string{}},
		{"invited to a team", event("member_invited", `{"org":"acme","invitee":"erin","role":"member","teams":["security"]}`), []string{"organization member_invited"}},
		{"joins both", by(world.Erin, "invitation_accepted", `{"org":"acme","invitee":"erin"}`), []string{"organization member_added", "membership added W145"}},
		{"made an owner", event("member_role_changed", `{"org":"acme","member":"erin","role":"admin"}`), []string{}},
		{"leaves", by(world.Erin, "member_removed", `{"org":"acme","member":"erin"}`), []string{"organization member_removed W143", "membership removed W145"}},
		{"invited again", event("member_invited", `{"org":"acme","invitee":"erin","role":"member"}`), []string{"organization member_invited"}},
		{"and declines", by(world.Erin, "member_removed", `{"org":"acme","member":"erin"}`), []string{}},
		{"a team made with a repository", event("team_created", `{"org":"acme","name":"Crew","repos":["acme/ledger"]}`), []string{
			"team created", "team added_to_repository W146", "membership added W145", "team_add  W146",
		}},
		{"described", event("team_changed", `{"org":"acme","team":"crew","description":"New"}`), []string{"team edited W85"}},
		{"moved", event("team_changed", `{"org":"acme","team":"platform","parent":""}`), []string{"team edited W147"}},
		{"and back", event("team_changed", `{"org":"acme","team":"platform","parent":"engineering"}`), []string{"team edited W147"}},
		{"given more by default", event("team_changed", `{"org":"acme","team":"platform","default_permission":"write"}`), []string{"team edited W206"}},
		{"several teams given one", event("teams_repo_granted", `{"org":"acme","teams":["security","crew","platform"],"repo":"acme/ledger","permission":"read"}`), []string{
			"team added_to_repository", "team added_to_repository", "team_add ", "team_add ",
		}},
		{"a member turned out", event("member_converted_to_outside_collaborator", `{"org":"acme","member":"mia"}`), []string{
			"organization member_removed W143", "membership removed W145", "membership removed W145",
			"member added W140", "member added W140", "member added W140",
		}},
		{"removed everywhere", event("outside_collaborator_removed", `{"org":"acme","user":"dave"}`), []string{"member removed W142"}},
		{"a collaborator blocked", event("user_blocked", `{"blocker":"acme","user":"mia"}`), []string{
			"member removed W142", "member removed W142", "member removed W142", "member removed W142", "org_block blocked",
		}},
		{"a parent deleted", event("team_deleted", `{"org":"acme","team":"engineering"}`), []string{
			"team deleted", "team deleted W148", "membership removed W145", "membership removed W145", "membership removed W145", "membership removed W145",
		}},
		{"a member makes a repository", by(world.Bob, "repo_created", `{"owner":"acme","name":"bobs","visibility":"public"}`), []string{"member added W140"}},
	} {
		if got := withheldFor(h.told(step.do)); !slices.Equal(got, step.want) {
			t.Errorf("%s: owed %q, want %q", step.name, got, step.want)
		}
	}
	h.installed(`"repository_selection":"selected","repositories":["api"]`)
	got := h.told(event("team_repo_removed", `{"org":"acme","team":"crew","repo":"acme/ledger"}`))
	if want := []string{"team removed_from_repository W150"}; !slices.Equal(withheldFor(got), want) {
		t.Errorf("of a repository not covered: owed %q, want %q", withheldFor(got), want)
	}
}
