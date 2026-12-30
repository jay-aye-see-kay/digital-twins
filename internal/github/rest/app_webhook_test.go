package rest

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const hookConfigPath = "/app/hook/config"

// newAppReviewer is the app-reviewer story (docs/base-world.md#app-reviewer)
// behind the REST handler, and an issuer of its App's credentials.
func newAppReviewer(t *testing.T) (*fixture, apptest.Issuer) {
	t.Helper()
	seed := twintest.Stories(t, world.StoryAppReviewer)
	f := newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
	return f, apptest.New(t, f.tw.Twin, func(method, path, bearer, body string) (int, string) {
		r := f.send(method, "token:"+bearer, path, body)
		return r.Status, r.Raw
	})
}

// registerApp registers an App of acme's whose JWTs apps signs, with the
// webhook given as JSON ("" for none).
func (f *fixture) registerApp(slug, webhook string) {
	f.t.Helper()
	app := orgdomain.AppRegistered{Slug: slug, Name: "Hooked", Owner: "acme", URL: "https://acme.test/hooked", ClientID: world.WriterClientID(slug), PublicKey: publicPEM(slug), Permissions: map[string]string{"checks": "write", "metadata": "read"}}
	if webhook != "" {
		app.Webhook = twintest.JSON[*orgdomain.Webhook](f.t, webhook)
	}
	f.append(eventlog.By("owen", app))
}

// TestAppWebhookConfig: what each field given changes, in the App's own
// event, and the whole configuration read back. Believed, from GitHub's
// description of the two operations.
func TestAppWebhookConfig(t *testing.T) {
	f, apps := newAppReviewer(t)
	jwt := "token:" + apps.JWT(world.Reviewer)
	want := map[string]any{"url": world.ReviewerHookURL, "content_type": "json", "secret": "********", "insecure_ssl": "0"}
	r := f.get(jwt, hookConfigPath)
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t); !maps.Equal(got, want) {
		t.Errorf("as seeded: %v, want %v", got, want)
	}
	const bot = world.Reviewer + orgdomain.BotSuffix
	for _, c := range []struct {
		body    string
		payload orgdomain.AppWebhookConfigured
		field   string
		value   any
	}{
		{`{"url":"http://localhost:9/a?b=c"}`, orgdomain.AppWebhookConfigured{URL: new("http://localhost:9/a?b=c")}, "url", "http://localhost:9/a?b=c"},
		{`{"content_type":"form"}`, orgdomain.AppWebhookConfigured{ContentType: new(orgdomain.HookForm)}, "content_type", "form"},
		{`{"secret":"another"}`, orgdomain.AppWebhookConfigured{Secret: new("another")}, "secret", "********"},
		{`{"insecure_ssl":"1"}`, orgdomain.AppWebhookConfigured{InsecureSSL: new(true)}, "insecure_ssl", "1"},
		{`{"insecure_ssl":0}`, orgdomain.AppWebhookConfigured{InsecureSSL: new(false)}, "insecure_ssl", "0"},
		{`{"insecure_ssl":1}`, orgdomain.AppWebhookConfigured{InsecureSSL: new(true)}, "insecure_ssl", "1"},
		{`{"insecure_ssl":"0"}`, orgdomain.AppWebhookConfigured{InsecureSSL: new(false)}, "insecure_ssl", "0"},
	} {
		c.payload.App = world.Reviewer
		want[c.field] = c.value
		twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPatch, jwt, hookConfigPath, c.body) }, twintest.Want{Actor: bot, Payload: c.payload})
		wantStatus(t, r, http.StatusOK, "")
		if got := r.object(t); !maps.Equal(got, want) {
			t.Errorf("PATCH %s: %v, want %v", c.body, got, want)
		}
	}
}

