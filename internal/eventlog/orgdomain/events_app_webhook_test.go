package orgdomain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// hooked registers the App "hooked" (alice's organisation's) with a webhook,
// asking for permissions and subscribed to events.
func hooked(permissions map[string]string, events ...string) orgdomain.AppRegistered {
	return orgdomain.AppRegistered{
		Slug: "hooked", Name: "Hooked", Owner: "acme", Permissions: permissions, Events: events,
		Webhook: &orgdomain.Webhook{URL: "http://localhost:8181/hook", ContentType: orgdomain.HookJSON, Secret: "s3cret"},
	}
}

// changedHook is hooked's webhook with one change.
func changedHook(change func(*orgdomain.Webhook)) orgdomain.AppRegistered {
	p := hooked(nil)
	change(p.Webhook)
	return p
}

// refuses tries an event that must be refused for the reason, naming says,
// and leave the log as it was.
func (w *world) refuses(t *testing.T, name, actor string, p eventlog.Payload, want error, says string) {
	t.Helper()
	before := w.log.Len()
	if err := w.try(actor, p); !errors.Is(err, want) || !strings.Contains(err.Error(), says) {
		t.Errorf("%s: error = %v, want %v saying %q", name, err, want, says)
	}
	if w.log.Len() != before {
		t.Errorf("%s: a rejected event was recorded", name)
	}
}

func TestAppWebhookRegistrationRefusals(t *testing.T) {
	t.Parallel()
	reads := map[string]string{"pull_requests": "read", "metadata": "read"}
	noHook := hooked(reads, "pull_request")
	noHook.Webhook = nil
	w := base(t)
	for _, c := range []struct {
		name string
		p    orgdomain.AppRegistered
		says string
	}{
		{"events without a webhook", noHook, "no webhook"},
		{"no URL", changedHook(func(h *orgdomain.Webhook) { h.URL = "" }), "http(s) URL"},
		{"a URL that isn't http", changedHook(func(h *orgdomain.Webhook) { h.URL = "ftp://acme.test" }), `"ftp://acme.test"`},
		{"a URL without a host", changedHook(func(h *orgdomain.Webhook) { h.URL = "http://:80/x" }), "http(s) URL"},
		{"no content type", changedHook(func(h *orgdomain.Webhook) { h.ContentType = "" }), "json or form"},
		{"an unknown content type", changedHook(func(h *orgdomain.Webhook) { h.ContentType = "xml" }), `"xml"`},
		{"the mask as the secret", changedHook(func(h *orgdomain.Webhook) { h.Secret = orgdomain.HookSecretMask }), "mask"},
		{"an event outside the table", hooked(reads, "issues"), `"issues"`},
		{"an event no App subscribes to", hooked(reads, "installation"), `can't subscribe to the webhook event "installation"`},
		{"ping", hooked(reads, "ping"), `can't subscribe to the webhook event "ping"`},
		{"an event without its permission", hooked(reads, "push"), `"push" needs contents: read`},
		{"an event with no permissions told", hooked(nil, "pull_request"), `"pull_request" needs pull_requests: read`},
		{"an event twice", hooked(reads, "pull_request", "pull_request"), "twice"},
	} {
		w.refuses(t, c.name, "alice", c.p, eventlog.ErrInvalid, c.says)
	}
}

func TestAppWebhookChangeRefusals(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("alice", hooked(map[string]string{"pull_requests": "write"}, "pull_request"))
	const bot = "hooked[bot]"
	url := new("https://acme.test/hook")
	for _, c := range []struct {
		name, actor string
		p           eventlog.Payload
		want        error
		says        string
	}{
		{"configure an unknown App", "builder[bot]", orgdomain.AppWebhookConfigured{App: "nope", URL: url}, eventlog.ErrReference, `"nope"`},
		{"configure another App's", "builder[bot]", orgdomain.AppWebhookConfigured{App: "hooked", URL: url}, eventlog.ErrNotAllowed, bot},
		{"configure as its owner", "alice", orgdomain.AppWebhookConfigured{App: "hooked", URL: url}, eventlog.ErrNotAllowed, bot},
		{"configure without a webhook", "builder[bot]", orgdomain.AppWebhookConfigured{App: "builder", URL: url}, eventlog.ErrReference, "builder has no webhook"},
		{"configure a built-in App's", orgdomain.ActionsBot, orgdomain.AppWebhookConfigured{App: orgdomain.ActionsApp, URL: url}, eventlog.ErrNotAllowed, orgdomain.ActionsApp},
		{"configure nothing", bot, orgdomain.AppWebhookConfigured{App: "hooked"}, eventlog.ErrInvalid, "changes something"},
		{"a bad URL", bot, orgdomain.AppWebhookConfigured{App: "hooked", URL: new("")}, eventlog.ErrInvalid, "http(s) URL"},
		{"a bad content type", bot, orgdomain.AppWebhookConfigured{App: "hooked", ContentType: new(orgdomain.HookContentType("xml"))}, eventlog.ErrInvalid, `"xml"`},
		{"an empty secret", bot, orgdomain.AppWebhookConfigured{App: "hooked", Secret: new("")}, eventlog.ErrInvalid, "empty"},
		{"the mask as the secret", bot, orgdomain.AppWebhookConfigured{App: "hooked", Secret: new(orgdomain.HookSecretMask)}, eventlog.ErrInvalid, "mask"},
		{"change an unknown App's", "alice", orgdomain.AppWebhookChanged{App: "nope", Active: new(false)}, eventlog.ErrReference, `"nope"`},
		{"change as the App", bot, orgdomain.AppWebhookChanged{App: "hooked", Active: new(false)}, eventlog.ErrReference, bot},
		{"change as a member", "bob", orgdomain.AppWebhookChanged{App: "hooked", Active: new(false)}, eventlog.ErrNotAllowed, "not an owner"},
		{"change without a webhook", "alice", orgdomain.AppWebhookChanged{App: "builder", Active: new(false)}, eventlog.ErrReference, "builder has no webhook"},
		{"change nothing", "alice", orgdomain.AppWebhookChanged{App: "hooked"}, eventlog.ErrInvalid, "changes something"},
		{"subscribe without the permission", "alice", orgdomain.AppWebhookChanged{App: "hooked", Events: []string{"status"}}, eventlog.ErrInvalid, `"status" needs statuses: read`},
		{"subscribe outside the table", "alice", orgdomain.AppWebhookChanged{App: "hooked", Events: []string{"workflow_dispatch"}}, eventlog.ErrInvalid, `"workflow_dispatch"`},
	} {
		w.refuses(t, c.name, c.actor, c.p, c.want, c.says)
	}
}

