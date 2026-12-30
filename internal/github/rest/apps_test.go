package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/edge"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// jwt is the base world App's JWT, as a consumer makes one: issued a minute
// ago (GitHub's docs advise it, for clock drift) and good for nine more, its
// iss the App's client ID or ID.
func (f *fixture) jwt(iss string) string {
	f.t.Helper()
	now := f.tw.Clock().Now()
	tok, err := auth.SignJWT(world.AppKey(), iss, now.Add(-time.Minute), now.Add(9*time.Minute))
	if err != nil {
		f.t.Fatal(err)
	}
	return "token:" + tok
}

// app is the base world App as GET /app shows it to its own JWT.
func (f *fixture) app(t *testing.T) map[string]any {
	t.Helper()
	r := f.get(f.jwt(f.clientID(t)), "/app")
	wantStatus(t, r, http.StatusOK, "")
	return r.object(t)
}

// clientID is the App's client ID, as its owner reads it.
func (f *fixture) clientID(t *testing.T) string {
	t.Helper()
	r := f.get(world.Owner, "/apps/"+world.App)
	wantStatus(t, r, http.StatusOK, "")
	id, _ := r.object(t)["client_id"].(string)
	return id
}

// TestActionsBotUserLookup records the twin's shared-ID model, not an
// observation of GitHub. Unlike lookup by login, lookup by ID excludes bots.
func TestActionsBotUserLookup(t *testing.T) {
	f := readBase(t)
	r := f.get(anon, "/users/"+orgdomain.ActionsBot)
	wantStatus(t, r, http.StatusOK, "")
	bot := r.object(t)
	if bot["login"] != orgdomain.ActionsBot || bot["type"] != "Bot" || bot["id"] != float64(orgdomain.ActionsAppID) {
		t.Errorf("Actions bot: %v", bot)
	}
	wantStatus(t, f.get(anon, fmt.Sprintf("/user/%d", orgdomain.ActionsAppID)), http.StatusNotFound, "Not Found")
}

// TestAnAppAuthenticatesAndReads is a consumer's whole flow, as GitHub's docs
// describe it: a JWT for the App, its installation found, an installation
// token made with it, a read with the token, and the token revoked.
func TestAnAppAuthenticatesAndReads(t *testing.T) {
	f := newBase(t)
	app := f.app(t)
	if app["slug"] != world.App || app["name"] != "Acme Reader" || app["installations_count"] != float64(1) ||
		app["external_url"] != "https://acme.test/reader" || app["html_url"] != "https://github.com/apps/"+world.App {
		t.Errorf("GET /app: %v", app)
	}
	jwt, instID := f.installationLookups(t, fmt.Sprint(app["id"]))

	// The token: an hour's life, the installation's permissions.
	var made reply
	evs := twintest.Appended(t, f.tw, func() {
		made = f.send(http.MethodPost, jwt, "/app/installations/"+instID+"/access_tokens", "")
	})
	if len(evs) != 1 || evs[0].Actor != world.AppBot || evs[0].Type() != orgdomain.TypeTokenIssued {
		t.Errorf("appended %v", evs)
	}
	wantStatus(t, made, http.StatusCreated, "")
	body := made.object(t)
	tok, _ := body["token"].(string)
	if !strings.HasPrefix(tok, "ghs_") || len(tok) != 40 {
		t.Errorf("token %q", tok)
	}
	expires, err := time.Parse(time.RFC3339, fmt.Sprint(body["expires_at"]))
	if err != nil || expires.Sub(f.tw.Clock().Now()) > time.Hour || expires.Sub(f.tw.Clock().Now()) < 59*time.Minute {
		t.Errorf("expires_at %v, now %v", body["expires_at"], f.tw.Clock().Now())
	}
	if perms, _ := body["permissions"].(map[string]any); perms["members"] != "read" || body["repository_selection"] != "all" {
		t.Errorf("token body: %s", made.Raw)
	}

	// Reading with it, and the permissions header on every answer.
	r := f.get("token:"+tok, "/repos/acme/ops")
	wantStatus(t, r, http.StatusOK, "")
	if got := r.Header.Get("X-Accepted-Github-Permissions"); got != "metadata=read" {
		t.Errorf("X-Accepted-GitHub-Permissions %q", got)
	}
	if r.Header.Get("X-Oauth-Scopes") != "" {
		t.Error("an installation token has no scopes")
	}
	if r := f.get("token:"+tok, "/installation/repositories"); r.Status != http.StatusOK {
		t.Errorf("GET /installation/repositories: %d %s", r.Status, r.Raw)
	}

	// Revoked: a 204, then the token is unknown.
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, "token:"+tok, "/installation/token", "")
	}, twintest.Want{Actor: world.AppBot, Payload: orgdomain.TokenRevoked{Token: tok}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.get("token:"+tok, "/repos/acme/ops"), http.StatusUnauthorized, "Bad credentials")

	// A user's token can't revoke itself here (captured: org-apps 036).
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, world.Owner, "/installation/token", "")
	})
	wantStatus(t, r, http.StatusForbidden, "You must authenticate with an installation access token in order to revoke it")
}

