package server

import (
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// issueHooks is acme/ledger with the reviewer App told of its issues, labels
// and milestones.
type issueHooks struct{ *pullHooks }

func newIssueHooks(t *testing.T, hookURL string) issueHooks {
	t.Helper()
	h := issueHooks{newPullHooks(t, hookURL)}
	h.f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"issues", "label", "milestone"}}))
	return h
}

// told is what a step owes of the three.
func (h issueHooks) told(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool {
		return d.Event != "issues" && d.Event != "label" && d.Event != "milestone"
	})
}

// as sends a user's request under the repository.
func (h issueHooks) as(login, method, path, body string) func() {
	return func() { h.t.Helper(); h.rest(login, method, ledgerAPI+path, body) }
}

// graph runs an owner's mutation on issue 2, the one the life test is about.
func (h issueHooks) graph(mutation string) func() {
	return func() {
		h.t.Helper()
		id := asObject(h.read(nil, "/issues/2"))["node_id"]
		h.queryAs(world.Token(world.Owner), fmt.Sprintf(`mutation { %s(input: {issueId: %q}) { clientMutationId } }`, mutation, id))
	}
}

// ownWords are a payload's own words beside its object: what an edit changed, and
// what was put on the issue or taken off.
func ownWords(body map[string]any, object string) map[string]any {
	out := map[string]any{}
	for k, v := range asObject(body["changes"]) {
		out[k] = asObject(v)["from"]
	}
	for field, name := range map[string]string{"label": "name", "assignee": "login", "milestone": "title", "type": "name"} {
		if v, there := body[field]; there && field != object {
			out[field] = asObject(v)[name]
		}
	}
	return out
}

// withheldFor are the deliveries, each its event and action, with the open
// question of one that is withheld.
func withheldFor(ds []deliveryJSON) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		name := d.Event + " " + d.Action
		if d.State == "withheld" {
			_, question, _ := strings.Cut(d.Reason, "open question ")
			name += " " + strings.TrimSuffix(question, ")")
		}
		out = append(out, name)
	}
	return out
}

// issueStep is one step of the life test.
type issueStep struct {
	name string
	do   func()
	want []string
	// about is where the object is read, and own what else the payloads say.
	about string
	own   map[string]any
}

// checkStep runs a step and checks what it owes. It is what is to be sent.
func (h issueHooks) checkStep(step issueStep) (sent []string) {
	h.t.Helper()
	var reading any
	if strings.HasSuffix(step.name, "deleted") {
		reading = h.read(nil, step.about)
	}
	if _, dated := step.own["due_on"]; dated {
		step.own["due_on"] = asObject(h.read(nil, step.about))["due_on"]
	}
	got := h.told(step.do)
	if !slices.Equal(withheldFor(got), step.want) {
		h.t.Fatalf("%s: owed %q, want %q", step.name, withheldFor(got), step.want)
	}
	if reading == nil && step.about != "" {
		reading = h.read(nil, step.about)
	}
	object := map[string]string{"issues": "issue", "labels": "label", "milestones": "milestone"}[strings.Split(step.about+"/", "/")[1]]
	own := map[string]any{}
	for _, d := range got {
		if d.State != "owed" {
			continue
		}
		sent = append(sent, d.Event+" "+d.Action)
		if d.Event == "label" && object == "issue" {
			continue // the label an issue is given
		}
		maps.Copy(own, h.checkObject(step.name, d, object, reading))
	}
	if !maps.Equal(own, step.own) {
		h.t.Errorf("%s: says %v, want %v", step.name, own, step.own)
	}
	return sent
}

// checkObject checks a payload's object against its reading, and its envelope.
// It is the payload's own words.
func (h issueHooks) checkObject(step string, d deliveryJSON, object string, reading any) map[string]any {
	h.t.Helper()
	body := decodeBody(h.t, d)
	if !reflect.DeepEqual(body[object], reading) {
		h.t.Errorf("%s: %s %s has\n%v\nand REST\n%v", step, d.Event, d.Action, body[object], reading)
	}
	if _, there := body["changes"]; there != (d.Action == "edited") {
		h.t.Errorf("%s: changes is there: %v", step, there)
	}
	if asObject(body["repository"])["full_name"] != world.RepoLedger || asObject(body["sender"])["login"] == nil {
		h.t.Errorf("%s: in %v by %v", step, body["repository"], body["sender"])
	}
	return ownWords(body, object)
}