// Only through no installation: a JWT is the App itself.
func TestAppWebhookConfiguredThroughAnInstallation(t *testing.T) {
	t.Parallel()
	w := base(t)
	w.do("alice", hooked(map[string]string{"metadata": "read"}))
	in := w.do("alice", orgdomain.AppInstalled{App: "hooked", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}})
	before := w.log.Len()
	_, err := w.log.Append(eventlog.Draft{Actor: "hooked[bot]", Installation: in.Seq, Payload: orgdomain.AppWebhookConfigured{App: "hooked", InsecureSSL: new(true)}})
	if !errors.Is(err, eventlog.ErrNotAllowed) || w.log.Len() != before {
		t.Errorf("error = %v, want ErrNotAllowed and nothing recorded", err)
	}
}

// The table's rules, believed (docs/webhooks.md#who-gets-a-delivery).
func TestAppEvents(t *testing.T) {
	t.Parallel()
	// What the two permissions give, by what must be there and what can't be:
	// the whole list grows with each family built, and the table is the rule.
	got := orgdomain.SubscribableEvents(map[string]string{"pull_requests": "read", "metadata": "read"})
	for _, name := range []string{"label", "milestone", "pull_request", "pull_request_review", "pull_request_review_comment", "pull_request_review_thread", "repository"} {
		if !slices.Contains(got, name) {
			t.Errorf("with pull_requests and metadata: %v, without %s", got, name)
		}
	}
	for _, name := range []string{"check_run", "installation", "issues", "ping", "push"} {
		if slices.Contains(got, name) {
			t.Errorf("with pull_requests and metadata: %v, with %s", got, name)
		}
	}
	if !slices.IsSorted(got) {
		t.Errorf("with pull_requests and metadata: %v, not sorted", got)
	}
	if got := orgdomain.SubscribableEvents(nil); got == nil || len(got) != 0 {
		t.Errorf("with no permissions: %#v, want an empty list", got)
	}
	for _, c := range []struct {
		name        string
		subscribed  []string
		permissions map[string]string
		want        []string
	}{
		{"what is held", []string{"push", "pull_request"}, map[string]string{"pull_requests": "read"}, []string{"pull_request"}},
		{"checks: write adds its events", []string{"push"}, map[string]string{"checks": "write", "contents": "read"}, []string{"check_run", "check_suite", "push"}},
		{"checks: read adds none", nil, map[string]string{"checks": "read"}, []string{}},
		{"either of a milestone's two", []string{"milestone"}, map[string]string{"issues": "read"}, []string{"milestone"}},
		{"neither of them", []string{"milestone"}, map[string]string{"metadata": "read"}, []string{}},
		{"an event no App can have", []string{"package"}, map[string]string{"packages": "write"}, []string{}},
		{"checks: read, subscribed to one", []string{"check_run"}, map[string]string{"checks": "read"}, []string{"check_run"}},
	} {
		if got := orgdomain.AppEvents(c.subscribed, c.permissions); got == nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %#v, want %v", c.name, got, c.want)
		}
	}
	table := orgdomain.WebhookEvents()
	if !slices.IsSortedFunc(table, func(a, b orgdomain.WebhookEvent) int { return strings.Compare(a.Name, b.Name) }) {
		t.Error("the table isn't by name, the order events are served in")
	}
	for _, e := range table {
		if (e.Unsubscribable || e.OwnOnly) != (e.Permission == "") {
			t.Errorf("%s: an event needs a permission or can't be subscribed to", e.Name)
		}
	}
}