// installationLookups reads the App's installation every way the JWT can,
// signed with the App's ID as iss (which does as well as its client ID), and
// returns the JWT and the installation's ID.
func (f *fixture) installationLookups(t *testing.T, id string) (jwt, instID string) {
	t.Helper()
	jwt = f.jwt(id)
	r := f.get(jwt, "/orgs/acme/installation")
	wantStatus(t, r, http.StatusOK, "")
	inst := r.object(t)
	instID = fmt.Sprint(inst["id"])
	if inst["app_slug"] != world.App || inst["repository_selection"] != "all" || inst["target_type"] != "Organization" {
		t.Errorf("installation: %v", inst)
	}
	for _, path := range []string{"/app/installations/" + instID, "/repos/acme/ops/installation", "/users/acme/installation"} {
		r := f.get(jwt, path)
		wantStatus(t, r, http.StatusOK, "")
		if got := fmt.Sprint(r.object(t)["id"]); got != instID {
			t.Errorf("%s: installation %s, want %s", path, got, instID)
		}
	}
	if r := f.get(jwt, "/app/installations"); r.Status != http.StatusOK || len(r.list(t)) != 1 {
		t.Errorf("GET /app/installations: %d %s", r.Status, r.Raw)
	}
	wantStatus(t, f.get(jwt, "/users/frank/installation"), http.StatusNotFound, "Not Found")

	return jwt, instID
}

// TestJWTRefusals: GitHub's 401s for a JWT that doesn't check, and for a
// credential that isn't one on the App's own operations (captured:
// org-users, every persona's token on the installation lookups).
func TestJWTRefusals(t *testing.T) {
	f := newBase(t)
	cid := f.clientID(t)
	now := f.tw.Clock().Now()
	sign := func(iss string, iat, exp time.Time) string {
		tok, err := auth.SignJWT(world.AppKey(), iss, iat, exp)
		if err != nil {
			t.Fatal(err)
		}
		return "token:" + tok
	}
	other, err := auth.SignJWT(appkey.For("another"), cid, now, now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, login, message string
	}{
		{"a user's token", world.Owner, "A JSON web token could not be decoded"},
		{"the installation token", world.AppBot, "A JSON web token could not be decoded"},
		{"another key's signature", "token:" + other, "A JSON web token could not be decoded"},
		{"an unknown App", sign("Iv23linope", now, now.Add(time.Minute)), "A JSON web token could not be decoded"},
		{"expired", sign(cid, now.Add(-20*time.Minute), now.Add(-10*time.Minute)), "'Expiration time' claim ('exp') must be a numeric value representing the future time at which the assertion expires"},
		{"more than ten minutes", sign(cid, now, now.Add(11*time.Minute)), "'Expiration time' claim ('exp') is too far in the future"},
		{"issued later", sign(cid, now.Add(time.Minute), now.Add(5*time.Minute)), "'Issued at' claim ('iat') must be an Integer representing the time that the assertion was issued"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := f.get(c.login, "/app")
			wantStatus(t, r, http.StatusUnauthorized, c.message)
			if r.Header.Get("X-Ratelimit-Limit") != "" || r.Header.Get("X-Github-Api-Version-Selected") != "" {
				t.Errorf("a JWT's 401 has no rate limit or version: %v", r.Header)
			}
		})
	}
	// No credential at all is the edge's 401, as most operations' anonymous
	// one, metered as anonymous (captured: org-apps 032; the server drops
	// the version header for the edge).
	r := f.get("", "/app")
	wantStatus(t, r, http.StatusUnauthorized, "Requires authentication")
	if r.Header.Get(edge.Header) != string(edge.Edge) || r.Header.Get("X-Ratelimit-Limit") == "" {
		t.Errorf("anonymous: want the edge's 401, metered: %v", r.Header)
	}
	// A JWT where a token is wanted is looked up as one: unknown.
	wantStatus(t, f.get(f.jwt(cid), "/repos/acme/api"), http.StatusUnauthorized, "Bad credentials")
}