// TestIssueWebhooks: an issue's life, and a label's and a milestone's, over
// both APIs, as an App that triages is told of it. Each object is what its token
// reads over REST at that moment, a deleted one what it read just before.
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#issues
func TestIssueWebhooks(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	h := newIssueHooks(t, app.srv.URL)
	const post, patch, put, remove = http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete
	const issue, label, milestone = "/issues/2", "/labels/triage", "/milestones/1"
	steps := []issueStep{
		{"a label", h.as(world.Alice, post, "/labels", `{"name":"triage","color":"00ff00","description":"To look at"}`), []string{"label created"}, label, nil},
		{"a milestone", h.as(world.Alice, post, "/milestones", `{"title":"Close","description":"The books","due_on":"2027-01-31T12:00:00Z"}`), []string{"milestone created"}, milestone, nil},
		{"opened", h.as(world.Bob, post, "/issues", `{"title":"Off by one","body":"In balance.go"}`), []string{"issues opened"}, issue, nil},
		{"labelled", h.as(world.Alice, post, issue+"/labels", `["triage"]`), []string{"issues labeled"}, issue, map[string]any{"label": "triage"}},
		{"with one that is made for it", h.as(world.Alice, post, issue+"/labels", `["new"]`), []string{"label created", "issues labeled"}, issue, map[string]any{"label": "new"}},
		{"taken off", h.as(world.Alice, remove, issue+"/labels/new", ""), []string{"issues unlabeled"}, issue, map[string]any{"label": "new"}},
		{"assigned", h.as(world.Alice, post, issue+"/assignees", `{"assignees":["bob"]}`), []string{"issues assigned", "issues status_changed W84"}, issue, map[string]any{"assignee": "bob"}},
		{"to another too", h.as(world.Alice, post, issue+"/assignees", `{"assignees":["alice"]}`), []string{"issues assigned"}, issue, map[string]any{"assignee": "alice"}},
		{"and no longer", h.as(world.Alice, remove, issue+"/assignees", `{"assignees":["alice"]}`), []string{"issues unassigned"}, issue, map[string]any{"assignee": "alice"}},
		{"edited", h.as(world.Bob, patch, issue, `{"title":"Off by two","body":"In entry.go"}`), []string{"issues edited"}, issue, map[string]any{"title": "Off by one", "body": "In balance.go"}},
		{"its title alone", h.as(world.Bob, patch, issue, `{"title":"Off by three","body":"In entry.go"}`), []string{"issues edited"}, issue, map[string]any{"title": "Off by two"}},
		{"the same again", h.as(world.Bob, patch, issue, `{"title":"Off by three"}`), []string{}, "", nil},
		{"in the milestone", h.as(world.Alice, patch, issue, `{"milestone":1}`), []string{"issues milestoned"}, issue, map[string]any{"milestone": "Close"}},
		{"out of it", h.as(world.Alice, patch, issue, `{"milestone":null}`), []string{"issues demilestoned"}, issue, map[string]any{"milestone": "Close"}},
		{"typed", h.as(world.Alice, patch, issue, `{"type":"Bug"}`), []string{"issues typed"}, issue, map[string]any{"type": "Bug"}},
		{"untyped", h.as(world.Alice, patch, issue, `{"type":null}`), []string{"issues untyped"}, issue, map[string]any{"type": "Bug"}},
		{"locked", h.as(world.Alice, put, issue+"/lock", `{"lock_reason":"resolved"}`), []string{"issues locked"}, issue, nil},
		{"unlocked", h.as(world.Alice, remove, issue+"/lock", ""), []string{"issues unlocked"}, issue, nil},
		{"pinned", h.graph("pinIssue"), []string{"issues pinned"}, issue, nil},
		{"unpinned", h.graph("unpinIssue"), []string{"issues unpinned"}, issue, nil},
		{"closed", h.as(world.Bob, patch, issue, `{"state":"closed","state_reason":"not_planned"}`), []string{"issues closed", "issues status_changed W84"}, issue, nil},
		{"reopened", h.graph("reopenIssue"), []string{"issues reopened", "issues status_changed W84"}, issue, nil},
		{"deleted", h.graph("deleteIssue"), []string{"issues deleted"}, issue, nil},
		{"the label changed", h.as(world.Alice, patch, label, `{"color":"ff0000","description":"Look at it"}`), []string{"label edited"}, label, map[string]any{"color": "00ff00", "description": "To look at"}},
		{"renamed", h.as(world.Alice, patch, label, `{"new_name":"seen"}`), []string{"label edited"}, "/labels/seen", map[string]any{"name": "triage"}},
		{"the same again", h.as(world.Alice, patch, "/labels/seen", `{"new_name":"seen"}`), []string{}, "", nil},
		{"and deleted", h.as(world.Alice, remove, "/labels/seen", ""), []string{"label deleted"}, "/labels/seen", nil},
		{"the milestone changed", h.as(world.Alice, patch, milestone, `{"title":"Closed","description":"All books","due_on":"2027-02-28T12:00:00Z"}`), []string{"milestone edited"}, milestone, map[string]any{"title": "Close", "description": "The books", "due_on": "due"}},
		{"done", h.as(world.Alice, patch, milestone, `{"state":"closed"}`), []string{"milestone closed"}, milestone, nil},
		{"not done, and renamed", h.as(world.Alice, patch, milestone, `{"state":"open","title":"Close"}`), []string{"milestone edited", "milestone opened"}, milestone, map[string]any{"title": "Closed"}},
		{"and deleted", h.as(world.Alice, remove, milestone, ""), []string{"milestone deleted"}, milestone, nil},
	}
	all := make([]string, 0, len(steps))
	for _, step := range steps {
		all = append(all, h.checkStep(step)...)
	}

	app.received()
	out := deliver(t, h.f, "")
	if sent := app.received(); !out.Settled || !slices.Equal(withoutInstallation(sent), all) {
		t.Errorf("the App got %q (settled %v)\nwant %q", sent, out.Settled, all)
	}
}

