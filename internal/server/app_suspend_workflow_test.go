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

// installationBody is an installation as a consumer reads its suspension.
type installationBody struct {
	ID          int64   `json:"id"`
	UpdatedAt   string  `json:"updated_at"`
	SuspendedAt *string `json:"suspended_at"`
	SuspendedBy *struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"suspended_by"`
}

// suspensionOf is the installation, which has to be alike wherever the App
// reads it and in the organisation's list.
func suspensionOf(t *testing.T, f *fixture, jwt string, id int64) installationBody {
	t.Helper()
	var one installationBody
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("/app/installations/%d", id), jwt, ""), http.StatusOK, &one)
	want := f.do(http.MethodGet, fmt.Sprintf("/app/installations/%d", id), jwt, "").body
	for _, path := range []string{"/orgs/acme/installation", "/users/acme/installation", ledgerAPI + "/installation"} {
		if r := f.do(http.MethodGet, path, jwt, ""); r.status != http.StatusOK || r.body != want {
			t.Errorf("GET %s: %d %s, want %s", path, r.status, r.body, want)
		}
	}
	var listed []installationBody
	readerDecode(t, f.do(http.MethodGet, "/app/installations", jwt, ""), http.StatusOK, &listed)
	if len(listed) != 1 || listed[0].ID != id || (listed[0].SuspendedAt == nil) != (one.SuspendedAt == nil) {
		t.Errorf("the App's list: %+v", listed)
	}
	var orgs struct{ Installations []installationBody }
	readerDecode(t, f.do(http.MethodGet, "/orgs/acme/installations", world.Token(world.Owner), ""), http.StatusOK, &orgs)
	i := slices.IndexFunc(orgs.Installations, func(in installationBody) bool { return in.ID == id })
	if i < 0 || (orgs.Installations[i].SuspendedBy == nil) != (one.SuspendedBy == nil) {
		t.Errorf("the organisation's list: %+v", orgs)
	}
	return one
}

// wantUndocumented is a refusal by name that writes nothing.
func wantUndocumented(t *testing.T, f *fixture, question string, ask func() reply) {
	t.Helper()
	before := f.twin.Status().Seq
	if r := ask(); r.status != http.StatusNotImplemented || !strings.Contains(r.body, question) {
		t.Errorf("%d %s, want a 501 that names %s", r.status, r.body, question)
	}
	if after := f.twin.Status().Seq; after != before {
		t.Errorf("a refusal (%s) appended %d events", question, after-before)
	}
}

// suspending is the reviewer App with one token of its installation, using one
// REST version.
type suspending struct {
	t       *testing.T
	f       *fixture
	app     *hookApp
	version string
	jwt     string
	token   apptest.Token
}

func (s *suspending) installation() installationBody {
	s.t.Helper()
	return suspensionOf(s.t, s.f, s.jwt, s.token.Installation)
}

// change is the App suspending (PUT) or unsuspending (DELETE) its installation.
func (s *suspending) change(method string) {
	s.t.Helper()
	path := fmt.Sprintf("/app/installations/%d/suspended", s.token.Installation)
	if r := restComments(s.version).send(s.t, s.f, s.jwt, method, path, ""); r.status != http.StatusNoContent || r.body != "" {
		s.t.Fatalf("%s: %d %s", method, r.status, r.body)
	}
}

// told is all that the App has been sent since.
func (s *suspending) told(want ...string) {
	s.t.Helper()
	if out := deliver(s.t, s.f, ""); !out.Settled || len(out.Withheld) != 0 {
		s.t.Errorf("deliver: %+v", out)
	}
	if got := s.app.received(); !slices.Equal(got, want) {
		s.t.Errorf("the App got %q, want %q", got, want)
	}
}

func (s *suspending) comment() {
	s.t.Helper()
	readerDecode(s.t, s.f.do(http.MethodPost, ledgerAPI+"/issues/1/comments", world.Token(world.Alice), `{"body":"Ready"}`), http.StatusCreated, &struct{}{})
}

// answers is what the App's token gets.
func (s *suspending) answers(want int) {
	s.t.Helper()
	if r := s.f.do(http.MethodGet, ledgerAPI, s.token.Token, ""); r.status != want {
		s.t.Errorf("its token: %d %s, want %d", r.status, r.body, want)
	}
}

// carried checks that a delivery has the installation as the App read it then.
func (s *suspending) carried(d deliveryJSON, want installationBody) {
	s.t.Helper()
	var got struct {
		Installation installationBody `json:"installation"`
	}
	if err := json.Unmarshal([]byte(d.Body), &got); err != nil {
		s.t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Installation, want) {
		s.t.Errorf("%s: %s, want %+v", d.Action, d.Body, want)
	}
}

// TestAppSuspendsItsInstallation is an App that suspends its installation with
// its JWT, over each REST version: it is told so and of nothing after, its token
// is of no use, and once it unsuspends it, it hears and works again. Offline and
// believed, not a recording:
// https://docs.github.com/en/rest/apps/apps#suspend-an-app-installation
// https://docs.github.com/en/rest/apps/apps#unsuspend-an-app-installation
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#installation
func TestAppSuspendsItsInstallation(t *testing.T) {
	t.Parallel()
	for _, version := range []string{restDefault, restNext} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			app := newHookApp(t)
			f, apps := newAppReviewer(t, app.srv.URL+"/webhook")
			s := &suspending{
				t: t, f: f, app: app, version: version,
				jwt: apps.JWT(world.Reviewer), token: apps.Token(world.Reviewer, world.Org, apptest.Ask{}),
			}
			before := s.installation()
			if before.SuspendedAt != nil || before.SuspendedBy != nil {
				t.Errorf("before: %+v", before)
			}
			s.answers(http.StatusOK)

			start := f.twin.Status().Seq
			s.change(http.MethodPut)
			during := s.installation()
			if during.SuspendedAt == nil || during.SuspendedBy == nil {
				t.Fatalf("suspended: %+v", during)
			}
			if *during.SuspendedAt != during.UpdatedAt || during.UpdatedAt <= before.UpdatedAt ||
				during.SuspendedBy.Login != "reviewer[bot]" || during.SuspendedBy.Type != "Bot" {
				t.Errorf("suspended: %+v by %+v", during, during.SuspendedBy)
			}
			s.told("installation suspend")
			s.answers(http.StatusNotImplemented)
			s.comment()
			s.told()

			s.change(http.MethodDelete)
			after := s.installation()
			if after.SuspendedAt != nil || after.SuspendedBy != nil || after.UpdatedAt <= during.UpdatedAt {
				t.Errorf("unsuspended: %+v", after)
			}
			s.answers(http.StatusOK)
			if again := apps.Token(world.Reviewer, world.Org, apptest.Ask{}); again.Installation != s.token.Installation {
				t.Errorf("a new token: %+v", again)
			}
			s.comment()
			s.told("installation unsuspend", "issue_comment created")

			sent := owedAfter(t, f, start)
			s.carried(sent[0], during)
			s.carried(sent[1], after)
		})
	}
}

// TestSuspendedInstallationIsRefusedByName: what no document says of a suspended
// installation is a 501 that names its question, at every door, and changes
// nothing.
func TestSuspendedInstallationIsRefusedByName(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	f, apps := newAppReviewer(t, app.srv.URL+"/webhook", WithGitDir(t.TempDir()))
	jwt := apps.JWT(world.Reviewer)
	token := apps.Token(world.Reviewer, world.Org, apptest.Ask{})
	path := fmt.Sprintf("/app/installations/%d", token.Installation)
	call := func(method, path, bearer, body string) func() reply {
		return func() reply { return f.do(method, path, bearer, body) }
	}
	readerDecode(t, f.do(http.MethodPost, ledgerAPI+"/issues/1/comments", world.Token(world.Alice), `{"body":"Ready"}`), http.StatusCreated, &struct{}{})
	heard := deliver(t, f, "").Delivered[0].ID

	wantUndocumented(t, f, "W161", call(http.MethodDelete, path+"/suspended", jwt, ""))
	const parties = `{"app":"reviewer","org":"acme"}`
	f.tell(eventlog.By("owen", orgdomain.AppInstallationSuspended{App: "reviewer", Org: "acme"}))
	if in := suspensionOf(t, f, jwt, token.Installation); in.SuspendedBy == nil || in.SuspendedBy.Login != world.Owner {
		t.Errorf("suspended by its owner: %+v", in)
	}
	wantUndocumented(t, f, "W161", call(http.MethodPut, path+"/suspended", jwt, ""))
	wantUndocumented(t, f, "W162", call(http.MethodDelete, path+"/suspended", jwt, ""))
	wantUndocumented(t, f, "W160", call(http.MethodPost, path+"/access_tokens", jwt, ""))
	wantUndocumented(t, f, "W164", func() reply { return redeliver(f, jwt, heard) })
	for name, ask := range map[string]func() reply{
		"a read":              call(http.MethodGet, ledgerAPI, token.Token, ""),
		"a public repository": call(http.MethodGet, "/repos/acme/web", token.Token, ""),
		"a by-ID address":     call(http.MethodGet, "/organizations/1/members", token.Token, ""),
		"a write":             call(http.MethodPost, ledgerAPI+"/issues/1/comments", token.Token, `{"body":"No"}`),
		"revoking itself":     call(http.MethodDelete, "/installation/token", token.Token, ""),
		"GraphQL":             func() reply { return f.graphql(token.Token) },
		"git": func() reply {
			return f.doWith(http.MethodGet, "/acme/ledger.git/info/refs?service=git-upload-pack", "", func(r *http.Request) {
				r.SetBasicAuth("x-access-token", token.Token)
			})
		},
	} {
		t.Log(name)
		wantUndocumented(t, f, "W160", ask)
	}

	// What happens to the installation meanwhile is withheld from its App.
	seq := f.twin.Status().Seq
	f.tell(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{"ledger", "api"}, Permissions: map[string]string{"metadata": "read"}}))
	f.tell(eventlog.By("owen", orgdomain.AppUninstalled{App: "reviewer", Org: "acme"}))
	got := ofEvents(owedAfter(t, f, seq), installationEvents())
	if want := []string{"reviewer installation withheld", "reviewer installation_repositories added withheld", "reviewer installation deleted withheld"}; !slices.Equal(names(got), want) {
		t.Fatalf("meanwhile: %q, want %q", names(got), want)
	}
	for _, d := range got[1:] {
		if !strings.Contains(d.Reason, "W163") {
			t.Errorf("%s %s: %s", d.Event, d.Action, d.Reason)
		}
	}
}

// TestOnlyTheAppSuspends: another App's installation isn't there, and nothing
// but the App's JWT will do.
func TestOnlyTheAppSuspends(t *testing.T) {
	t.Parallel()
	f, apps := newAppReviewer(t, "http://127.0.0.1:8181/webhook")
	token := apps.Token(world.Reviewer, world.Org, apptest.Ask{})
	path := fmt.Sprintf("/app/installations/%d", token.Installation)
	for method, bearers := range map[string]map[string]int{
		http.MethodPut:    {apps.JWT(world.Critic): http.StatusNotFound, token.Token: http.StatusUnauthorized, world.Token(world.Owner): http.StatusUnauthorized, "": http.StatusUnauthorized},
		http.MethodDelete: {apps.JWT(world.Critic): http.StatusNotFound, token.Token: http.StatusUnauthorized},
	} {
		for bearer, want := range bearers {
			if r := f.do(method, path+"/suspended", bearer, ""); r.status != want {
				t.Errorf("%s by another: %d %s, want %d", method, r.status, r.body, want)
			}
		}
	}
}
