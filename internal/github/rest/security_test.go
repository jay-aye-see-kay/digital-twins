package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Regression tests for the security review of card 081's installation
// tokens (H2, H3, M1). Believed, all of it: no capture has an installation
// token (record-app-auth).

// installationOn is the ID of the App's installation on the organisation.
func (f *fixture) installationOn(slug, org string) int64 {
	f.t.Helper()
	var in orgproj.Installation
	if err := f.tw.Exclusive(func() error {
		var err error
		in, err = f.tw.Reader().AppInstallationOn(f.t.Context(), slug, org)
		if err != nil {
			return fmt.Errorf("installation: %w", err)
		}
		return nil
	}); err != nil {
		f.t.Fatal(err)
	}
	return in.ID
}

// TestATokenReachesItsInstallationsAccountOnly (H2): a public App installed
// on acme and on zeta has one bot, but a token made for the acme
// installation reaches acme's repositories only: zeta's private one is a
// 404 to read or write, absent from lists and search, and zeta's public one
// readable but a 403 to write. zeta's own token writes it, and the event
// names zeta's installation.
func TestATokenReachesItsInstallationsAccountOnly(t *testing.T) {
	f := newBase(t)
	admin := map[string]string{"administration": "write", "contents": "read", "metadata": "read"}
	f.append(eventlog.By("frank", orgdomain.OrgCreated{Login: "zeta", Name: "Zeta"}),
		eventlog.By("frank", orgdomain.RepoCreated{Owner: "zeta", Name: "secret", Visibility: orgdomain.Private, AutoInit: true}),
		eventlog.By("frank", orgdomain.RepoCreated{Owner: "zeta", Name: "open", Visibility: orgdomain.Public, AutoInit: true}),
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "roamer", Name: "Roamer", Owner: "acme", Public: true}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "roamer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: admin}),
		eventlog.By("frank", orgdomain.AppInstalled{App: "roamer", Org: "zeta", Selection: orgdomain.SelectionAll, Permissions: admin}))
	acme, zeta := f.installationOn("roamer", "acme"), f.installationOn("roamer", "zeta")
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "acme-tok", Login: "roamer[bot]", Installation: acme}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "zeta-tok", Login: "roamer[bot]", Installation: zeta}))
	tok := "token:acme-tok"

	wantStatus(t, f.get(tok, "/repos/acme/ops"), http.StatusOK, "")
	wantStatus(t, f.get(tok, "/repos/zeta/secret"), http.StatusNotFound, "Not Found")
	wantStatus(t, f.get(tok, "/repos/zeta/open"), http.StatusOK, "")
	for _, path := range []string{"/orgs/zeta/repos", "/search/repositories?q=org:zeta", "/installation/repositories"} {
		r := f.get(tok, path)
		wantStatus(t, r, http.StatusOK, "")
		if strings.Contains(r.Raw, `"zeta/secret"`) {
			t.Errorf("%s lists zeta/secret to acme's token: %.300s", path, r.Raw)
		}
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodPatch, tok, "/repos/zeta/secret", `{"description":"x"}`), http.StatusNotFound, "Not Found")
		wantStatus(t, f.send(http.MethodPatch, tok, "/repos/zeta/open", `{"description":"x"}`), http.StatusForbidden, "Resource not accessible by integration")
	})
	wantStatus(t, f.send(http.MethodPatch, tok, "/repos/acme/ops", `{"description":"by acme's token"}`), http.StatusOK, "")

	seq := f.tw.Status().Seq
	wantStatus(t, f.send(http.MethodPatch, "token:zeta-tok", "/repos/zeta/secret", `{"description":"by zeta's token"}`), http.StatusOK, "")
	evs := f.tw.EventsAfter(seq)
	if len(evs) != 1 || evs[0].Actor != "roamer[bot]" || evs[0].Installation != zeta {
		t.Errorf("zeta's token's write: %+v, want one event through installation %d", evs, zeta)
	}
}

// TestAPrivateAppInstallsOnItsOwnerOnly (H2's install rule): the base
// world's App is private, so frank can't install it on his organisation.
func TestAPrivateAppInstallsOnItsOwnerOnly(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("frank", orgdomain.OrgCreated{Login: "zeta", Name: "Zeta"}))
	if _, _, err := f.tw.Do(eventlog.By("frank", orgdomain.AppInstalled{App: world.App, Org: "zeta", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read"}})); err == nil {
		t.Error("a private App was installed on another organisation")
	}
}

// TestRepositorySearchIsNarrowed (H3): a token narrowed to acme/api doesn't
// find the private acme/ops it can't read.
func TestRepositorySearchIsNarrowed(t *testing.T) {
	f := newBase(t)
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	r := f.send(http.MethodPost, jwt, "/app/installations/"+inst+"/access_tokens", `{"repositories":["api"]}`)
	wantStatus(t, r, http.StatusCreated, "")
	tok := "token:" + fmt.Sprint(r.object(t)["token"])
	wantStatus(t, f.get(tok, "/repos/acme/ops"), http.StatusNotFound, "Not Found")
	r = f.get(tok, "/search/repositories?q=org:acme")
	wantStatus(t, r, http.StatusOK, "")
	if strings.Contains(r.Raw, `"acme/ops"`) || !strings.Contains(r.Raw, `"acme/api"`) {
		t.Errorf("a narrowed token's search: %.300s", r.Raw)
	}
}

// TestANarrowedTokenLosesWhatItsInstallationLoses (M1): a token narrowed to
// members=read can't list members once the installation drops members.
func TestANarrowedTokenLosesWhatItsInstallationLoses(t *testing.T) {
	f := newBase(t)
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	r := f.send(http.MethodPost, jwt, "/app/installations/"+inst+"/access_tokens", `{"permissions":{"members":"read","metadata":"read"}}`)
	wantStatus(t, r, http.StatusCreated, "")
	narrow := "token:" + fmt.Sprint(r.object(t)["token"])
	wantStatus(t, f.get(narrow, "/orgs/acme/members"), http.StatusOK, "")
	f.append(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "acme-reader", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "read", "metadata": "read"}}))
	wantStatus(t, f.get(narrow, "/orgs/acme/members"), http.StatusForbidden, "Resource not accessible by integration")
}
