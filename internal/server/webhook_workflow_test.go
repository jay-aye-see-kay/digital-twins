package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// owedAfter is the deliveries whose cause is after the sequence, as the control
// plane lists them.
func owedAfter(t *testing.T, f *fixture, seq int64) []deliveryJSON {
	t.Helper()
	var out webhooksJSON
	readerDecode(t, f.do(http.MethodGet, "/__control/webhooks", "", ""), http.StatusOK, &out)
	return slices.DeleteFunc(out.Deliveries, func(d deliveryJSON) bool { return d.Seq <= seq })
}

// installationEvents are the events an App is sent about itself. A test of them
// checks every delivery of theirs, and leaves another family's, which the same
// causes may come to make, to that family's tests.
func installationEvents() map[string]bool {
	return eventSet("ping", "installation", "installation_repositories")
}

func names(ds []deliveryJSON) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, strings.TrimSpace(d.App+" "+d.Event+" "+d.Action)+" "+d.State)
	}
	return out
}

func decodeBody(t *testing.T, d deliveryJSON) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(d.Body), &out); err != nil {
		t.Fatalf("%s %s: %v: %q", d.Event, d.Action, err, d.Body)
	}
	return out
}

// fullNames are the repositories a payload lists under the key.
func fullNames(t *testing.T, payload map[string]any, key string) []string {
	t.Helper()
	list, ok := payload[key].([]any)
	if !ok {
		t.Fatalf("%s is %v, want a list", key, payload[key])
	}
	out := make([]string, 0, len(list))
	for _, r := range list {
		row, _ := r.(map[string]any)
		name, _ := row["full_name"].(string)
		out = append(out, name)
	}
	return out
}

const (
	courier       = "courier"
	courierSecret = "fake-courier-secret"
	courierURL    = "http://127.0.0.1:8383/hook"
)

// courierSteps tells the life of an installation of a second App with a webhook
// over the control plane, and keeps the installation as the App reads it after
// each step.
type courierSteps struct {
	f       *fixture
	jwt     func() string
	perms   string
	reading map[string]map[string]any
}

func (s *courierSteps) tell(t *testing.T, step, typ, payload string) {
	t.Helper()
	s.f.tell(fmt.Sprintf(`{"actor":"owen","type":%q,"payload":%s}`, typ, payload))
	r := s.f.do(http.MethodGet, "/orgs/acme/installation", s.jwt(), "")
	if r.status == http.StatusOK {
		var in map[string]any
		readerDecode(t, r, http.StatusOK, &in)
		s.reading[step] = in
	}
}

func (s *courierSteps) selected(repos string) string {
	return fmt.Sprintf(`{"app":"courier","org":"acme","repository_selection":"selected","repositories":[%s],"permissions":%s}`, repos, s.perms)
}