// withoutInstallation leaves out what the App was sent about itself.
func withoutInstallation(sent []string) []string {
	return slices.DeleteFunc(sent, func(name string) bool {
		event, _, _ := strings.Cut(name, " ")
		return event != "issues" && event != "label" && event != "milestone"
	})
}

// TestIssueWebhookAudience: issues takes Issues, a milestone Issues or Pull
// requests, and a label Metadata. An App without can't subscribe, by name, and
// one whose installation holds less gets nothing. What is done to a pull request
// is no issue's. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#milestone
func TestIssueWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	register := func(slug, events, may string) string {
		return eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: RAW(may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + slug, ContentType: orgdomain.HookJSON}, Events: RAW(events)})
	}
	const triage, pulls, none = `{"metadata":"read","issues":"read"}`, `{"metadata":"read","pull_requests":"read"}`, `{"metadata":"read"}`
	const every = `["issues","label","milestone"]`
	for _, tc := range []struct{ event, may, needs string }{
		{"issues", pulls, "issues: read"},
		{"issues", none, "issues: read"},
		{"milestone", none, "issues: read or pull_requests: read"},
		{"label", `{"issues":"read"}`, "metadata: read"},
	} {
		r := h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: "unable", Name: "unable", Owner: "acme", URL: "https://acme.test/unable", Permissions: RAW(tc.may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/unable", ContentType: orgdomain.HookJSON}, Events: []string{tc.event}}))
		if r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, tc.event) || !strings.Contains(r.body, tc.needs) {
			t.Errorf("%s with %s: %d %s", tc.event, tc.may, r.status, r.body)
		}
	}
	for _, app := range []struct{ slug, events, may, granted, repo string }{
		{"triager", every, triage, triage, "ledger"},
		{"elsewhere", every, triage, triage, "api"},
		{"held-back", every, triage, none, "ledger"},
		{"puller", `["label","milestone"]`, pulls, pulls, "ledger"},
		{"not-asking", `[]`, triage, triage, "ledger"},
	} {
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: app.slug, Name: app.slug, Owner: "acme", URL: "https://acme.test/" + app.slug, Permissions: RAW(app.may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + app.slug, ContentType: orgdomain.HookJSON}, Events: RAW(app.events)}))
		h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: app.slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{app.repo}, Permissions: RAW(app.granted)}))
	}
	for _, step := range []struct {
		name, method, path, body string
		want                     []string
	}{
		{"an issue", http.MethodPost, "/issues", `{"title":"Heard?"}`, []string{"triager issues opened owed"}},
		{"a label", http.MethodPost, "/labels", `{"name":"seen","color":"00ff00"}`, []string{"held-back label created owed", "puller label created owed", "triager label created owed"}},
		{"a milestone", http.MethodPost, "/milestones", `{"title":"Close"}`, []string{"puller milestone created owed", "triager milestone created owed"}},
		{"a pull request locked", http.MethodPut, "/issues/1/lock", "", nil},
		{"and put in the milestone", http.MethodPatch, "/issues/1", `{"milestone":1}`, nil},
	} {
		seq := h.f.twin.Status().Seq
		h.rest(world.Alice, step.method, ledgerAPI+step.path, step.body)
		got := slices.DeleteFunc(names(owedAfter(t, h.f, seq)), func(name string) bool { return strings.HasPrefix(name, "reviewer ") })
		slices.Sort(got)
		if !slices.Equal(got, step.want) {
			t.Errorf("%s: told %q, want %q", step.name, got, step.want)
		}
	}
}

