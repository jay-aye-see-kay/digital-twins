package orgproj_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// hookedWorld is base with the App "hooked", asking for checks and contents
// at write and pull requests at read, installed on acme with contents only.
func hookedWorld(t *testing.T) (w *world, app int64) {
	t.Helper()
	w = newWorld(t, time.Second).base()
	app = w.do("alice", orgdomain.AppRegistered{
		Slug: "hooked", Name: "Hooked", Owner: "acme",
		Permissions: map[string]string{"checks": "write", "contents": "write", "pull_requests": "read"},
		Webhook:     &orgdomain.AppWebhook{URL: "http://localhost:8181/hook", ContentType: orgdomain.HookJSON, Secret: "s3cret"},
		Events:      []string{"push", "pull_request"},
	}).Seq
	w.do("alice", orgdomain.AppInstalled{App: "hooked", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "read"}})
	return w, app
}

func (w *world) hook() orgproj.AppWebhook {
	w.t.Helper()
	h, err := orgproj.NewReader(w.proj).AppWebhook(w.t.Context(), "hooked")
	if err != nil {
		w.t.Fatal(err)
	}
	return h
}

// wantEvents checks what the App gets, and what its installation does.
func (w *world) wantEvents(when string, app, installation []string) {
	w.t.Helper()
	rd := orgproj.NewReader(w.proj)
	a, err := rd.AppBySlug(w.t.Context(), "hooked")
	if err != nil {
		w.t.Fatal(err)
	}
	in, err := rd.AppInstallationOn(w.t.Context(), "hooked", "acme")
	if err != nil {
		w.t.Fatal(err)
	}
	if !slices.Equal(a.Events, app) || !slices.Equal(in.Events, installation) {
		w.t.Errorf("%s: the App gets %v and its installation %v, want %v and %v", when, a.Events, in.Events, app, installation)
	}
}

func TestAppWebhook(t *testing.T) {
	t.Parallel()
	w, app := hookedWorld(t)
	h := w.hook()
	if h.ID == app || h.ID != orgdomain.AppWebhookID(app) || h.URL != "http://localhost:8181/hook" || h.ContentType != orgdomain.HookJSON ||
		h.Secret == nil || *h.Secret != "s3cret" || h.InsecureSSL || !h.Active {
		t.Errorf("as registered: %+v", h)
	}

	// Each field given changes, and only those; and the App's updated_at.
	before := w.appTimes(t)
	w.do("hooked[bot]", orgdomain.AppWebhookConfigured{App: "hooked", Secret: new("another")})
	if h = w.hook(); *h.Secret != "another" || h.URL != "http://localhost:8181/hook" || h.ContentType != orgdomain.HookJSON || h.InsecureSSL {
		t.Errorf("a new secret: %+v", h)
	}
	w.do("hooked[bot]", orgdomain.AppWebhookConfigured{App: "hooked", URL: new("https://acme.test/x"), ContentType: new(orgdomain.HookForm), InsecureSSL: new(true)})
	if h = w.hook(); *h.Secret != "another" || h.URL != "https://acme.test/x" || h.ContentType != orgdomain.HookForm || !h.InsecureSSL || !h.Active {
		t.Errorf("all but the secret: %+v", h)
	}
	if after := w.appTimes(t); !after.After(before) {
		t.Errorf("the App's updated_at %v, was %v", after, before)
	}
	w.do("alice", orgdomain.AppWebhookChanged{App: "hooked", Active: new(false)})
	if h = w.hook(); h.Active {
		t.Error("deactivated, but active")
	}
	w.wantEvents("deactivated", []string{"check_run", "check_suite", "pull_request", "push"}, []string{"push"})
}

func (w *world) appTimes(t *testing.T) time.Time {
	t.Helper()
	a, err := orgproj.NewReader(w.proj).AppBySlug(t.Context(), "hooked")
	if err != nil {
		t.Fatal(err)
	}
	return a.UpdatedAt
}

// What an App gets follows its subscriptions and its permissions, an
// installation's its own permissions. A subscription lost with its
// permission doesn't come back with it (inferred).
func TestAppWebhookEvents(t *testing.T) {
	t.Parallel()
	w, _ := hookedWorld(t)
	w.wantEvents("registered", []string{"check_run", "check_suite", "pull_request", "push"}, []string{"push"})
	w.do("alice", orgdomain.AppPermissionsChanged{App: "hooked", Permissions: map[string]string{"pull_requests": "read"}})
	w.wantEvents("without contents and checks", []string{"pull_request"}, []string{})
	w.do("alice", orgdomain.AppPermissionsChanged{App: "hooked", Permissions: map[string]string{"contents": "read", "pull_requests": "read"}})
	w.wantEvents("contents again", []string{"pull_request"}, []string{})
	w.do("alice", orgdomain.AppWebhookChanged{App: "hooked", Events: []string{"push"}})
	w.wantEvents("subscribed to push alone", []string{"push"}, []string{"push"})
	w.do("alice", orgdomain.AppWebhookChanged{App: "hooked", Events: []string{}})
	w.wantEvents("subscribed to nothing", []string{}, []string{})
}

// An App without a webhook gets nothing, whatever its permissions.
func TestAppWithoutWebhook(t *testing.T) {
	t.Parallel()
	w := newWorld(t, time.Second).base()
	w.do("alice", orgdomain.AppRegistered{Slug: "quiet", Name: "Quiet", Owner: "acme", Permissions: map[string]string{"checks": "write"}})
	rd := orgproj.NewReader(w.proj)
	if _, err := rd.AppWebhook(t.Context(), "quiet"); !errors.Is(err, orgproj.ErrNotFound) {
		t.Errorf("its webhook: %v, want ErrNotFound", err)
	}
	a, err := rd.AppBySlug(t.Context(), "quiet")
	if err != nil || a.Events == nil || len(a.Events) != 0 {
		t.Errorf("events %#v (%v), want an empty list", a.Events, err)
	}
}