// TestInstallationWebhooks is an App whose installation is made, changed,
// granted more and removed: what it is owed, in order. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#installation
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#installation_repositories
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#ping
func TestInstallationWebhooks(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	f, apps := newAppReviewer(t, "http://127.0.0.1:8181/webhook")
	for _, d := range owedAfter(t, f, 0) {
		if d.State != "past" {
			t.Errorf("caused by the seed, and %s: %s %s", d.State, d.Event, d.Action)
		}
	}
	start := f.twin.Status().Seq

	f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: "courier", Name: "Courier", Owner: "acme", ClientID: world.WriterClientID(courier), URL: "https://acme.test/courier", PublicKey: appkey.PublicPEM(appkey.For(courier)), Permissions: map[string]string{"contents": "write", "metadata": "read"}, Webhook: &orgdomain.Webhook{URL: courierURL, ContentType: orgdomain.HookJSON, Secret: courierSecret}}))
	s := &courierSteps{f: f, jwt: func() string { return apps.JWT(courier) }, perms: `{"metadata":"read"}`, reading: map[string]map[string]any{}}
	s.tell(t, "installed", "app_installed", s.selected(`"ledger"`))
	s.tell(t, "swapped", "app_installation_changed", s.selected(`"api","ops"`))
	s.perms = `{"contents":"read","metadata":"read"}`
	s.tell(t, "accepted", "app_installation_changed", s.selected(`"api","ops"`))
	early := ofEvents(owedAfter(t, f, start), installationEvents())
	s.tell(t, "all", orgdomain.AppInstallationChanged{App: "courier", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: RAW(s.perms)})
	s.tell(t, "uninstalled", orgdomain.AppUninstalled{App: "courier", Org: "acme"})

	got := ofEvents(owedAfter(t, f, start), installationEvents())
	want := []string{
		"courier ping owed",
		"courier installation created owed",
		"courier installation_repositories added owed",
		"courier installation_repositories removed owed",
		"courier installation new_permissions_accepted owed",
		"courier installation_repositories added owed",
		"courier installation deleted owed",
	}
	if !slices.Equal(names(got), want) {
		t.Fatalf("owed %q\nwant %q", names(got), want)
	}
	if !reflect.DeepEqual(got[:len(early)], early) {
		t.Error("deliveries changed after they were derived")
	}
	guids := map[string]bool{}
	for i, d := range got {
		if guids[d.GUID] || i > 0 && got[i-1].ID >= d.ID {
			t.Errorf("delivery %d has ID %d and GUID %s, after %+v", i, d.ID, d.GUID, got[max(i-1, 0)].ID)
		}
		guids[d.GUID] = true
		checkRequest(t, d)
	}

	// Each names the installation as GET read it at that moment: the deleted
	// one is as it last was.
	for i, step := range map[int]string{1: "installed", 2: "swapped", 3: "swapped", 4: "accepted", 5: "all", 6: "all"} {
		if in := decodeBody(t, got[i])["installation"]; !reflect.DeepEqual(in, any(s.reading[step])) {
			t.Errorf("%s %s: installation\n%v\nwant\n%v", got[i].Event, got[i].Action, in, s.reading[step])
		}
	}
	for i, repos := range map[int]map[string][]string{
		1: {"repositories": {"acme/ledger"}},
		2: {"repositories_added": {"acme/api", "acme/ops"}, "repositories_removed": {}},
		3: {"repositories_added": {}, "repositories_removed": {"acme/ledger"}},
		4: {"repositories": {"acme/api", "acme/ops"}},
	} {
		for key, want := range repos {
			if names := fullNames(t, decodeBody(t, got[i]), key); !slices.Equal(names, want) {
				t.Errorf("%s %s: %s %q, want %q", got[i].Event, got[i].Action, key, names, want)
			}
		}
	}
	if repos := fullNames(t, decodeBody(t, got[6]), "repositories"); !slices.Contains(repos, "acme/billing") || !slices.Contains(repos, "acme/ledger") {
		t.Errorf("deleted, with repositories %q: want every one it covered", repos)
	}
	for _, d := range got {
		sender, _ := decodeBody(t, d)["sender"].(map[string]any)
		if sender["login"] != "owen" {
			t.Errorf("%s %s: sender %v, want owen", d.Event, d.Action, sender["login"])
		}
	}
	checkPing(t, f, got[0])
}

// checkRequest checks a delivery's headers as a consumer would, with its own
// signature code.
func checkRequest(t *testing.T, d deliveryJSON) {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(courierSecret))
	mac.Write([]byte(d.Body))
	for name, want := range map[string]string{
		"Content-Type":                           "application/json",
		"X-GitHub-Delivery":                      d.GUID,
		"X-GitHub-Event":                         d.Event,
		"X-GitHub-Hook-ID":                       strconv.FormatInt(d.Hook.ID, 10),
		"X-GitHub-Hook-Installation-Target-ID":   strconv.FormatInt(d.AppID, 10),
		"X-GitHub-Hook-Installation-Target-Type": "", // W1
		"X-Hub-Signature-256":                    "sha256=" + hex.EncodeToString(mac.Sum(nil)),
	} {
		if got := d.Headers[name]; got != want {
			t.Errorf("%s %s: %s is %q, want %q", d.Event, d.Action, name, got, want)
		}
	}
	if d.Hook.URL != courierURL || d.Hook.ContentType != "json" {
		t.Errorf("%s %s: hook %+v", d.Event, d.Action, d.Hook)
	}
}

func checkPing(t *testing.T, f *fixture, d deliveryJSON) {
	t.Helper()
	ping := decodeBody(t, d)
	hook, _ := ping["hook"].(map[string]any)
	config, _ := hook["config"].(map[string]any)
	if ping["hook_id"] != hook["id"] || hook["id"] != float64(d.Hook.ID) || hook["app_id"] != float64(d.AppID) || hook["type"] != "App" || ping["zen"] == "" {
		t.Errorf("ping: %s", d.Body)
	}
	if config["secret"] != "********" || config["url"] != courierURL || strings.Contains(d.Body, courierSecret) {
		t.Errorf("ping's config: %v", config)
	}
	if strings.Contains(f.do(http.MethodGet, "/__control/webhooks", "", "").body, courierSecret) {
		t.Error("the control plane shows a webhook's secret")
	}
}