// TestAppWebhookConfigRefusals: who can't, and what the twin refuses by name
// as GitHub documents no answer to it.
func TestAppWebhookConfigRefusals(t *testing.T) {
	f, apps := newAppReviewer(t)
	f.registerApp("hookless", "")
	jwt := "token:" + apps.JWT(world.Reviewer)
	hookless := "token:" + apps.JWT("hookless")
	installation := "token:" + apps.Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	const undecoded, twins = "A JSON web token could not be decoded", "not implemented: GitHub's answer to "
	for _, c := range []struct {
		name, viewer, method, body string
		status                     int
		message                    string // whole, or for the domain's reasons a part
	}{
		{"read by an installation token", installation, http.MethodGet, "", http.StatusUnauthorized, undecoded},
		{"read by the App's owner", world.Owner, http.MethodGet, "", http.StatusUnauthorized, undecoded},
		{"read by nobody", anon, http.MethodGet, "", http.StatusUnauthorized, "Requires authentication"},
		{"read without a webhook", hookless, http.MethodGet, "", http.StatusNotImplemented, twins + "the webhook configuration of an App with no webhook"},
		{"write by an installation token", installation, http.MethodPatch, `{"secret":"x"}`, http.StatusUnauthorized, undecoded},
		{"write by the App's owner", world.Owner, http.MethodPatch, `{"secret":"x"}`, http.StatusUnauthorized, undecoded},
		{"write by nobody", anon, http.MethodPatch, `{"secret":"x"}`, http.StatusUnauthorized, "Requires authentication"},
		{"write without a webhook", hookless, http.MethodPatch, `{"secret":"x"}`, http.StatusNotImplemented, twins + "the webhook configuration of an App with no webhook"},
		{"an insecure_ssl of neither", jwt, http.MethodPatch, `{"insecure_ssl":"yes"}`, http.StatusNotImplemented, twins + "a webhook's insecure_ssl other than 0 or 1"},
		{"an insecure_ssl number of neither", jwt, http.MethodPatch, `{"insecure_ssl":2}`, http.StatusNotImplemented, twins + "a webhook's insecure_ssl other than 0 or 1"},
		{"nothing to change", jwt, http.MethodPatch, `{}`, http.StatusNotImplemented, "changes something"},
		{"an unknown content type", jwt, http.MethodPatch, `{"content_type":"xml"}`, http.StatusNotImplemented, "json or form, not \"xml\""},
		{"a URL that isn't http", jwt, http.MethodPatch, `{"url":"ftp://acme.test/x"}`, http.StatusNotImplemented, "http(s) URL"},
		{"an empty secret", jwt, http.MethodPatch, `{"secret":""}`, http.StatusNotImplemented, "set to empty"},
		{"the secret's mask", jwt, http.MethodPatch, `{"secret":"********"}`, http.StatusNotImplemented, "mask it reads as"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.viewer, hookConfigPath, c.body) })
			if got := str(t, r.object(t), "message"); r.Status != c.status || got != c.message && (c.status != http.StatusNotImplemented || !strings.Contains(got, c.message)) {
				t.Errorf("%d %s, want %d %q", r.Status, r.Raw, c.status, c.message)
			}
		})
	}
}

// eventsOf is a body's events.
func eventsOf(t *testing.T, r reply) []string {
	t.Helper()
	wantStatus(t, r, http.StatusOK, "")
	list, ok := r.object(t)["events"].([]any)
	if !ok {
		t.Fatalf("no events: %s", r.Raw)
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, fmt.Sprint(e))
	}
	return out
}

// TestAppWebhookEvents: events on an App and its installation are what it is
// subscribed to and what checks: write adds, and nothing without a webhook
// (docs/webhooks.md#who-gets-a-delivery, W16).
func TestAppWebhookEvents(t *testing.T) {
	f, apps := newAppReviewer(t)
	jwt := "token:" + apps.JWT(world.Reviewer)
	// Every event its permissions let it have (the story subscribes to them
	// all), from the table, so that a new family's event needs no edit here.
	all := orgdomain.AppEvents(orgdomain.SubscribableEvents(world.ReviewerPermissions()), world.ReviewerPermissions())
	for _, name := range []string{"check_run", "issue_comment", "pull_request", "push"} {
		if !slices.Contains(all, name) {
			t.Fatalf("the reviewer's events %v lack %s", all, name)
		}
	}
	if slices.Contains(all, "installation") || slices.Contains(all, "status") {
		t.Fatalf("the reviewer's events %v have one every App gets, or one it may not read", all)
	}
	check := func(when string, app, installation []string) {
		t.Helper()
		if got := eventsOf(t, f.get(jwt, "/app")); !slices.Equal(got, app) {
			t.Errorf("%s, GET /app: %v, want %v", when, got, app)
		}
		if got := eventsOf(t, f.get(world.Owner, "/apps/"+world.Reviewer)); !slices.Equal(got, app) {
			t.Errorf("%s, GET /apps/%s: %v, want %v", when, world.Reviewer, got, app)
		}
		if got := eventsOf(t, f.get(jwt, "/repos/"+world.RepoLedger+"/installation")); !slices.Equal(got, installation) {
			t.Errorf("%s, its installation: %v, want %v", when, got, installation)
		}
	}
	check("seeded", all, all)
	f.append(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"pull_request", "push"}}))
	two := []string{"check_run", "check_suite", "pull_request", "push"}
	check("subscribed to two", two, two)
	f.append(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: map[string]string{"contents": "read", "metadata": "read"}}))
	check("the installation holds contents alone", two, []string{"push"})

	f.registerApp("hookless", "")
	if got := eventsOf(t, f.get(world.Owner, "/apps/hookless")); len(got) != 0 {
		t.Errorf("an App with checks: write and no webhook: %v, want none", got)
	}
	f.registerApp("unsubscribed", `{"url":"http://localhost:8181/x","content_type":"json"}`)
	if got := eventsOf(t, f.get(world.Owner, "/apps/unsubscribed")); !slices.Equal(got, []string{"check_run", "check_suite"}) {
		t.Errorf("an App with checks: write and a webhook: %v, want the automatic two", got)
	}
	// Without a secret the optional field is left out.
	r := f.get("token:"+apps.JWT("unsubscribed"), hookConfigPath)
	wantStatus(t, r, http.StatusOK, "")
	if _, ok := r.object(t)["secret"]; ok {
		t.Errorf("a webhook without a secret: %s", r.Raw)
	}
}

// publicPEM is the public key of the key apptest signs the App's JWTs with.
func publicPEM(slug string) string { return appkey.PublicPEM(appkey.For(slug)) }
