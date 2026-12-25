package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const ledgerHooks = ledgerAPI + "/hooks"

// repoHooks are the webhooks a repository's admin works with over REST, beside
// the reviewer App's on the same repository.
type repoHooks struct {
	*pushHooks
	ci *hookApp // the repository's webhook's receiver
	id int64
}

func (h *repoHooks) owner(method, path, body string, want int, out any) {
	h.t.Helper()
	r := h.f.do(method, path, world.Token(world.Owner), body)
	if r.status != want {
		h.t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(r.body), out); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h *repoHooks) path(more string) string { return fmt.Sprintf("%s/%d%s", ledgerHooks, h.id, more) }

func newRepoHooks(t *testing.T, app *hookApp, events string) *repoHooks {
	t.Helper()
	h := &repoHooks{pushHooks: newPushHooks(t, app.srv.URL+"/app"), ci: newHookApp(t)}
	h.ci.secret = "the repository's own"
	deliver(t, h.f, "")
	app.received()
	var made struct{ ID int64 }
	h.owner(http.MethodPost, ledgerHooks, fmt.Sprintf(`{"config":{"url":%q,"content_type":"json","secret":%q},"events":[%s]}`, h.ci.srv.URL+"/ci", h.ci.secret, events), http.StatusCreated, &made)
	h.id = made.ID
	return h
}