// TestWebhooksThatCantBeMade: what no document settles, and what isn't built,
// is listed with its reason and nothing to send.
func TestWebhooksThatCantBeMade(t *testing.T) {
	t.Parallel()
	f, _ := newAppReviewer(t, "http://127.0.0.1:8181/webhook")
	permissions, err := json.Marshal(world.ReviewerPermissions())
	if err != nil {
		t.Fatal(err)
	}
	reviewer := func(selection, permissions string) string {
		return fmt.Sprintf(`{"actor":"owen","type":"app_installation_changed","payload":{"app":"reviewer","org":"acme",%s,"permissions":%s}}`, selection, permissions)
	}
	const onLedger, onAll = `"repository_selection":"selected","repositories":["ledger"]`, `"repository_selection":"all"`
	steps := []struct {
		name string
		line []eventlog.Draft
		want []string // what is owed, or the withheld one's reason
	}{
		{"a comment", []eventlog.Draft{eventlog.By("alice", prdomain.IssueCommentPosted{Repo: "acme/ledger", Number: 1, Body: "hi"})}, []string{"issue_comment created"}},
		{"a comment where it isn't installed", []eventlog.Draft{eventlog.By("alice", prdomain.IssueCommentPosted{Repo: "acme/api", Number: 1, Body: "hi"})}, nil},
		{"a new URL", []eventlog.Draft{eventlog.By("reviewer[bot]", orgdomain.AppWebhookConfigured{App: "reviewer", URL: new("http://127.0.0.1:9/b")})}, []string{"ping: W9"}},
		{"a new secret", []eventlog.Draft{eventlog.By("reviewer[bot]", orgdomain.AppWebhookConfigured{App: "reviewer", Secret: new("other")})}, nil},
		{"no change", []eventlog.Draft{eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: RAW(string(permissions))})}, nil},
		{"every repository", []eventlog.Draft{eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: RAW(string(permissions))})}, []string{"installation_repositories added"}},
		{"a repository made", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "fresh", Visibility: orgdomain.Private})}, []string{"installation_repositories: W19", "label: W86", "repository created"}},
		{"a repository deleted", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoDeleted{Repo: "acme/fresh"})}, []string{"installation_repositories: W19"}},
		{"one repository again", []eventlog.Draft{eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: RAW(string(permissions))})}, []string{"installation_repositories: W18"}},
		{"fewer permissions", []eventlog.Draft{eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: map[string]string{"metadata": "read"}})}, []string{"installation: W17"}},
		{"a comment it may not read", []eventlog.Draft{eventlog.By("alice", prdomain.IssueCommentPosted{Repo: "acme/ledger", Number: 1, Body: "hi"})}, nil},
		{"made inactive", []eventlog.Draft{eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Active: new(false)})}, nil},
		{"changed while inactive", []eventlog.Draft{eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger"}, Permissions: RAW(string(permissions))})}, nil},
		{"made active", []eventlog.Draft{eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Active: new(true)})}, []string{"ping: W9"}},
		{"uninstalled", []eventlog.Draft{eventlog.By("owen", orgdomain.AppUninstalled{App: "reviewer", Org: "acme"})}, []string{"installation deleted"}},
	}
	watched := map[string]bool{}
	for _, step := range steps {
		watch(watched, step.want)
	}
	for _, step := range steps {
		seq := f.twin.Status().Seq
		f.tell(step.line...)
		got := ofEvents(owedAfter(t, f, seq), watched)
		ok := len(got) == len(step.want)
		for i := 0; ok && i < len(got); i++ {
			d := got[i]
			if event, reason, withheld := strings.Cut(step.want[i], ": "); withheld {
				ok = d.Event == event && d.State == "withheld" && strings.Contains(d.Reason, reason) && d.Body == "" && len(d.Headers) == 0
			} else {
				ok = d.Event+" "+d.Action == step.want[i] && d.State == "owed" && d.Reason == ""
			}
		}
		if !ok {
			t.Errorf("%s: %+v, want %q", step.name, got, step.want)
		}
	}
}

// TestWebhooksNeedARenderer: a twin made without one says so, rather than
// listing none.
func TestWebhooksNeedARenderer(t *testing.T) {
	t.Parallel()
	f := newManual(t)
	if r := f.do(http.MethodGet, "/__control/webhooks", "", ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "webhooks are off") {
		t.Errorf("%d %s", r.status, r.body)
	}
}