// TestInstallationTokenNarrowing: a token asked for fewer repositories or
// permissions has only those; one asked for more than the installation holds
// is refused, and nothing is appended.
func TestInstallationTokenNarrowing(t *testing.T) {
	f := newBase(t)
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	path := "/app/installations/" + inst + "/access_tokens"
	for _, c := range []struct{ name, body, message string }{
		{"wider permissions", `{"permissions":{"issues":"write"}}`, msgTokenPermissions},
		{"a permission it lacks", `{"permissions":{"administration":"read"}}`, msgTokenPermissions},
		{"a repository it isn't given", `{"repositories":["dotfiles"]}`, msgTokenRepos},
		{"an ID it isn't given", `{"repository_ids":[999999]}`, msgTokenRepos},
	} {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, jwt, path, c.body) })
			wantStatus(t, r, http.StatusUnprocessableEntity, c.message)
		})
	}
	wantStatus(t, f.send(http.MethodPost, jwt, "/app/installations/999999/access_tokens", ""), http.StatusNotFound, "Not Found")

	r := f.send(http.MethodPost, jwt, path, `{"repositories":["api"],"permissions":{"metadata":"read","contents":"read"}}`)
	wantStatus(t, r, http.StatusCreated, "")
	body := r.object(t)
	tok := "token:" + fmt.Sprint(body["token"])
	repos, _ := body["repositories"].([]any)
	if body["repository_selection"] != "selected" || len(repos) != 1 {
		t.Errorf("narrowed token: %s", r.Raw)
	}
	wantStatus(t, f.get(tok, "/repos/acme/api"), http.StatusOK, "")
	wantStatus(t, f.get(tok, "/repos/acme/ops"), http.StatusNotFound, "Not Found")
	// Without members it may not list them, though the installation may.
	r = f.get(tok, "/orgs/acme/members")
	wantStatus(t, r, http.StatusForbidden, "Resource not accessible by integration")
	if got := r.Header.Get("X-Accepted-Github-Permissions"); got != "members=read" {
		t.Errorf("X-Accepted-GitHub-Permissions %q", got)
	}
	wantStatus(t, f.get(world.AppBot, "/orgs/acme/members"), http.StatusOK, "")
	// A list across repositories holds only what the token reaches (the
	// projection reads as the token: security review H3).
	r = f.get(tok, "/orgs/acme/repos")
	wantStatus(t, r, http.StatusOK, "")
	if strings.Contains(r.Raw, `"acme/ops"`) || !strings.Contains(r.Raw, `"acme/api"`) {
		t.Errorf("a narrowed token's list of acme's repositories: %.300s", r.Raw)
	}
}

// TestInstallationTokenExpires: an hour on the simulated clock, then 401.
func TestInstallationTokenExpires(t *testing.T) {
	f := newBase(t)
	jwt := f.jwt(f.clientID(t))
	inst := fmt.Sprint(f.get(jwt, "/orgs/acme/installation").object(t)["id"])
	r := f.send(http.MethodPost, jwt, "/app/installations/"+inst+"/access_tokens", "")
	wantStatus(t, r, http.StatusCreated, "")
	tok := "token:" + fmt.Sprint(r.object(t)["token"])
	wantStatus(t, f.get(tok, "/repos/acme/api"), http.StatusOK, "")
	if _, err := f.tw.AdvanceClock(time.Hour); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, f.get(tok, "/repos/acme/api"), http.StatusUnauthorized, "Bad credentials")
}

// TestAppWritesWithItsPermissions: a write an installation token may make
// with its permission, as the bot, and the 403 without it.
func TestAppWritesWithItsPermissions(t *testing.T) {
	f := newBase(t)
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.AppBot, "/repos/acme/api", `{"description":"by the bot"}`)
	})
	wantStatus(t, r, http.StatusForbidden, "Resource not accessible by integration")
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "builder", Name: "Builder", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "builder-token", Login: "builder[bot]"}))
	evs := twintest.Appended(t, f.tw, func() {
		r = f.send(http.MethodPatch, "token:builder-token", "/repos/acme/api", `{"description":"by the bot"}`)
	})
	if len(evs) != 1 || evs[0].Actor != "builder[bot]" {
		t.Errorf("appended %v", evs)
	}
	wantStatus(t, r, http.StatusOK, "")
	if r.object(t)["description"] != "by the bot" {
		t.Errorf("body: %s", r.Raw)
	}
	// An organisation's write isn't modelled for a bot; a user's own is
	// refused it.
	wantStatus(t, f.send(http.MethodPatch, "token:builder-token", "/orgs/acme", `{"description":"x"}`), http.StatusForbidden, "Resource not accessible by integration")
	wantStatus(t, f.send(http.MethodPost, "token:builder-token", "/user/repos", `{"name":"x"}`), http.StatusForbidden, "Resource not accessible by integration")
}

// TestAppAndBotReads: GET /apps/{slug} for those who may see the App, the
// bot as a user of type Bot, and the organisation's installations for its
// owner (captured: org-users 023 and 055). A private App is seen by its
// organisation's members too (captured: org-apps 027 and 028).
func TestAppAndBotReads(t *testing.T) {
	f := readBase(t)
	for _, login := range []string{world.Owner, world.Alice, world.AppBot} {
		wantStatus(t, f.get(login, "/apps/"+world.App), http.StatusOK, "")
	}
	for _, login := range []string{world.Erin, ""} {
		wantStatus(t, f.get(login, "/apps/"+world.App), http.StatusNotFound, "Not Found")
	}
	r := f.get(world.Erin, "/users/"+world.AppBot)
	wantStatus(t, r, http.StatusOK, "")
	if bot := r.object(t); bot["type"] != "Bot" || bot["login"] != world.AppBot {
		t.Errorf("the bot: %s", r.Raw)
	}
	r = f.get(world.Owner, "/orgs/acme/installations")
	wantStatus(t, r, http.StatusOK, "")
	if got := r.object(t)["total_count"]; got != float64(2) { // acme-reader and acme-ci
		t.Errorf("total_count %v", got)
	}
	wantStatus(t, f.get(world.Alice, "/orgs/acme/installations"), http.StatusNotFound, "Not Found")
}