// TestRepositoryWebhook is a repository's admin with a server of their own, and
// no App of theirs: they make a webhook and are pinged, are told of a push and a
// pull request, find a delivery in the deliveries API and ask for it again, turn
// the webhook off and hear nothing, and delete it. An App on the same repository
// is told of the same causes, each time first. Offline and believed, not a
// recording:
// https://docs.github.com/en/webhooks/using-webhooks/creating-webhooks
// https://docs.github.com/en/webhooks/testing-and-troubleshooting-webhooks/redelivering-webhooks
func TestRepositoryWebhook(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	app := newHookApp(t)
	h := newRepoHooks(t, app, `"push","pull_request"`)
	seq := h.f.twin.Status().Seq
	out := deliver(t, h.f, "")
	if got := h.ci.received(); !slices.Equal(got, []string{"ping"}) || len(out.Delivered) != 1 {
		t.Fatalf("on creation the receiver got %q of %q", got, names(out.Delivered))
	}
	h.checkRepoPing(owedAfter(t, h.f, seq-1)[0])
	h.owner(http.MethodPost, h.path("/pings"), "", http.StatusNoContent, nil)
	deliver(t, h.f, "")
	if got := h.ci.received(); !slices.Equal(got, []string{"ping"}) {
		t.Errorf("asked for a ping, the receiver got %q", got)
	}

	// One cause, two deliveries: the App's, then the webhook's.
	before := h.f.twin.Status().Seq
	h.git("checkout", "--quiet", "-b", "ci")
	h.commit("alice@acme.test", "ci.yml")
	h.git("push", "--quiet", "origin", "ci")
	deliver(t, h.f, "")
	pushed := owedAfter(t, h.f, before)
	before = h.f.twin.Status().Seq
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"CI","head":"ci","base":"main"}`)
	deliver(t, h.f, "")
	opened := owedAfter(t, h.f, before)
	if got, want := h.ci.received(), []string{"push", "pull_request opened"}; !slices.Equal(got, want) {
		t.Errorf("the receiver got %q, want %q", got, want)
	}
	h.pair("push", pushed)
	h.pair("pull_request", opened)

	// The deliveries API, and one of them again.
	var list []deliveryItem
	h.owner(http.MethodGet, h.path("/deliveries"), "", http.StatusOK, &list)
	events := make([]string, len(list))
	for i, d := range list {
		events[i] = d.Event
		if d.Status != "OK" || d.InstallationID != nil || d.RepositoryID == nil {
			t.Errorf("listed: %+v", d)
		}
	}
	if !slices.Equal(events, []string{"pull_request", "push", "ping", "ping"}) {
		t.Fatalf("listed %q", events)
	}
	var push deliveryItem
	h.owner(http.MethodGet, h.path(fmt.Sprintf("/deliveries/%d", list[1].ID)), "", http.StatusOK, &push)
	if push.Request.Headers["X-GitHub-Event"] != "push" || !strings.Contains(string(push.Request.Payload), "refs/heads/ci") {
		t.Errorf("the push: %+v", push)
	}
	h.owner(http.MethodPost, h.path(fmt.Sprintf("/deliveries/%d/attempts", push.ID)), "", http.StatusAccepted, nil)
	deliver(t, h.f, "")
	if got := h.ci.received(); !slices.Equal(got, []string{"push"}) {
		t.Errorf("sent again: %q", got)
	}
	h.owner(http.MethodGet, h.path("/deliveries"), "", http.StatusOK, &list)
	if len(list) != 5 || !list[0].Redelivery || list[0].GUID != push.GUID {
		t.Errorf("listed after: %+v", list[0])
	}

	// Each is asked for as its own: the App's isn't the webhook's.
	h.owner(http.MethodGet, h.path(fmt.Sprintf("/deliveries/%d", pushed[0].ID)), "", http.StatusNotFound, nil)
	h.owner(http.MethodPost, h.path(fmt.Sprintf("/deliveries/%d/attempts", pushed[0].ID)), "", http.StatusNotFound, nil)

	// Off, it is told nothing, and what it was told can't be sent again (W10).
	h.owner(http.MethodPatch, h.path(""), `{"active":false}`, http.StatusOK, nil)
	h.owner(http.MethodPost, h.path(fmt.Sprintf("/deliveries/%d/attempts", push.ID)), "", http.StatusNotImplemented, nil)
	app.received()
	h.commit("alice@acme.test", "more.yml")
	h.git("push", "--quiet", "origin", "ci")
	deliver(t, h.f, "")
	if got := h.ci.received(); len(got) != 0 {
		t.Errorf("inactive, the receiver got %q", got)
	}
	if got := app.received(); !slices.Contains(got, "push") {
		t.Errorf("meanwhile the App got %q", got)
	}
	h.owner(http.MethodDelete, h.path(""), "", http.StatusNoContent, nil)
	h.owner(http.MethodGet, h.path("/deliveries"), "", http.StatusNotFound, nil)
	checkWebhookReplayStates(t, h.f)
	if got := h.ci.received(); len(got) != 0 {
		t.Errorf("the replay called the receiver: %q", got)
	}
}

// pair checks that an event was delivered to the App and then to the
// repository's webhook, with the same payload but for the App's installation, and
// each with its own headers.
func (h *repoHooks) pair(event string, all []deliveryJSON) {
	h.t.Helper()
	ds := slices.DeleteFunc(slices.Clone(all), func(d deliveryJSON) bool { return d.Event != event })
	if len(ds) != 2 || ds[0].App != world.Reviewer || ds[1].App != "" || ds[1].Hook.ID != h.id || ds[0].ID >= ds[1].ID {
		h.t.Fatalf("%s: delivered %q", event, names(all))
	}
	own := ds[1]
	if ds[0].GUID != own.GUID || own.Hook.Repo == 0 ||
		own.Headers["X-GitHub-Hook-Installation-Target-Type"] != "repository" ||
		own.Headers["X-GitHub-Hook-Installation-Target-ID"] != strconv.FormatInt(own.Hook.Repo, 10) {
		h.t.Errorf("%s: hook %+v, headers %v", event, own.Hook, own.Headers)
	}
	apps, theirs := decodeBody(h.t, ds[0]), decodeBody(h.t, own)
	if _, ok := theirs["installation"]; ok || apps["installation"] == nil {
		h.t.Errorf("%s: installation in the webhook's: %v, in the App's: %v", event, ok, apps["installation"])
	}
	for _, member := range []string{"repository", "organization", "sender"} {
		if theirs[member] == nil {
			h.t.Errorf("%s: no %s", event, member)
		}
	}
}

func (h *repoHooks) checkRepoPing(d deliveryJSON) {
	h.t.Helper()
	ping := decodeBody(h.t, d)
	var read map[string]any
	h.owner(http.MethodGet, h.path(""), "", http.StatusOK, &read)
	hook := asObject(ping["hook"])
	if ping["hook_id"] != float64(h.id) || len(hook) != len(read) || fmt.Sprint(hook) != fmt.Sprint(read) {
		h.t.Errorf("ping's hook %v, want REST's %v", hook, read)
	}
	if asObject(ping["repository"])["full_name"] != world.RepoLedger || asObject(ping["sender"])["login"] != world.Owner || ping["organization"] == nil || ping["installation"] != nil {
		h.t.Errorf("ping: %s", d.Body)
	}
	if strings.Contains(d.Body, h.ci.secret) {
		h.t.Error("a payload shows the secret")
	}
}

// checkWebhookReplayStates loads the saved log on another twin, which owes the
// same deliveries and calls nobody.
func checkWebhookReplayStates(t *testing.T, f *fixture) {
	t.Helper()
	saved := f.do(http.MethodGet, "/_twin/events", "", "").body
	again := serveEventsAs(t, f.srv.URL, []byte(saved), f.twin.ReadClock().Now)
	was, is := owedAfter(t, f, 0), owedAfter(t, again, 0)
	if len(was) != len(is) {
		t.Fatalf("replayed, %d deliveries, want %d", len(is), len(was))
	}
	for i := range was {
		state := was[i].State
		if state == "owed" || state == "withheld" {
			state = "past"
		}
		if was[i].Body != is[i].Body || was[i].ID != is[i].ID || was[i].Reason != is[i].Reason || is[i].State != state {
			t.Errorf("replayed: %+v\nwas %+v", is[i], was[i])
		}
	}
	if out := deliver(t, again, ""); len(out.Delivered) != 0 {
		t.Errorf("the replay sent %q", names(out.Delivered))
	}
}

// TestRepositoryWebhookAudience: which of a repository's webhooks an event goes
// to, in order, and what is withheld by name.
func TestRepositoryWebhookAudience(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	app := newHookApp(t)
	h := newRepoHooks(t, app, `"*"`)
	create := func(events string, active bool) int64 {
		var made struct{ ID int64 }
		h.owner(http.MethodPost, ledgerHooks, fmt.Sprintf(`{"config":{"url":%q},"events":[%s],"active":%v}`, "http://127.0.0.1:1/"+strconv.FormatBool(active)+strconv.Itoa(len(events)), events, active), http.StatusCreated, &made)
		return made.ID
	}
	all, status, inactive := h.id, create(`"status"`, true), create(`"push"`, false)
	// Two of them take every event, so the table checks those it names, and
	// leaves another family's, of the same causes, to that family's tests. A
	// step that names none checks every event.
	watched := map[string]bool{}
	to := func(step func(), named bool) []string {
		t.Helper()
		seq := h.f.twin.Status().Seq
		step()
		owed := owedAfter(t, h.f, seq)
		if named {
			owed = ofEvents(owed, watched)
		}
		out := make([]string, 0, len(owed))
		for _, d := range owed {
			who := d.App
			switch d.Hook.ID {
			case all:
				who = "all"
			case status:
				who = "one"
			case inactive:
				who = "inactive"
			}
			line := who + " " + d.Event
			if d.State == "withheld" {
				line += d.Reason[strings.LastIndex(d.Reason, " "):]
			}
			out = append(out, line)
		}
		return out
	}
	tip := h.tip("main")
	steps := []struct {
		name string
		step func()
		want []string
	}{
		{"a status", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/statuses/"+tip, `{"state":"success","context":"ci"}`)
		}, []string{"reviewer status", "all status", "one status"}},
		{"an issue", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/issues", `{"title":"Red"}`)
		}, []string{"reviewer issues", "all issues"}},
		{"a label and a milestone", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/labels", `{"name":"red","color":"ff0000"}`)
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/milestones", `{"title":"Green"}`)
		}, []string{"reviewer label", "all label", "reviewer milestone", "all milestone"}},
		{"an inactive webhook moved", func() {
			h.owner(http.MethodPatch, fmt.Sprintf("%s/%d/config", ledgerHooks, inactive), `{"url":"http://127.0.0.1:1/new"}`, http.StatusOK, nil)
		}, []string{}},
		{"a webhook turned on", func() {
			h.owner(http.MethodPatch, fmt.Sprintf("%s/%d", ledgerHooks, inactive), `{"active":true}`, http.StatusOK, nil)
		}, []string{"inactive ping W9)"}},
		{"another repository", func() {
			tell(t, h.f, ownerEvent("repo_created", `{"owner":"acme","name":"elsewhere","visibility":"private","auto_init":true}`))
		}, nil},
	}
	for _, c := range steps {
		for _, line := range c.want {
			watched[strings.Fields(line)[1]] = true
		}
	}
	for _, c := range steps {
		got := to(c.step, c.want != nil)
		if c.want == nil {
			got, c.want = slices.DeleteFunc(got, func(s string) bool { return strings.HasPrefix(s, "reviewer ") }), []string{}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