// TestIssueWebhooksWithheld: what no document settles is owed by name. Not a
// recording.
func TestIssueWebhooksWithheld(t *testing.T) {
	t.Parallel()
	h := newIssueHooks(t, world.ReviewerHookURL)
	covers(t, h.f, `"ledger","api"`)
	event := func(typ, payload string) func() {
		return func() { h.t.Helper(); h.f.tell(ownerEvent(typ, payload)) }
	}
	issue := func(typ, more string) func() { return event(typ, `{"repo":"acme/ledger",`+more+`}`) }
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/milestones", `{"title":"One"}`)
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/milestones", `{"title":"Two"}`)
	bug := h.issueType("Bug")
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"opened with everything", h.as(world.Alice, http.MethodPost, "/issues", `{"title":"Full","labels":["bug","question"],"assignees":["bob"],"milestone":1,"type":"Bug"}`), []string{ // 2
			"issues opened", "issues milestoned W80", "issues assigned W80", "issues labeled W80", "issues labeled W80", "issues typed W80",
		}},
		{"its first body", h.as(world.Alice, http.MethodPatch, "/issues/2", `{"body":"Now"}`), []string{"issues edited W21"}},
		{"another milestone", h.as(world.Alice, http.MethodPatch, "/issues/2", `{"milestone":2}`), []string{"issues demilestoned W81", "issues milestoned"}},
		{"another type", h.as(world.Alice, http.MethodPatch, "/issues/2", `{"type":"Task"}`), []string{"issues  W81"}},
		{"and back", h.as(world.Alice, http.MethodPatch, "/issues/2", `{"type":"Bug"}`), []string{"issues  W81"}},
		{"its label deleted", h.as(world.Alice, http.MethodDelete, "/labels/question", ""), []string{"issues unlabeled W25", "label deleted"}},
		{"its milestone deleted", h.as(world.Alice, http.MethodDelete, "/milestones/2", ""), []string{"issues demilestoned W25", "milestone deleted"}},
		{"its type deleted", event("issue_type_deleted", fmt.Sprintf(`{"org":"acme","id":%s}`, bug)), []string{"issues untyped W87"}},
		{"its assignee no longer a collaborator", issue("collaborator_removed", `"user":"bob"`), []string{"issues unassigned W205", "issues status_changed W84"}},
		{"closed", h.as(world.Alice, http.MethodPatch, "/issues/2", `{"state":"closed"}`), []string{"issues closed", "issues status_changed W84"}},
		{"for another reason", issue("issue_reason_changed", `"number":2,"reason":"not_planned"`), []string{"issues status_changed W83"}},
		{"transferred", issue("issue_transferred", `"number":2,"to":"acme/api"`), []string{"issues transferred W82", "issues opened W82"}},
		{"a label's first description", func() {
			h.as(world.Alice, http.MethodPost, "/labels", `{"name":"bare","color":"00ff00"}`)()
			h.as(world.Alice, http.MethodPatch, "/labels/bare", `{"description":"Now"}`)()
		}, []string{"label created", "label edited W85"}},
		{"a milestone's first due date", h.as(world.Alice, http.MethodPatch, "/milestones/1", `{"due_on":"2027-02-28T12:00:00Z","state":"closed"}`), []string{"milestone edited W85", "milestone closed"}},
		{"closed by a merge", func() {
			h.as(world.Alice, http.MethodPost, "/issues", `{"title":"Fixed by a merge"}`)() // 3
			h.as(world.Alice, http.MethodPatch, "/pulls/1", `{"body":"Fixes #3"}`)()
			h.as(world.Alice, http.MethodPut, "/pulls/1/merge", "")()
		}, []string{"issues opened", "issues closed W88"}},
		{"every repository", func() {
			h.f.tell(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"issues": "read", "metadata": "read"}}))
			h.f.tell(eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "fresh", Visibility: orgdomain.Private}))
		}, []string{"label created W86"}},
	} {
		if got := withheldFor(h.told(step.do)); !slices.Equal(got, step.want) {
			t.Errorf("%s: owed %q, want %q", step.name, got, step.want)
		}
	}
}

// issueType is the ID of the organisation's issue type of that name.
func (h issueHooks) issueType(name string) string {
	h.t.Helper()
	var types []map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, "/orgs/acme/issue-types", world.Token(world.Owner), ""), http.StatusOK, &types)
	for _, typ := range types {
		if typ["name"] == name {
			return idOf(typ)
		}
	}
	h.t.Fatalf("no issue type %s", name)
	return ""
}
