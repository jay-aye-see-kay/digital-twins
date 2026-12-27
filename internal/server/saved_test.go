package server

import (
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestASpoiltScheduleLoads: a token made for later has its name taken over the
// control plane, and the saved log still loads.
func TestASpoiltScheduleLoads(t *testing.T) {
	t.Parallel()
	const issued = `"type":"token_issued","payload":{"token":"shared",`
	var first *fixture
	controltest.SpoiltSchedule{
		Now: start(),
		Serve: func(clk *clock.Clock, seed string) controltest.Ask {
			var f *fixture
			if seed == "" {
				f = newFixture(t, clk)
				first = f
			} else {
				f = newFixtureOf(t, clk, []byte(seed))
			}
			return func(method, path, body string) (int, string) {
				got := f.do(method, path, "", body)
				return got.status, got.body
			}
		},
		Event: `"actor":"alice",` + issued + `"login":"alice","scopes":["repo"]}`, Refused: `token \"shared\"`,
		Spoil: func() {
			if got := first.do(http.MethodPost, "/_twin/events", "", `{"actor":"bob",`+issued+`"login":"bob","scopes":[]}}`); got.status != http.StatusOK {
				t.Fatal(got.body)
			}
		},
		Another: `"actor":"twin","type":"token_revoked","payload":{"token":"shared"}`,
		Last:    `"actor":"alice","type":"token_issued","payload":{"token":"last","login":"alice","scopes":[]}`,
	}.Test(t)
}

// TestTokensAfterALoad: a twin made of a saved log gives an App and a job new tokens at
// their first requests, whatever the log has given out, and those of the log still work.
func TestTokensAfterALoad(t *testing.T) {
	t.Parallel()
	w, err := world.AppReviewer("http://127.0.0.1:9/")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	j := newJobTokens(t, seed, jobTokensStart())
	var minted []string
	mint := func(j jobTokens) {
		t.Helper()
		for range 2 {
			job := j.run(world.Alice, world.RepoAPI, "push", j.head(world.RepoAPI, "main"), "main", "")
			for _, token := range []string{issuerOn(t, j.f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token, j.starts(world.RepoAPI, job).Token} {
				if slices.Contains(minted, token) {
					t.Errorf("%s is given out again", token)
				}
				minted = append(minted, token)
			}
		}
	}
	mint(j)
	again := newJobTokens(t, []byte(j.f.do(http.MethodGet, "/_twin/events", "", "").body), j.f.twin.ReadClock().Now)
	mint(again)
	for i, token := range minted {
		if got := again.f.do(http.MethodGet, "/rate_limit", token, ""); got.status != http.StatusOK {
			t.Errorf("token %d: %d %s", i, got.status, got.body)
		}
	}
}
