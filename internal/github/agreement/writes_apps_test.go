package agreement

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAppTokensReadBackAcrossAPIs: the App makes an installation token with
// its JWT and both APIs read as it does (card 081), the token's own
// narrowing included; revoked, both refuse it. GraphQL takes no JWT, so the
// App's own reads are REST's (internal/github/rest apps_test.go).
func TestAppTokensReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	cl := en.client(t, "", 100)
	now := epoch()
	// A JWT's iss is the App's client ID, as GET /apps/{slug} shows its
	// owner.
	var app struct {
		ClientID string `json:"client_id"`
	}
	if r := cl.send(http.MethodGet, "/apps/"+world.App, viewerNamed(world.Owner).Token, "", ""); r.status != http.StatusOK || json.Unmarshal([]byte(r.raw), &app) != nil {
		t.Fatalf("GET /apps/%s: %d %s", world.App, r.status, r.raw)
	}
	jwt, err := auth.SignJWT(world.AppKey(), app.ClientID, now.Add(-time.Minute), now.Add(9*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	if r := cl.send(http.MethodGet, "/orgs/acme/installation", jwt, "", ""); r.status != http.StatusOK || json.Unmarshal([]byte(r.raw), &inst) != nil {
		t.Fatalf("GET /orgs/acme/installation: %d %s", r.status, r.raw)
	}
	token := func(body string) world.Viewer {
		t.Helper()
		r := cl.send(http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", inst.ID), jwt, "", body)
		var made struct {
			Token string `json:"token"`
		}
		if r.status != http.StatusCreated || json.Unmarshal([]byte(r.raw), &made) != nil {
			t.Fatalf("POST access_tokens %s: %d %s", body, r.status, r.raw)
		}
		return world.Viewer{Kind: "app installation", Login: world.AppBot, Token: made.Token}
	}
	whole := token("")
	agreesAs(t, en, installationRepositories(), "acme", whole)
	agreesAs(t, en, repository(), "acme/ops", whole)
	agreesAs(t, en, members(), "acme", whole)

	// Without members, neither API lists them.
	narrow := token(`{"permissions":{"metadata":"read","contents":"read"}}`)
	if r := cl.send(http.MethodGet, "/orgs/acme/members", narrow.Token, "", ""); r.status != http.StatusForbidden {
		t.Errorf("REST members without the permission: %d %s", r.status, r.raw)
	}
	if r := cl.graphql(narrow, `{ organization(login: "acme") { membersWithRole(first: 1) { totalCount } } }`); len(r.errors) != 1 || r.errors[0].Type != "FORBIDDEN" {
		t.Errorf("GraphQL members without the permission: %s", r.raw)
	}
	agreesAs(t, en, repository(), "acme/ops", narrow)

	for _, v := range []world.Viewer{whole, narrow} {
		if r := cl.send(http.MethodDelete, "/installation/token", v.Token, "", ""); r.status != http.StatusNoContent {
			t.Fatalf("DELETE /installation/token: %d %s", r.status, r.raw)
		}
		if r := cl.send(http.MethodGet, "/repos/acme/api", v.Token, "", ""); r.status != http.StatusUnauthorized {
			t.Errorf("REST after revoking: %d", r.status)
		}
		if r := cl.send(http.MethodPost, "/graphql", v.Token, "", `{"query":"{ viewer { login } }"}`); r.status != http.StatusUnauthorized {
			t.Errorf("GraphQL after revoking: %d", r.status)
		}
	}
}

// agreesAs is entityAgrees for a viewer the base world doesn't name: a
// token a test made.
func agreesAs(t *testing.T, en *env, e entity, subject string, v world.Viewer) {
	t.Helper()
	cl := en.client(t, "", 100)
	rep := outcomeReport{fired: map[int]int{}, restKeys: map[string]bool{}}
	vr := variant{}
	if len(e.variants) > 0 {
		vr = e.variants[0]
	}
	e.compareOne(t, cl, readCast(en), v, subject, vr, &rep)
}

// TestAppWebhookReadsBack: an App changes its webhook's configuration with
// its JWT (card 181). GraphQL has no App webhooks, so it is read back over
// REST alone.
func TestAppWebhookReadsBack(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	cl := en.client(t, "", 100)
	const slug = "acme-hooked"
	en.appendEvents(fmt.Sprintf(`{"actor":"owen","type":"app_registered","payload":{"slug":%q,"name":"Acme Hooked","owner":"acme","client_id":%q,"public_key":%q,"permissions":{"metadata":"read"},"webhook":{"url":"http://localhost:8181/hook","content_type":"json"}}}`,
		slug, world.WriterClientID(slug), appkey.PublicPEM(appkey.For(slug))))
	jwt, err := auth.SignJWT(appkey.For(slug), world.WriterClientID(slug), epoch().Add(-time.Minute), epoch().Add(9*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	const path = "/app/hook/config"
	wrote := cl.send(http.MethodPatch, path, jwt, "", `{"url":"http://localhost:8182/hook","secret":"fake-secret"}`)
	read := cl.send(http.MethodGet, path, jwt, "", "")
	if wrote.status != http.StatusOK || read.status != http.StatusOK || wrote.raw != read.raw {
		t.Fatalf("PATCH %d %s\nGET %d %s", wrote.status, wrote.raw, read.status, read.raw)
	}
	var config map[string]string
	if err := json.Unmarshal([]byte(read.raw), &config); err != nil || config["url"] != "http://localhost:8182/hook" || config["secret"] != "********" {
		t.Errorf("configuration %s (%v)", read.raw, err)
	}
}
