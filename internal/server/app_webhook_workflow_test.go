package server

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const hookConfig = "/app/hook/config"

// newAppReviewer is the app-reviewer story (docs/base-world.md#app-reviewer)
// with its webhook pointing at hookURL, served over HTTP at a time when both
// REST versions exist, and an issuer of its App's credentials.
func newAppReviewer(t *testing.T, hookURL string, opts ...Option) (*fixture, apptest.Issuer) {
	t.Helper()
	w, err := world.AppReviewer(hookURL)
	if err != nil {
		t.Fatal(err)
	}
	seed := twintest.Of(t, w)
	f := serveEvents(t, seed, time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC), opts...)
	// Someone else's App, which has no webhook.
	other := []eventlog.Draft{eventlog.By("owen", orgdomain.AppRegistered{Slug: world.Critic, Name: "Critic", Owner: "acme", ClientID: world.WriterClientID(world.Critic), PublicKey: appkey.PublicPEM(appkey.For(world.Critic))})}
	f.tell(other...)
	return f, issuerOn(t, f)
}

// TestAppWebhookConfiguration is an App pointing its webhook at itself as it
// starts, as GitHub's docs describe the two operations. Offline and believed,
// not a recording:
// https://docs.github.com/en/rest/apps/webhooks#get-a-webhook-configuration-for-an-app
// https://docs.github.com/en/rest/apps/webhooks#update-a-webhook-configuration-for-an-app
func TestAppWebhookConfiguration(t *testing.T) {
	t.Parallel()
	const before, after = "http://127.0.0.1:8181/old", "http://127.0.0.1:8282/new"
	f, apps := newAppReviewer(t, before)
	jwt := apps.JWT(world.Reviewer)
	read := func(version string) map[string]string {
		t.Helper()
		var got map[string]string
		readerDecode(t, restComments(version).send(t, f, jwt, http.MethodGet, hookConfig, ""), http.StatusOK, &got)
		return got
	}
	config := func(url string) map[string]string {
		return map[string]string{"url": url, "content_type": "json", "insecure_ssl": "0", "secret": "********"}
	}
	for _, version := range []string{restDefault, restNext} {
		if got := read(version); !maps.Equal(got, config(before)) {
			t.Errorf("%s, as registered: %v", version, got)
		}
	}
	const secret = "fake-rotated-secret"
	var changed map[string]string
	readerDecode(t, f.do(http.MethodPatch, hookConfig, jwt, `{"url":"`+after+`","secret":"`+secret+`"}`), http.StatusOK, &changed)
	if !maps.Equal(changed, config(after)) {
		t.Errorf("changed: %v", changed)
	}
	for _, version := range []string{restDefault, restNext} {
		if got := read(version); !maps.Equal(got, config(after)) {
			t.Errorf("%s, read back: %v", version, got)
		}
	}
	// What it will get: every event its permissions let it have.
	var app struct{ Events []string }
	readerDecode(t, f.do(http.MethodGet, "/app", jwt, ""), http.StatusOK, &app)
	if !slices.Contains(app.Events, "pull_request") || !slices.Contains(app.Events, "check_run") {
		t.Errorf("events: %v", app.Events)
	}

	installation := apps.Token(world.Reviewer, world.Org, apptest.Ask{}).Token // an event
	log := f.written()
	for name, bearer := range map[string]string{
		"an installation token": installation,
		"the App's owner":       world.Token(world.Owner),
	} {
		for method, body := range map[string]string{http.MethodGet: "", http.MethodPatch: `{"secret":"theirs"}`} {
			if r := f.do(method, hookConfig, bearer, body); r.status != http.StatusUnauthorized {
				t.Errorf("%s by %s: %d %s", method, name, r.status, r.body)
			}
		}
	}
	// Another App has no webhook, and the JWT names whose it is: it reaches
	// neither this one nor one of its own.
	critic := apps.JWT(world.Critic)
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPatch: `{"secret":"theirs"}`} {
		r := f.do(method, hookConfig, critic, body)
		if r.status != http.StatusNotImplemented || !strings.Contains(r.body, "an App with no webhook") {
			t.Errorf("%s by another App: %d %s", method, r.status, r.body)
		}
	}
	if now := f.written(); now != log {
		t.Error("a refusal is written")
	}
}
