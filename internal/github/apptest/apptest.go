// Package apptest makes installation access tokens for tests the way a
// consumer does (card 151): the App's JWT, signed with its key, finds the
// installation and is exchanged for a token over REST. No test issues one as
// the harness, so what a token may do is what the twin's own issuance gave it.
// The Apps are the app-writers and app-reviewer stories' (internal/world).
//
// It reaches the twin through a function, not a handler, so the REST and
// GraphQL packages' own tests can use it without an import cycle.
package apptest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Call sends a REST request with a bearer credential, and returns the status
// and body.
type Call func(method, path, bearer, body string) (status int, response string)

// Ask narrows a token to some of its installation's repositories (names
// without the owner, or IDs) and permissions. The zero Ask narrows nothing; an
// empty list or map that isn't nil is sent, and narrows to nothing.
type Ask struct {
	Repositories  []string          `json:"repositories,omitzero"`
	RepositoryIDs []int64           `json:"repository_ids,omitzero"`
	Permissions   map[string]string `json:"permissions,omitzero"`
}

// Token is an installation access token, as the API answered.
type Token struct {
	// Installation is the ID of the installation it was made for.
	Installation int64             `json:"-"`
	Token        string            `json:"token"`
	ExpiresAt    time.Time         `json:"expires_at"`
	Permissions  map[string]string `json:"permissions"`
	// Selection is "all" or "selected".
	Selection string `json:"repository_selection"`
}

// Issuer makes tokens on one twin.
type Issuer struct {
	tb   testing.TB
	tw   *twin.Twin
	call Call
}

// New is an Issuer on tw, whose REST API call reaches.
func New(tb testing.TB, tw *twin.Twin, call Call) Issuer {
	tb.Helper()
	return Issuer{tb: tb, tw: tw, call: call}
}

// JWT is a story App's JWT, as a consumer signs one: issued a minute ago and
// good for nine more.
func (i Issuer) JWT(slug string) string {
	i.tb.Helper()
	now := i.tw.ReadClock().Now
	jwt, err := auth.SignJWT(appkey.For(slug), world.WriterClientID(slug), now.Add(-time.Minute), now.Add(9*time.Minute))
	if err != nil {
		i.tb.Fatal(err)
	}
	return jwt
}

// Token makes a new token for a writer App's installation on an organisation.
// Each call is a new token, so a second is how a test plays a later run of the
// same App.
func (i Issuer) Token(slug, org string, ask Ask) Token {
	i.tb.Helper()
	jwt := i.JWT(slug)
	var installed struct {
		ID int64 `json:"id"`
	}
	i.decode(http.MethodGet, "/orgs/"+org+"/installation", jwt, "", http.StatusOK, &installed)
	body, err := json.Marshal(ask)
	if err != nil {
		i.tb.Fatal(err)
	}
	made := Token{Installation: installed.ID}
	i.decode(http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", installed.ID), jwt, string(body), http.StatusCreated, &made)
	if made.Token == "" {
		i.tb.Fatalf("no token for %s on %s", slug, org)
	}
	return made
}

func (i Issuer) decode(method, path, bearer, body string, want int, out any) {
	i.tb.Helper()
	status, response := i.call(method, path, bearer, body)
	if status != want {
		i.tb.Fatalf("%s %s: %d, want %d: %s", method, path, status, want, response)
	}
	if err := json.Unmarshal([]byte(response), out); err != nil {
		i.tb.Fatalf("%s %s: %v: %s", method, path, err, response)
	}
}
